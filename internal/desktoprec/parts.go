package desktoprec

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// The endings of the parts of a recording.
const (
	PicturesEnding = ".desktop"
	InputEnding    = ".input"
)

// partSize and inputPart are about how large a part gets. Variables for tests.
var (
	partSize  int64 = 64 << 20
	inputPart int64 = 4 << 20
)

// A write that fails is tried again for so long, while the desktop waits.
var retryFor, retryEvery = 5 * time.Second, 200 * time.Millisecond

func partName(n int, ending string) string { return fmt.Sprintf("%06d%s", n, ending) }

// parts writes one file as several, one after the other.
type parts struct {
	dir, ending string
	done        func(path string) // takes a part that is complete
	f           *os.File
	n           int
	end         int64 // of what is written in this part
	before      int64 // the size of the parts before
}

func createParts(dir, ending string, done func(string)) (*parts, error) {
	p := &parts{dir: dir, ending: ending, done: done}
	f, err := p.create()
	if err != nil {
		return nil, err
	}
	p.f, p.n = f, 1
	return p, nil
}

func (p *parts) create() (*os.File, error) {
	path := filepath.Join(p.dir, partName(p.n+1, p.ending))
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600) //nolint:gosec // G304: <spool>/<random id>/<number>
}

// WriteWhole writes all of b at end, or nothing.
func WriteWhole(f *os.File, b []byte, end int64) error {
	_, err := f.WriteAt(b, end)
	if err != nil {
		_ = f.Truncate(end) // half a line or block would spoil what follows
	}
	return err
}

// write writes all of b or nothing. patient: it tries again for a while.
func (p *parts) write(b []byte, patient bool) error {
	for began := time.Now(); ; time.Sleep(retryEvery) {
		err := WriteWhole(p.f, b, p.end)
		if err == nil {
			p.end += int64(len(b))
			return nil
		}
		if !patient || time.Since(began) >= retryFor {
			return err
		}
	}
}

// next begins a part. If it cannot, this one only gets larger.
func (p *parts) next() bool { return p.nextWith(p.end) }

// nextWith begins a part with what this one has from at on.
func (p *parts) nextWith(at int64) bool {
	f, err := p.create()
	if err != nil {
		return false
	}
	moved, err := io.Copy(f, io.NewSectionReader(p.f, at, p.end-at))
	if err == nil {
		err = p.f.Truncate(at)
	}
	if err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return false
	}
	p.close()
	p.before += at
	p.f, p.end = f, moved
	p.n++
	return true
}

func (p *parts) size() int64 { return p.before + p.end }

// close completes the last part.
func (p *parts) close() {
	_ = p.f.Close()
	p.done(p.f.Name())
}
