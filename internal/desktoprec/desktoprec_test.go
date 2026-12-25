package desktoprec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// small makes parts of any size complete at the next chance.
func small(t *testing.T) {
	size, input, wait, every := partSize, inputPart, retryFor, retryEvery
	partSize, inputPart, retryFor, retryEvery = 1, 1, 0, 0
	t.Cleanup(func() { partSize, inputPart, retryFor, retryEvery = size, input, wait, every })
}

func newPictures(t *testing.T) (*pictures, string) {
	t.Helper()
	dir := t.TempDir()
	p, err := createPictures(dir, Header{Version: 1, Protocol: "rfb", Width: 8, Height: 4}, func(string) {})
	must(t, err)
	return p, dir
}

func (p *pictures) update(ms int64, full bool, text string) {
	p.beginUpdate(ms, []byte("S"))
	p.add([]byte(text))
	p.endUpdate(full)
}

func joined(t *testing.T, dir, ending string) (file []byte, parts int) {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*"+ending))
	must(t, err)
	for _, name := range names {
		part, err := os.ReadFile(name)
		must(t, err)
		file = append(file, part...)
	}
	return file, len(names)
}

// contents are the messages of each block, as the index finds them.
func contents(t *testing.T, dir string) (blocks []string, heads []head) {
	t.Helper()
	file, _ := joined(t, dir, PicturesEnding)
	footer := file[len(file)-footerSize:]
	if string(footer[:4]) != footerMark {
		t.Fatalf("no footer: %q", footer)
	}
	at, n := binary.LittleEndian.Uint32(footer[4:]), int(binary.LittleEndian.Uint32(footer[8:]))
	index := file[len(file)-footerSize-n*headSize:]
	unpack, err := zstd.NewReader(nil)
	must(t, err)
	defer unpack.Close()
	for i := range n {
		h := parseHead(index[i*headSize:])
		plain, err := unpack.DecodeAll(file[at+headSize:at+headSize+h.packedLength], nil)
		must(t, err)
		text := ""
		for len(plain) > 0 {
			size := binary.LittleEndian.Uint32(plain[4:])
			text += string(plain[8 : 8+size])
			plain = plain[8+size:]
		}
		blocks, heads = append(blocks, text), append(heads, h)
		at += headSize + h.packedLength
	}
	return blocks, heads
}

func TestPictures(t *testing.T) {
	p, dir := newPictures(t)
	p.update(0, true, "F1 ")
	p.update(10, false, "a ")
	if p.wantsFull(fullEvery) {
		t.Error("asks for a full picture after a small change")
	}
	p.changed = changes
	if p.wantsFull(fullEvery - 1) {
		t.Error("asks for a full picture too early")
	}
	if !p.wantsFull(fullEvery) || p.wantsFull(fullEvery+1) {
		t.Error("asks not once for a full picture")
	}
	p.update(fullEvery+4, false, "b ")
	p.update(fullEvery+5, true, "F2 ")
	if p.wantsFull(3 * fullEvery) {
		t.Error("asks although nothing changed")
	}
	p.age(fullEvery + 5 + blockAge) // as nothing follows, the block is written alone
	p.update(fullEvery+6+blockAge, false, "c ")
	must(t, p.close(60_000))
	p.update(70_000, true, "late")

	blocks, heads := contents(t, dir)
	if want := []string{"SF1 a ", "Sb ", "SF2 ", "c "}; !slices.Equal(blocks, want) {
		t.Fatalf("%q, want %q", blocks, want)
	}
	if heads[0].kind != kindSeek|kindPart || heads[1].kind != 0 || heads[2].kind != kindSeek || heads[3].kind != 0 ||
		heads[0].last != 10 || heads[2].first != fullEvery+5 {
		t.Errorf("%+v", heads)
	}
}

