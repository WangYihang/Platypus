package desktoprec

import (
	"errors"
	"sync"
	"time"
)

// Recording is a desktop that is being recorded. It is a rfb.Recorder. What it
// cannot write is missing in it, but the desktop goes on.
type Recording struct {
	pictures *pictures
	input    *input
	begun    time.Time
	stop     chan struct{}
	tended   sync.WaitGroup
}

// Stats is what a recording became.
type Stats struct {
	Bytes  int64 // of both files
	Ms     int64
	Blocks int64
	// Missed is how many ms of the pictures could not be written.
	Missed int64
	// InputLost: some of the input could not be written.
	InputLost bool
}

// Create begins a recording in the empty directory dir. done takes each part when
// it is complete, one at a time for each of the two files.
func Create(dir string, h Header, done func(path string)) (*Recording, error) {
	h.Version, h.Protocol = 1, "rfb"
	p, err := createPictures(dir, h, done)
	if err != nil {
		return nil, err
	}
	i, err := createInput(dir, done)
	if err != nil {
		return nil, errors.Join(err, p.index.Close(), p.parts.f.Close())
	}
	r := &Recording{pictures: p, input: i, begun: time.Now(), stop: make(chan struct{})}
	r.tended.Go(r.tend)
	return r, nil
}

func (r *Recording) ms() int64 { return time.Since(r.begun).Milliseconds() }

// tend writes what waits in memory, also while nothing happens.
func (r *Recording) tend() {
	tick := time.NewTicker(blockAge * time.Millisecond / 4)
	defer tick.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-tick.C:
			r.pictures.age(r.ms())
			r.input.flush()
		}
	}
}

// BeginUpdate implements rfb.Recorder.
func (r *Recording) BeginUpdate(size []byte) { r.pictures.beginUpdate(r.ms(), size) }

// Picture implements rfb.Recorder.
func (r *Recording) Picture(msg []byte) { r.pictures.add(msg) }

// EndUpdate implements rfb.Recorder.
func (r *Recording) EndUpdate(full bool) { r.pictures.endUpdate(full) }

// WantsFull implements rfb.Recorder.
func (r *Recording) WantsFull() bool { return r.pictures.wantsFull(r.ms()) }

// Key implements rfb.Recorder.
func (r *Recording) Key(down bool, keysym, scancode uint32, text string) {
	r.input.key(r.ms(), down, keysym, scancode, text)
}

// Pointer implements rfb.Recorder.
func (r *Recording) Pointer(x, y, buttons int) { r.input.pointer(r.ms(), x, y, buttons) }

// Paste implements rfb.Recorder.
func (r *Recording) Paste(text []byte) { r.input.paste(r.ms(), text) }

// Close ends the files. The recording takes nothing afterwards.
func (r *Recording) Close() (Stats, error) {
	ms := r.ms()
	close(r.stop)
	r.tended.Wait()
	r.input.close()
	err := r.pictures.close(ms)
	return Stats{
		Bytes: r.pictures.parts.size() + r.input.parts.size(), Ms: ms, Blocks: r.pictures.count,
		Missed: r.pictures.missed, InputLost: r.input.lost,
	}, err
}
