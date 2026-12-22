package zmodem

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// chanLink is a Link over channels. A test or a second session is its other
// end.
type chanLink struct {
	in  <-chan []byte
	out chan<- []byte
}

func (l chanLink) Next(ctx context.Context) ([]byte, error) {
	select {
	case p, ok := <-l.in:
		if !ok {
			return nil, io.EOF
		}
		return p, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l chanLink) Write(p []byte) (int, error) {
	l.out <- bytes.Clone(p)
	return len(p), nil
}

func pipe() (a, b chanLink) {
	x, y := make(chan []byte, 1<<16), make(chan []byte, 1<<16)
	return chanLink{x, y}, chanLink{y, x}
}

type memSink struct {
	bytes.Buffer
	file File
	err  error
}

func (m *memSink) Close(err error) error { m.err = err; return nil }

type memSource struct {
	io.Reader
	file File
	err  error
	done bool
}

func (m *memSource) File() File     { return m.file }
func (m *memSource) Done(err error) { m.err, m.done = err, true }

func source(name string, data []byte) *memSource {
	return &memSource{Reader: bytes.NewReader(data), file: File{Name: name, Size: int64(len(data))}}
}

func randomBytes(n int) []byte {
	r := rand.New(rand.NewPCG(1, uint64(n)))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// fast shortens the timing for one test.
func fast(t *testing.T) {
	t.Helper()
	p, i, k, q := probeTimeout, idleTimeout, keepAlive, quietAfter
	probeTimeout, idleTimeout, keepAlive, quietAfter = 300*time.Millisecond, 600*time.Millisecond, 100*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { probeTimeout, idleTimeout, keepAlive, quietAfter = p, i, k, q })
}

const (
	szStart = "**\x18B00000000000000\r\x8a\x11"
	rzStart = "**\x18B0100000023be50\r\x8a\x11"
)

func TestDetector(t *testing.T) {
	cases := map[string]struct {
		in   string
		show string
		kind Kind
		rest string
	}{
		"sz":              {"rz\r" + szStart, "rz\r", HostSends, "\r\x8a\x11"},
		"rz":              {"rz waiting to receive." + rzStart, "rz waiting to receive.", HostReceives, "\r\x8a\x11"},
		"plain":           {"hello ** world\r\n", "hello ** world\r\n", None, ""},
		"markdown":        {"**bold** *\r\n", "**bold** *\r\n", None, ""},
		"wrong checksum":  {"**\x18B0100000023be51\r", "**\x18B0100000023be51\r", None, ""},
		"other header":    {"**\x18B0800000000022d\r", "**\x18B0800000000022d\r", None, ""},
		"upper case text": {"**\\x18B00000000000000", "**\\x18B00000000000000", None, ""},
		"one pad":         {"*\x18B00000000000000\r", "*\x18B00000000000000\r", None, ""},
		"after a false one": {
			"**\x18Bxx " + szStart, "**\x18Bxx ", HostSends, "\r\x8a\x11",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			for _, split := range []int{0, 1} { // at once, then byte by byte
				var d Detector
				var show strings.Builder
				kind, rest := None, ""
				chunks := []string{c.in}
				if split == 1 {
					chunks = strings.Split(c.in, "")
				}
				for i, chunk := range chunks {
					out, k, r := d.Feed([]byte(chunk))
					show.Write(out)
					if k != None {
						kind, rest = k, string(r)+strings.Join(chunks[i+1:], "")
						break
					}
				}
				want := c.show
				if split == 1 && c.kind != None {
					want += "**" // shown before the rest arrived
				}
				if show.String() != want || kind != c.kind || rest != c.rest {
					t.Errorf("split %d: show %q kind %d rest %q", split, show.String(), kind, rest)
				}
			}
		})
	}
}

// A prompt may end in '*': only output from the CAN of a header on is kept
// back, and Flush gives it out.
func TestDetectorKeepsNoPrompt(t *testing.T) {
	var d Detector
	for _, prompt := range []string{"*", "**", "host ** ", "**\x1b[0m"} {
		if show, _, _ := d.Feed([]byte(prompt)); string(show) != prompt || d.Holding() {
			t.Errorf("Feed(%q) = %q, holding %v", prompt, show, d.Holding())
		}
	}
	if show, _, _ := d.Feed([]byte("**\x18B")); string(show) != "**" || !d.Holding() {
		t.Fatalf("show %q, holding %v", show, d.Holding())
	}
	if got := d.Flush(); string(got) != "\x18B" || d.Holding() {
		t.Errorf("Flush = %q", got)
	}
}

