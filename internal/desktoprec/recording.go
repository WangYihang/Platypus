package desktoprec

import (
	"errors"
	"os"
	"sync"
	"time"
)

// Recording is a desktop that is being recorded. It is a rfb.Recorder.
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
}

// Create begins a recording in two new files.
func Create(picturesPath, inputPath string, h Header) (*Recording, error) {
	h.Version, h.Protocol = 1, "rfb"
	p, err := createPictures(picturesPath, h)
	if err != nil {
		return nil, err
	}
	i, err := createInput(inputPath)
	if err != nil {
		return nil, errors.Join(err, p.close(), os.Remove(picturesPath))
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
			_ = r.input.flush() // the next event fails as well
		}
	}
}

// Picture implements rfb.Recorder.
func (r *Recording) Picture(full bool, parts ...[]byte) error {
	return wrap(r.pictures.add(r.ms(), full, parts))
}

// WantsFull implements rfb.Recorder.
func (r *Recording) WantsFull() bool { return r.pictures.wantsFull(r.ms()) }

// Key implements rfb.Recorder.
func (r *Recording) Key(down bool, keysym uint32, text string) error {
	return wrap(r.input.key(r.ms(), down, keysym, text))
}

// Pointer implements rfb.Recorder.
func (r *Recording) Pointer(x, y, buttons int) error {
	return wrap(r.input.pointer(r.ms(), x, y, buttons))
}

// Paste implements rfb.Recorder.
func (r *Recording) Paste(text []byte) error { return wrap(r.input.paste(r.ms(), text)) }

// Close ends the files. The recording takes nothing afterwards.
func (r *Recording) Close() (Stats, error) {
	ms := r.ms()
	close(r.stop)
	r.tended.Wait()
	err := errors.Join(r.pictures.close(), r.input.close())
	r.input.mu.Lock()
	defer r.input.mu.Unlock()
	return Stats{
		Bytes: r.pictures.size.Load() + r.input.size, Ms: ms,
		Blocks: int64(len(r.pictures.index) / headSize),
	}, err
}

// Error is a recording that cannot go on.
type Error struct{ Err error }

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

func wrap(err error) error {
	if err == nil {
		return nil
	}
	return &Error{err}
}
