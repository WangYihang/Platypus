package rfb

import (
	"encoding/binary"
	"slices"
	"sync"

	"github.com/klauspost/compress/zstd"
)

const (
	// maxFeed bounds the pictures that wait to be packed, and one update, which
	// is less than the largest screen has unpacked: guests do without.
	maxFeed = 64 << 20
	// feedWindow is how far back zstd looks in one update.
	feedWindow = 4 << 20
)

// Guests take pictures. Neither call waits for anybody.
type Guests interface {
	// Watching says whether anybody is there.
	Watching() bool
	// Pictures is one update, packed. A full one needs none before it.
	Pictures(packed []byte, full bool)
	// Lost: an update is missing, so that the next must be a full one.
	Lost()
}

// Feed gives the pictures of a session to guests: a Recorder of pictures only.
// Each update is packed once for all, beside the session, as one frame of zstd
// with a length in 32 bits, little-endian, before each message.
type Feed struct {
	to     Guests
	most   int // maxFeed, less in tests
	taking bool
	update []byte
	size   []byte // of the update

	mu      sync.Mutex
	waiting []fedUpdate
	bytes   int
	closed  bool
	news    chan struct{}
}

type fedUpdate struct {
	size  []byte // may be nil
	plain []byte
	full  bool
}

// NewFeed begins a feed, until its Close.
func NewFeed(to Guests) *Feed {
	packer, _ := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(feedWindow), zstd.WithEncoderLevel(zstd.SpeedFastest)) // these options are valid
	f := &Feed{to: to, most: maxFeed, news: make(chan struct{}, 1)}
	go f.pack(packer)
	return f
}

// Close ends the feed.
func (f *Feed) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	f.wake()
}

func (f *Feed) wake() {
	select {
	case f.news <- struct{}{}:
	default:
	}
}

// BeginUpdate implements Recorder.
func (f *Feed) BeginUpdate(size []byte) {
	f.taking, f.update, f.size = f.to.Watching(), nil, size
}

// Picture implements Recorder.
func (f *Feed) Picture(msg []byte) {
	if !f.taking {
		return
	}
	if len(f.update)+len(msg) > f.most {
		f.taking, f.update = false, nil
		f.to.Lost()
		return
	}
	f.update = appendFed(f.update, msg)
}

func appendFed(to, msg []byte) []byte {
	return append(binary.LittleEndian.AppendUint32(to, uint32(len(msg))), msg...) //nolint:gosec // G115: at most maxFeed
}

// EndUpdate implements Recorder.
func (f *Feed) EndUpdate(full bool) {
	if !f.taking || f.update == nil {
		return
	}
	u := fedUpdate{plain: f.update, full: full}
	if full { // for who begins with it
		u.size = appendFed(nil, f.size)
	}
	f.mu.Lock()
	fits := f.closed || f.bytes == 0 || f.bytes+len(f.update) <= f.most
	if fits && !f.closed {
		f.waiting = append(f.waiting, u)
		f.bytes += len(f.update)
		f.wake()
	}
	f.mu.Unlock()
	f.update = nil
	if !fits {
		f.to.Lost()
	}
}

// pack packs what waits, in its order.
func (f *Feed) pack(packer *zstd.Encoder) {
	defer func() { _ = packer.Close() }()
	for range f.news {
		for {
			f.mu.Lock()
			if f.closed {
				f.mu.Unlock()
				return
			}
			if len(f.waiting) == 0 {
				f.mu.Unlock()
				break
			}
			u := f.waiting[0]
			f.waiting = f.waiting[1:]
			f.mu.Unlock()
			f.to.Pictures(packer.EncodeAll(slices.Concat(u.size, u.plain), nil), u.full)
			f.mu.Lock()
			f.bytes -= len(u.plain)
			f.mu.Unlock()
		}
	}
}

// Shared is a Recorder that gives the pictures to a feed too. to may be nil.
type Shared struct {
	to   Recorder
	feed *Feed
	// point is told where the owner's pointer is.
	point func(x, y int)
}

// Share makes a recorder of one that may be nil, and of guests.
func Share(to Recorder, feed *Feed, point func(x, y int)) *Shared { return &Shared{to, feed, point} }

// BeginUpdate implements Recorder.
func (s *Shared) BeginUpdate(size []byte) {
	if s.to != nil {
		s.to.BeginUpdate(size)
	}
	s.feed.BeginUpdate(size)
}

// Picture implements Recorder.
func (s *Shared) Picture(msg []byte) {
	if s.to != nil {
		s.to.Picture(msg)
	}
	s.feed.Picture(msg)
}

// EndUpdate implements Recorder.
func (s *Shared) EndUpdate(full bool) {
	if s.to != nil {
		s.to.EndUpdate(full)
	}
	s.feed.EndUpdate(full)
}

// WantsFull implements Recorder. For guests, AskFull does it.
func (s *Shared) WantsFull() bool { return s.to != nil && s.to.WantsFull() }

// Key implements Recorder.
func (s *Shared) Key(down bool, keysym, scancode uint32, text string) {
	if s.to != nil {
		s.to.Key(down, keysym, scancode, text)
	}
}

// Pointer implements Recorder.
func (s *Shared) Pointer(x, y, buttons int) {
	if s.to != nil {
		s.to.Pointer(x, y, buttons)
	}
	s.point(x, y)
}

// Paste implements Recorder.
func (s *Shared) Paste(text []byte) {
	if s.to != nil {
		s.to.Paste(text)
	}
}