// Random output must never be taken for a start, and must pass unchanged.
func TestDetectorPassesBinaryOutput(t *testing.T) {
	data := bytes.ReplaceAll(randomBytes(1<<20), []byte("a"), []byte("**\x18B0"))
	var d Detector
	var out []byte
	for i := 0; i < len(data); i += 1000 {
		show, kind, _ := d.Feed(data[i:min(i+1000, len(data))])
		if kind != None {
			t.Fatalf("false start at %d", i)
		}
		out = append(out, show...)
	}
	if out = append(out, d.Flush()...); !bytes.Equal(out, data) {
		t.Fatal("output changed")
	}
}

// What is typed into the terminal must not be able to run a command.
func TestSentBytesHaveNoControlCharacters(t *testing.T) {
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	for _, sent := range [][]byte{
		binHeader(zdata, [4]byte{'\n', '\r', 3, 4}), subpacket(all, crcG), subpacket([]byte("rm -rf /\n"), crcW),
		hexHeader(zrinit, [4]byte{0, 0, 10, 13}),
	} {
		for i, b := range sent {
			if b&0x60 == 0 && b != dle && b != killLine && b != bell && b != 0x8d && b != 0x8a {
				t.Errorf("byte %d of %q is a control character", i, sent)
			}
		}
	}
}

// roundTrip runs Send against Receive. The start headers are left out, and
// the question for free space, which sz never gets, is answered here.
func roundTrip(t *testing.T, files []*memSource) (got []*memSink, sendErr, recvErr error) {
	t.Helper()
	toSend, sender := make(chan []byte, 1<<16), make(chan []byte, 1<<16)
	receiverIn := make(chan []byte, 1<<16)
	go func() {
		for p := range sender {
			if bytes.Equal(p, hexHeader(zfreecnt, [4]byte{})) {
				toSend <- hexHeader(zack, [4]byte{})
				continue
			}
			receiverIn <- p
		}
	}()
	done := make(chan error, 1)
	go func() {
		_, err := Receive(t.Context(), chanLink{receiverIn, toSend}, nil, func(_ context.Context, f File) (Sink, error) {
			if f.Name == "unwanted" {
				return nil, ErrSkip
			}
			got = append(got, &memSink{file: f})
			return got[len(got)-1], nil
		})
		done <- err
	}()
	_, sendErr = Send(t.Context(), chanLink{toSend, sender}, nil, func(context.Context) ([]Source, error) {
		var out []Source
		for _, f := range files {
			out = append(out, f)
		}
		return out, nil
	})
	recvErr = <-done
	close(sender)
	return got, sendErr, recvErr
}

func TestRoundTrip(t *testing.T) {
	files := []*memSource{
		source("a b.bin", randomBytes(300_000)), source("unwanted", []byte("x")),
		source("empty", nil), source("zażółć.txt", []byte("hello\n")),
	}
	got, sendErr, recvErr := roundTrip(t, files)
	if sendErr != nil || recvErr != nil {
		t.Fatalf("send: %v, receive: %v", sendErr, recvErr)
	}
	if len(got) != 3 || got[0].file.Name != "a b.bin" || got[2].file.Name != "zażółć.txt" {
		t.Fatalf("got %d files", len(got))
	}
	if !bytes.Equal(got[0].Bytes(), randomBytes(300_000)) || got[1].Len() != 0 || got[2].String() != "hello\n" {
		t.Error("content differs")
	}
	if got[0].file.Size != 300_000 || got[0].err != nil {
		t.Errorf("first file: %+v, %v", got[0].file, got[0].err)
	}
	if !errors.Is(files[1].err, ErrSkip) || files[0].err != nil || !files[3].done {
		t.Errorf("outcomes: %v, %v", files[1].err, files[0].err)
	}
}

// A file that contains the header is not a transfer: its text is shown, and
// only what a shell cannot run was typed.
func TestNoPeer(t *testing.T) {
	fast(t)
	for name, run := range map[string]func(Link) ([]byte, error){
		"sz": func(l Link) ([]byte, error) {
			return Receive(t.Context(), l, []byte("rest of the file\r\n$ "), nil)
		},
		"rz": func(l Link) ([]byte, error) {
			return Send(t.Context(), l, []byte("rest of the file\r\n$ "), nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			link, _ := pipe()
			out, err := run(link)
			if !errors.Is(err, ErrNoPeer) || string(out) != "rest of the file\r\n$ " {
				t.Fatalf("out %q, err %v", out, err)
			}
		})
	}
}

