package desktoprec

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/klauspost/compress/zstd"

	"github.com/WangYihang/Platypus/internal/log"
)

const (
	blockSize = 8 << 20 // unpacked: large ones pack scrolling well
	blockAge  = 10_000  // ms: what a crash costs
	fullEvery = 30_000  // ms between seek points
	// changes since the last one make another: a blinking cursor does not.
	changes = 64 << 10
	// answerWait: an update this long after a full picture was asked for may be it.
	answerWait = 10_000 // ms

	// More than hourly MB an hour, with a reserve for 10 s, leaves only full
	// pictures, one in sparseEvery ms.
	hourly      = 1 << 30
	sparseEvery = 5_000
	reserve     = 10 * hourly / 3600
	// maxBehind over that, there are none: full pictures alone can be too much.
	maxBehind = 256 << 20

	// maxUpdate is more than the largest screen needs. An update that does not end
	// would pass the limit above, and what a head of a block can say.
	maxUpdate = 256 << 20

	// window is how far back zstd looks: a screen of 1920x1080 is 6 MB. It is
	// most of the memory of a recording.
	window = 8 << 20
)

// indexName is the index while it is written. It is there until the last part has it.
const indexName = "index"

// pictures writes the file of the pictures as they come: it keeps none.
type pictures struct {
	mu    sync.Mutex
	parts *parts
	index *os.File
	zstd  *zstd.Encoder
	line  int   // the length of the header
	count int64 // of blocks
	ended bool

	open  bool // a block, at begins
	head  head
	begin int64
	plain int // its size unpacked

	now       int64 // of the update that is being read
	reading   bool
	keep      bool   // whether it is written
	candidate bool   // it may be a full picture, and gets its own block
	sizeMsg   []byte // for a player that begins with it; nil after the first message
	size      int64  // of its messages so far

	sparse          bool // only full pictures
	broken          bool // nothing can be written: only a full picture goes on
	missed          int64
	written         int64 // when the last picture was written
	changed         int64 // since the last full picture, in bytes
	lastFull, asked int64

	budget, budgetAt int64
}

func createPictures(dir string, h Header, done func(string)) (*pictures, error) {
	line, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	line = append(line, '\n')
	packer, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(window), zstd.WithLowerEncoderMem(true))
	if err != nil {
		return nil, err
	}
	index, err := os.OpenFile(filepath.Join(dir, indexName), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600) //nolint:gosec // G304: <spool>/<random id>/index
	if err != nil {
		return nil, err
	}
	_, err = index.Write(head{packedLength: uint32(len(line))}.append(nil, lineMark)) //nolint:gosec // G115: a short line
	if err != nil {
		return nil, errors.Join(err, index.Close())
	}
	files, err := createParts(dir, PicturesEnding, done)
	if err != nil {
		return nil, errors.Join(err, index.Close())
	}
	p := &pictures{parts: files, index: index, zstd: packer, line: len(line), budget: reserve, lastFull: -sparseEvery}
	if err := files.write(line, false); err != nil {
		return nil, errors.Join(err, index.Close(), files.f.Close())
	}
	return p, nil
}

// beginUpdate is told that an update of the desktop came at ms.
func (p *pictures) beginUpdate(ms int64, size []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now, p.reading, p.sizeMsg, p.size = ms, true, size, 0
	if p.left(ms) < 0 {
		p.sparse = true
	}
	onlyFull := p.sparse || p.broken
	awaited := p.lastFull < 0 || p.asked > p.lastFull && ms-p.asked < answerWait
	p.candidate = awaited && (!onlyFull || ms-p.lastFull >= sparseEvery) && p.left(ms) > -maxBehind
	p.keep = !p.ended && (p.candidate || !onlyFull)
}

// add keeps messages of the update.
func (p *pictures) add(msg []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.keep {
		return
	}
	err := errEndless
	if p.size <= maxUpdate {
		err = p.write(msg)
	}
	if err != nil {
		p.lose(err)
	}
}

var errEndless = errors.New("the desktop sent an update that is too large")

func (p *pictures) write(msg []byte) error {
	if p.open && p.candidate && p.sizeMsg != nil {
		if err := p.endBlock(); err != nil {
			return err
		}
	}
	if !p.open {
		if err := p.beginBlock(); err != nil {
			return err
		}
	}
	if p.candidate && p.sizeMsg != nil {
		if err := p.message(p.sizeMsg); err != nil {
			return err
		}
	}
	p.sizeMsg = nil
	p.size += int64(len(msg))
	return p.message(msg)
}

func (p *pictures) message(msg []byte) error {
	p.head.last = uint32(p.now) //nolint:gosec // G115: 49 days
	p.plain += 8 + len(msg)
	frame := binary.LittleEndian.AppendUint32(make([]byte, 0, 8), uint32(p.now)) //nolint:gosec // G115: 49 days
	frame = binary.LittleEndian.AppendUint32(frame, uint32(len(msg)))            //nolint:gosec // G115: rfb bounds a message
	if _, err := p.zstd.Write(frame); err != nil {
		return err
	}
	_, err := p.zstd.Write(msg)
	return err
}

