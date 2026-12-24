package desktoprec

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"slices"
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

func newPictures(t *testing.T) (*pictures, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "r.desktop")
	p, err := createPictures(path, Header{Version: 1, Protocol: "rfb", Width: 8, Height: 4})
	must(t, err)
	return p, path
}

// contents are the messages of each block, as the index finds them.
func contents(t *testing.T, path string) (blocks []string, heads []head) {
	t.Helper()
	file, err := os.ReadFile(path)
	must(t, err)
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
		packed := file[at+headSize : at+headSize+h.packedLength]
		plain, err := unpack.DecodeAll(packed, nil)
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
	p, path := newPictures(t)
	add := func(ms int64, full bool, text string) {
		t.Helper()
		must(t, p.add(ms, full, [][]byte{[]byte(text)}))
	}
	add(0, true, "F1 ")
	add(10, false, "a ")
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
	add(fullEvery+5, true, "F2 ")
	if p.wantsFull(3 * fullEvery) {
		t.Error("asks although nothing changed")
	}
	p.age(fullEvery + 5 + blockAge) // as nothing follows, the block is written alone
	add(fullEvery+6+blockAge, false, "b ")
	must(t, p.close())
	if err := p.add(60_000, true, [][]byte{{1}}); err == nil {
		t.Error("takes pictures after its end")
	}

	want := []string{"F1 a ", "F2 ", "b "}
	blocks, heads := contents(t, path)
	if !slices.Equal(blocks, want) || heads[0].kind != kindSeek || heads[1].kind != kindSeek || heads[2].kind != 0 ||
		heads[0].last != 10 || heads[1].first != fullEvery+5 {
		t.Fatalf("%q %+v", blocks, heads)
	}

	// The file as a crash leaves it: with no index, or in the middle of a block.
	whole, err := os.ReadFile(path)
	must(t, err)
	end := len(whole) - footerSize - len(want)*headSize
	for cut, left := range map[int]int{len(whole): 3, len(whole) - 3: 3, end + headSize + 2: 3, end: 3, end - 1: 2, p.line + 5: 0} {
		must(t, os.WriteFile(path, whole[:cut], 0o600))
		must(t, Repair(path))
		if got, _ := contents(t, path); !slices.Equal(got, want[:left]) {
			t.Errorf("cut off at %d of %d: %q", cut, len(whole), got)
		}
	}
}

// Too much in an hour leaves full pictures only, until it is calm again.
func TestSparsePictures(t *testing.T) {
	p, path := newPictures(t)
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
		{ms: sparseEvery, full: true, text: "F2 "},
		{ms: sparseEvery + 1, text: "lost "},
		{ms: 60_000, text: "lost "}, // calm, but this needs a full one before it
		{ms: 60_001, full: true, text: "F3 "},
		{ms: 60_002, text: "b "},
	} {
		p.budgetMu.Lock()
		p.budget -= s.spent
		p.budgetMu.Unlock()
		must(t, p.add(s.ms, s.full, [][]byte{[]byte(s.text)}))
	}
	must(t, p.close())
	blocks, heads := contents(t, path)
	if want := []string{"F1 a ", "F2 ", "F3 b "}; !slices.Equal(blocks, want) {
		t.Errorf("kept %q, want %q", blocks, want)
	} else if heads[1].kind != kindSeek|kindSparse || heads[2].kind != kindSeek {
		t.Errorf("%+v", heads)
	}
}

func TestInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.input")
	i, err := createInput(path)
	must(t, err)
	must(t, i.pointer(5, 1, 1, 0))
	must(t, i.pointer(20, 2, 2, 0)) // too soon
	must(t, i.pointer(30, 3, 3, 0)) // but this is where it stays
	must(t, i.key(400, true, 'x', "x"))
	must(t, i.key(410, false, 'x', "x"))
	must(t, i.key(420, true, 0xffe3, ""))
	must(t, i.pointer(500, 4, 4, 1))
	must(t, i.pointer(510, 4, 4, 0))
	must(t, i.paste(600, []byte("move \"quoted\"\n你")))
	must(t, i.paste(700, bytes.Repeat([]byte("s"), maxPaste+1)))
	must(t, i.pointer(800, 5, 5, 0))
	must(t, i.close())
	got, err := os.ReadFile(path)
	must(t, err)
	pointer := `[5,0,"move",1,1]
[30,0,"move",3,3]
[500,0,"buttons",4,4,1]
[510,0,"buttons",4,4,0]
[800,0,"move",5,5]
`
	keys := []string{
		`[400,0,"down",120,"x"]`, `[410,0,"up",120]`, `[420,0,"down",65507]`, `[600,0,"paste","move \"quoted\"\n你"]`,
		`[700,0,"paste",{"bytes":65537,"sha256":"`,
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