// Parts follow each other without a gap, each begins with a full picture, and a
// crash costs the block that was not complete, wherever it happens.
func TestParts(t *testing.T) {
	small(t)
	p, dir := newPictures(t)
	var done []string
	p.parts.done = func(path string) { done = append(done, filepath.Base(path)) }
	want := []string{"SF0 a ", "SF1 a ", "SF2 a "}
	for n := range int64(3) {
		at := n * fullEvery
		p.asked = at
		p.update(at, true, "F"+string(rune('0'+n))+" ")
		p.update(at+1, false, "a ")
	}
	p.mu.Lock()
	must(t, p.endBlock())
	p.mu.Unlock()
	crashed := t.TempDir()
	must(t, os.CopyFS(crashed, os.DirFS(dir)))
	must(t, p.close(90_000))

	blocks, heads := contents(t, dir)
	_, parts := joined(t, dir, PicturesEnding)
	if !slices.Equal(blocks, want) || parts != 3 || len(done) != 3 {
		t.Fatalf("%q in %d parts, complete %v", blocks, parts, done)
	}
	for _, h := range heads {
		if h.kind != kindSeek|kindPart {
			t.Errorf("%+v", heads)
		}
	}
	whole, _ := joined(t, dir, PicturesEnding)

	last := filepath.Join(crashed, partName(parts, PicturesEnding))
	content, err := os.ReadFile(last)
	must(t, err)
	index, err := os.ReadFile(filepath.Join(crashed, indexName))
	must(t, err)
	for name, c := range map[string]struct {
		last, index []byte
		left        int
	}{
		"after a block":           {content, index, 3},
		"in a block":              {append(bytes.Clone(content), "b\x00\x00\x00half"...), index, 3},
		"before the index had it": {content, index[:len(index)-headSize], 3},
		"in the middle":           {content[:len(content)-1], index, 2},
		"at the beginning":        {nil, index[:len(index)-headSize], 2},
	} {
		dir := t.TempDir()
		must(t, os.CopyFS(dir, os.DirFS(crashed)))
		must(t, os.WriteFile(filepath.Join(dir, filepath.Base(last)), c.last, 0o600))
		must(t, os.WriteFile(filepath.Join(dir, indexName), c.index, 0o600))
		// As if it was just moving a block from one part to the next.
		before, err := os.OpenFile(filepath.Join(dir, partName(2, PicturesEnding)), os.O_APPEND|os.O_WRONLY, 0)
		must(t, err)
		_, err = before.WriteString("b\x00\x00\x00moved")
		must(t, errors.Join(err, before.Close()))
		st, repaired, err := Repair(dir)
		must(t, err)
		t.Log(name)
		got, _ := contents(t, dir)
		file, _ := joined(t, dir, PicturesEnding)
		if !repaired || !slices.Equal(got, want[:c.left]) || st.Bytes != int64(len(file)) || st.Blocks != int64(c.left) {
			t.Errorf("crash %s: %q %+v, %d bytes", name, got, st, len(file))
		}
		if c.left == 3 && !bytes.Equal(file, whole) {
			t.Errorf("crash %s: another file than without a crash", name)
		}
		if _, repaired, err := Repair(dir); repaired || err != nil {
			t.Errorf("crash %s: repaired twice, %v", name, err)
		}
	}
}

// Too much in an hour leaves full pictures only, until it is calm again.
func TestSparsePictures(t *testing.T) {
	p, dir := newPictures(t)
	for _, s := range []struct {
		ms    int64
		full  bool
		text  string
		spent int64 // before it
	}{
		{ms: 0, full: true, text: "F1 "},
		{ms: 1, text: "a "},
		{ms: 2, text: "lost ", spent: reserve + 1_000_000},
		{ms: 3, full: true, text: "early "},
		{ms: sparseEvery - 1, text: "lost "},
		{ms: sparseEvery, full: true, text: "F2 "},
		{ms: sparseEvery + 1, text: "lost "},
		{ms: 60_000, text: "lost "}, // calm, but this needs a full one before it
		{ms: 60_001, full: true, text: "F3 "},
		{ms: 60_002, text: "b "},
	} {
		p.budget -= s.spent
		p.wantsFull(s.ms)
		p.update(s.ms, s.full, s.text)
	}
	must(t, p.close(60_003))
	blocks, heads := contents(t, dir)
	if want := []string{"SF1 a ", "SF2 ", "SF3 b "}; !slices.Equal(blocks, want) {
		t.Errorf("kept %q, want %q", blocks, want)
	} else if heads[1].kind != kindSeek|kindSparse || heads[2].kind != kindSeek {
		t.Errorf("%+v", heads)
	}
}

// Full pictures that are too much themselves are left out until the time has made
// up for them.
func TestLargeFullPictures(t *testing.T) {
	p, dir := newPictures(t)
	p.update(0, true, "F1 ")
	p.budget = -maxBehind - hourly/360 // 10 s more
	for ms := int64(sparseEvery); ms <= 4*sparseEvery; ms += sparseEvery {
		if asked := p.wantsFull(ms); asked != (ms == 15_000) {
			t.Errorf("at %d ms asks for a full picture: %v", ms, asked)
		}
		p.asked = ms
		p.update(ms, true, "F"+strconv.FormatInt(ms/1000, 10)+" ")
	}
	must(t, p.close(30_000))
	blocks, heads := contents(t, dir)
	if want := []string{"SF1 ", "SF15 ", "SF20 "}; !slices.Equal(blocks, want) || heads[1].kind&kindSparse == 0 {
		t.Errorf("kept %q, want %q: %+v", blocks, want, heads)
	}
}