// endUpdate is told that the update is over, and whether it painted all.
func (p *pictures) endUpdate(full bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reading = false
	switch {
	case !p.keep:
		p.changed = changes
		return
	case p.size == 0:
		return
	case p.candidate && full:
		p.fullPicture()
	case p.sparse || p.broken:
		p.drop()
		p.changed = changes
		return
	default:
		p.changed += p.size
	}
	p.written = p.now
	if p.plain >= blockSize || p.sparse {
		if err := p.endBlock(); err != nil {
			p.lose(err)
		}
	}
}

// fullPicture makes the block, which begins with this update, a seek point.
func (p *pictures) fullPicture() {
	p.lastFull, p.changed = p.now, 0
	p.head.kind |= kindSeek
	if p.broken {
		p.broken = false
		p.missed += p.now - p.written
		p.head.kind |= kindGap
	}
	if p.sparse = p.sparse && p.left(p.now) <= reserve/2; p.sparse {
		p.head.kind |= kindSparse
	}
	if p.count > 0 && p.parts.end >= partSize && p.parts.nextWith(p.begin) {
		p.begin = 0
		p.head.kind |= kindPart
	}
}

// left is how much may be written at ms before there is too much.
func (p *pictures) left(ms int64) int64 {
	p.budget = min(reserve, p.budget+(ms-p.budgetAt)*hourly/3_600_000)
	p.budgetAt = ms
	return p.budget
}

// wantsFull says whether to ask for a full picture at ms, and takes it that
// this happens.
func (p *pictures) wantsFull(ms int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	every := int64(fullEvery)
	if p.sparse || p.broken {
		every = sparseEvery
	}
	if p.changed < changes || ms-max(p.lastFull, p.asked) < every || p.left(ms) <= -maxBehind {
		return false
	}
	p.asked = ms
	return true
}

// age ends a block that has waited long.
func (p *pictures) age(ms int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open && !p.reading && ms-int64(p.head.first) >= blockAge {
		if err := p.endBlock(); err != nil {
			p.lose(err)
		}
	}
}

func (p *pictures) beginBlock() error {
	p.begin, p.head, p.plain = p.parts.end, head{first: uint32(p.now)}, 0 //nolint:gosec // G115: 49 days
	if p.count == 0 || p.begin == 0 {
		p.head.kind = kindPart
	}
	if err := p.parts.write(p.head.append(nil, openMark), !p.broken); err != nil {
		return err
	}
	p.open = true
	p.zstd.Reset(packed{p})
	return nil
}

// packed takes the block from zstd.
type packed struct{ p *pictures }

func (w packed) Write(b []byte) (int, error) {
	w.p.budget -= int64(len(b))
	if err := w.p.parts.write(b, !w.p.broken); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (p *pictures) endBlock() error {
	if !p.open {
		return nil
	}
	if err := p.zstd.Close(); err != nil {
		return err
	}
	p.head.packedLength = uint32(p.parts.end - p.begin - headSize) //nolint:gosec // G115: 10 s
	if _, err := p.parts.f.WriteAt(p.head.append(nil, blockMark), p.begin); err != nil {
		return err
	}
	if _, err := p.index.WriteAt(p.head.append(nil, indexMark), (p.count+1)*headSize); err != nil {
		return err
	}
	p.count++
	p.open = false
	return nil
}

// drop forgets the block.
func (p *pictures) drop() {
	if p.open {
		p.open = false
		p.parts.end = p.begin
		_ = p.parts.f.Truncate(p.begin)
	}
}

// lose is told that a picture could not be written. The desktop goes on, and the
// recording with the next full picture that can be.
func (p *pictures) lose(err error) {
	if !p.broken {
		log.L.Error("desktop_recording_interrupted", "dir", p.parts.dir, "error", err.Error())
		if p.open {
			p.written = min(p.written, int64(p.head.first))
		}
	}
	p.drop()
	p.broken, p.keep, p.changed = true, false, changes
}

// close writes the index. The error says that it is missing: see Repair.
func (p *pictures) close(ms int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.endBlock(); err != nil {
		p.lose(err)
	}
	p.ended, p.keep = true, false
	if p.broken {
		p.missed += ms - p.written
	}
	err := appendIndex(p.parts, p.index, p.line, p.count)
	err = errors.Join(err, p.index.Close())
	if err != nil {
		return errors.Join(err, p.parts.f.Close())
	}
	if err := os.Remove(p.index.Name()); err != nil {
		return err
	}
	p.parts.close()
	return nil
}

// appendIndex writes the index of count blocks to the end of the last part.
func appendIndex(to *parts, index *os.File, line int, count int64) error {
	from := io.NewSectionReader(index, headSize, count*headSize)
	for buf := make([]byte, 32<<10); ; {
		n, err := io.ReadFull(from, buf)
		if n > 0 {
			if err := to.write(buf[:n], true); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return to.write(appendFooter(nil, line, int(count)), true)
		}
		if err != nil {
			return err
		}
	}
}