func TestDamagedDataEndsTheTransfer(t *testing.T) {
	fast(t)
	link, host := pipe()
	bad := subpacket([]byte("hello"), crcE)
	bad[1] ^= 1
	_, _ = host.Write(append(binHeader(zfile, [4]byte{}), subpacket([]byte("f\x005 0\x00"), crcW)...))
	go func() {
		for { // until it asks for the data
			p, err := host.Next(t.Context())
			if err != nil {
				return
			}
			if bytes.Contains(p, []byte("B09")) {
				break
			}
		}
		_, _ = host.Write(append(binHeader(zdata, [4]byte{}), bad...))
		_, _ = host.Write([]byte("junk\x01\r\n$ "))
	}()
	sink := &memSink{}
	out, err := Receive(t.Context(), link, nil, func(context.Context, File) (Sink, error) { return sink, nil })
	if !errors.Is(err, errProtocol) || !errors.Is(sink.err, errProtocol) || string(out) != "$ " {
		t.Fatalf("out %q, err %v, sink %v", out, err, sink.err)
	}
}

func TestSilentHostTimesOut(t *testing.T) {
	fast(t)
	link, host := pipe()
	_, _ = host.Write(append(binHeader(zfile, [4]byte{}), subpacket([]byte("f\x005 0\x00"), crcW)...))
	sink := &memSink{}
	_, err := Receive(t.Context(), link, nil, func(context.Context, File) (Sink, error) { return sink, nil })
	if !errors.Is(err, ErrTimeout) || !errors.Is(sink.err, ErrTimeout) {
		t.Fatalf("err %v, sink %v", err, sink.err)
	}
}

// fuzzHost answers a transfer with fuzzed output and then hangs up.
func fuzzHost(t *testing.T, data []byte, transfer func(chanLink)) {
	in := make(chan []byte, 1)
	in <- data
	close(in)
	out := make(chan []byte, 1<<12)
	go func() {
		for range out {
		}
	}()
	transfer(chanLink{in, out})
	close(out)
}

func FuzzReceive(f *testing.F) {
	f.Add([]byte(szStart))
	f.Add(append(binHeader(zfile, [4]byte{}), subpacket([]byte("f\x005 0\x00"), crcW)...))
	f.Fuzz(func(t *testing.T, data []byte) {
		fuzzHost(t, data, func(l chanLink) {
			_, _ = Receive(t.Context(), l, nil, func(context.Context, File) (Sink, error) { return &memSink{}, nil })
		})
	})
}

func FuzzSend(f *testing.F) {
	ack, ready := hexHeader(zack, [4]byte{}), hexHeader(zrinit, [4]byte{})
	f.Add(ack)
	f.Add(slices.Concat(ack, hexHeader(zrpos, [4]byte{}), ready, hexHeader(zfin, [4]byte{})))
	f.Add(slices.Concat(ack, hexHeader(zskip, [4]byte{})))
	f.Fuzz(func(t *testing.T, data []byte) {
		fuzzHost(t, data, func(l chanLink) {
			_, _ = Send(t.Context(), l, nil, func(context.Context) ([]Source, error) {
				return []Source{source("f", []byte("hello"))}, nil
			})
		})
	})
}

// Whatever the output and wherever it is cut, nothing of it is lost or
// changed unless a transfer starts, and it starts at any cut.
func FuzzDetector(f *testing.F) {
	f.Add([]byte("text "+szStart), 9)
	f.Add([]byte("a prompt **\x18B0"), 12)
	f.Fuzz(func(t *testing.T, data []byte, cut int) {
		if cut < 0 || cut > len(data) {
			return
		}
		var whole, split Detector
		_, want, _ := whole.Feed(bytes.Clone(data))
		show, kind, _ := split.Feed(bytes.Clone(data[:cut]))
		shown := bytes.Clone(show)
		if kind == None {
			show, kind, _ = split.Feed(bytes.Clone(data[cut:]))
			shown = append(shown, show...)
		}
		if kind != want {
			t.Fatalf("cut at %d: kind %v, want %v", cut, kind, want)
		}
		if kind == None && !bytes.Equal(append(shown, split.Flush()...), data) {
			t.Fatalf("cut at %d: the output changed", cut)
		}
	})
}