// While the disk is full pictures are missing, and the recording goes on after it.
func TestFullDisk(t *testing.T) {
	small(t)
	p, dir := newPictures(t)
	p.update(0, true, "F1 ")
	must(t, p.endBlock())
	disk := p.parts.f
	readOnly, err := os.Open(disk.Name())
	must(t, err)
	p.parts.f = readOnly
	p.update(1_000, false, "lost ")
	for ms := int64(2_000); ms < 20_000; ms += 1_000 {
		p.wantsFull(ms)
		p.update(ms, true, "lost ")
	}
	p.parts.f = disk
	p.update(20_000, false, "needs a full one ")
	p.asked = 21_000
	p.update(21_000, true, "F2 ")
	p.update(21_001, false, "a ")
	must(t, p.close(22_000))
	blocks, heads := contents(t, dir)
	if want := []string{"SF1 ", "SF2 a "}; !slices.Equal(blocks, want) || heads[1].kind&kindGap == 0 || p.missed != 21_000 {
		t.Errorf("%q %+v, missed %d ms", blocks, heads, p.missed)
	}
}

// An update that does not end is not written without a limit, and what comes
// after it is recorded.
func TestEndlessUpdate(t *testing.T) {
	p, dir := newPictures(t)
	p.update(0, true, "F1 ")
	must(t, p.endBlock())
	p.beginUpdate(1_000, []byte("S"))
	for msg := make([]byte, 16<<20); p.keep && p.size <= 2*maxUpdate; {
		p.add(msg)
	}
	p.endUpdate(true)
	if p.size > maxUpdate+16<<20 || !p.wantsFull(6_000) {
		t.Fatalf("%d bytes of one update were taken", p.size)
	}
	p.update(6_001, true, "F2 ")
	must(t, p.close(7_000))
	blocks, heads := contents(t, dir)
	if want := []string{"SF1 ", "SF2 "}; !slices.Equal(blocks, want) || heads[1].kind&kindGap == 0 {
		t.Errorf("%d blocks: %+v", len(blocks), heads)
	}
}

func TestInput(t *testing.T) {
	small(t)
	dir := t.TempDir()
	i, err := createInput(dir, func(string) {})
	must(t, err)
	i.pointer(5, byOwner, 1, 1, 0)
	i.pointer(20, byOwner, 2, 2, 0) // too soon
	i.pointer(30, byOwner, 3, 3, 0) // but this is where it stays
	i.key(400, byOwner, true, 'x', 0, "x")
	i.key(410, byOwner, false, 'x', 0, "x")
	i.key(420, byOwner, true, 0xffe3, 0, "")
	i.key(430, byOwner, true, 0, 0x30, "")
	i.key(440, byOwner, false, 'x', 0x30, "x")
	i.pointer(500, byOwner, 4, 4, 1)
	i.pointer(510, byOwner, 4, 4, 0)
	i.flush() // ends a part
	i.paste(600, byOwner, []byte("move \"quoted\"\n你"))
	i.paste(700, byOwner, bytes.Repeat([]byte("s"), maxPaste+1))
	i.pointer(800, byOwner, 5, 5, 0)
	i.event(810, byGuest, inputBegin, "lina")
	i.pointer(820, byGuest, 6, 6, 0)
	i.pointer(830, byGuest, 7, 7, 0) // too soon
	i.pointer(840, byOwner, 8, 8, 0) // too soon too
	i.pointer(850, byGuest, 7, 7, 1) // the owner has other buttons
	i.key(860, byGuest, true, 'y', 0, "y")
	i.event(870, byGuest, inputEnd)
	i.close()
	got, parts := joined(t, dir, InputEnding)
	if parts < 2 || i.parts.size() != int64(len(got)) {
		t.Errorf("%d parts, %d bytes", parts, i.parts.size())
	}
	pointer := `[5,0,"move",1,1]
[30,0,"move",3,3]
[500,0,"buttons",4,4,1]
[510,0,"buttons",4,4,0]
[800,0,"move",5,5]
[810,1,"begin","lina"]
[820,1,"move",6,6]
[830,1,"move",7,7]
[840,0,"move",8,8]
[850,1,"buttons",7,7,1]
[870,1,"end"]
`
	keys := []string{
		`[400,0,"down",120,"x"]`, `[410,0,"up",120]`, `[420,0,"down",65507]`, `[430,0,"down",0,"",48]`, `[440,0,"up",120,48]`, `[600,0,"paste","move \"quoted\"\n你"]`,
		`[700,0,"paste",{"bytes":65537,"sha256":"`, `[860,1,"down",121,"y"]`,
	}
	for _, want := range append(strings.Split(strings.TrimSpace(pointer), "\n"), keys...) {
		if !strings.Contains(string(got), want) {
			t.Errorf("%s is not in\n%s", want, got)
		}
	}

	// Who may not read the keys gets the pointer, and nothing that is unclear.
	odd := `{"who":"me"}` + "\n" + `[1,0,"MOVE"]` + "\n" + `[1,0]` + "\n" + `[1,0,"mov`
	shown, err := io.ReadAll(PointerOnly(io.NopCloser(strings.NewReader(string(got) + odd))))
	must(t, err)
	if string(shown) != pointer {
		t.Errorf("shown\n%s\nwant\n%s", shown, pointer)
	}
}
