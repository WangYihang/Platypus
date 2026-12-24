package desktoprec

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"
	"sync/atomic"
)

const (
	blockSize = 8 << 20 // unpacked: large ones pack scrolling well
	blockAge  = 10_000  // ms: what a crash costs
	fullEvery = 30_000  // ms between seek points
	// changes since the last one make another: a blinking cursor does not.
	changes = 64 << 10

	// More than hourly MB an hour, with a reserve for 10 s, leaves only full
	// pictures, one in sparseEvery ms.
	hourly      = 1 << 30
	sparseEvery = 5_000
	reserve     = 10 * hourly / 3600

	// maxFile ends a recording, and with it the desktop.
	maxFile = 2 << 30
)

// ErrFull says that a recording has reached its limit.
var ErrFull = errors.New("the recording has reached its limit of 2 GB: connect again to begin another one")

// pictures writes the file of the pictures. add and close come from one
// goroutine; age may come from another.
type pictures struct {
	f    *os.File
	line int // the length of the header

	mu    sync.Mutex // of the block
	block []byte
	head  head
	ended bool
	queue chan block // no more blocks than this wait, then the desktop does
	done  chan struct{}

	failed atomic.Pointer[error]
	size   atomic.Int64
	index  []byte // of the goroutine that packs, until done

	budgetMu sync.Mutex
	budget   int64
	budgetAt int64

	sparse          bool  // only full pictures
	changed         int64 // since the last full picture, in bytes
	lastFull, asked int64
}

type block struct {
	head
	data []byte
}

func createPictures(path string, h Header) (*pictures, error) {
	line, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: <spool>/<random id>.desktop
	if err != nil {
		return nil, err
	}
	line = append(line, '\n')
	if _, err := f.Write(line); err != nil {
		return nil, errors.Join(err, f.Close(), os.Remove(path))
	}
	p := &pictures{f: f, line: len(line), queue: make(chan block, 1), done: make(chan struct{}), budget: reserve, lastFull: -sparseEvery}
	p.size.Store(int64(len(line)))
	go p.pack()
	return p, nil
}

// add keeps messages that came at ms, unless there is too much.
func (p *pictures) add(ms int64, full bool, parts [][]byte) error {
	if err := p.failed.Load(); err != nil {
		return *err
	}
	if !p.wanted(ms, full) {
		p.changed = changes
		return nil
	}
	n := 0
	for _, part := range parts {
		n += len(part)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended {
		return os.ErrClosed
	}
	if full {
		p.flush()
		p.head.kind = kindSeek
		p.lastFull, p.changed = ms, 0
	} else {
		p.changed += int64(n)
	}
	if len(p.block) == 0 {
		p.head.first = uint32(ms) //nolint:gosec // G115: 49 days
		if p.sparse {
			p.head.kind |= kindSparse
		}
	}
	p.head.last = uint32(ms) //nolint:gosec // G115: 49 days
	p.block = slices.Grow(p.block, 8+n)
	p.block = binary.LittleEndian.AppendUint32(p.block, uint32(ms)) //nolint:gosec // G115: 49 days
	p.block = binary.LittleEndian.AppendUint32(p.block, uint32(n))  //nolint:gosec // G115: rfb bounds an update
	for _, part := range parts {
		p.block = append(p.block, part...)
	}
	if len(p.block) >= blockSize || p.sparse {
		p.flush()
	}
	return nil
}

// wanted says whether to keep a picture. After one that was left out, only a
// full one can be the next.
func (p *pictures) wanted(ms int64, full bool) bool {
	left := p.left(ms)
	if !full {
		p.sparse = p.sparse || left < 0
		return !p.sparse
	}
	if p.sparse && left > reserve/2 || !p.sparse && left >= 0 {
		p.sparse = false
		return true
	}
	p.sparse = true
	return ms-p.lastFull >= sparseEvery
}

// left is how much may be written at ms before there is too much.
func (p *pictures) left(ms int64) int64 {
	p.budgetMu.Lock()
	defer p.budgetMu.Unlock()
	p.budget = min(reserve, p.budget+(ms-p.budgetAt)*hourly/3_600_000)
	p.budgetAt = ms
	return p.budget
}

// wantsFull says whether to ask for a full picture at ms, and takes it that
// this happens.
func (p *pictures) wantsFull(ms int64) bool {
	every := int64(fullEvery)
	if p.sparse {
		every = sparseEvery
	}
	if p.changed < changes || ms-max(p.lastFull, p.asked) < every {
		return false
	}
	p.asked = ms
	return true
}

// age writes a block that has waited long.
func (p *pictures) age(ms int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.ended && len(p.block) > 0 && ms-int64(p.head.first) >= blockAge {
		p.flush()
	}
}

// flush hands the block to pack. The caller holds mu.
func (p *pictures) flush() {
	if len(p.block) > 0 {
		p.queue <- block{p.head, p.block}
	}
	p.block, p.head = nil, head{}
}

// pack writes the blocks. After a failure it only takes them.
func (p *pictures) pack() {
	defer close(p.done)
	for b := range p.queue {
		if p.failed.Load() != nil {
			continue
		}
		packed := encoder.EncodeAll(b.data, make([]byte, headSize, headSize+len(b.data)/4))
		b.packedLength = uint32(len(packed) - headSize) //nolint:gosec // G115: rfb bounds an update
		b.append(packed[:0], blockMark)
		if p.write(packed) {
			p.index = b.append(p.index, indexMark)
			p.budgetMu.Lock()
			p.budget -= int64(len(packed))
			p.budgetMu.Unlock()
		}
	}
}

func (p *pictures) write(b []byte) bool {
	_, err := p.f.Write(b)
	if p.size.Add(int64(len(b))) > maxFile && err == nil {
		err = ErrFull
		p.failed.Store(&err)
		return true
	}
	if err != nil {
		p.failed.Store(&err)
	}
	return err == nil
}

// close writes what is left, and the index. The error is the first one of all.
func (p *pictures) close() error {
	p.mu.Lock()
	p.flush()
	p.ended = true
	close(p.queue)
	p.mu.Unlock()
	<-p.done
	if err := p.failed.Load(); err != nil && !errors.Is(*err, ErrFull) {
		return errors.Join(*err, p.f.Close())
	}
	end := appendFooter(p.index, p.line, len(p.index)/headSize)
	p.size.Add(int64(len(end)))
	_, err := p.f.Write(end)
	return errors.Join(err, p.f.Close())
}
