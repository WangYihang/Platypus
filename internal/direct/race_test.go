package direct_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/direct"
)

const unit, mib = 256, 1 << 20

// file is one whose every byte tells where it belongs, more or less.
var file = func() []byte {
	b := make([]byte, 10*mib)
	for i := range b {
		b[i] = byte(i ^ i>>8 ^ i>>16)
	}
	return b
}()

// line brings the file at a speed that depends on how long it has been open.
type line struct {
	at    int
	begin time.Time
	speed func(age time.Duration) int // units in 10 ms; below 0: broken
	ctx   context.Context
	stop  context.CancelFunc
}

func open(at int, speed func(time.Duration) int) *line {
	ctx, stop := context.WithCancel(context.Background())
	return &line{at: at, begin: time.Now(), speed: speed, ctx: ctx, stop: stop}
}

func (l *line) Close() error { l.stop(); return nil }

func (l *line) Read(p []byte) (int, error) {
	for {
		if l.at == len(file) {
			return 0, io.EOF
		}
		select {
		case <-l.ctx.Done():
			return 0, l.ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
		switch n := l.speed(time.Since(l.begin)); {
		case n < 0:
			return 0, errors.New("broken")
		case n > 0:
			n = copy(p[:min(len(p), n*unit)], file[l.at:])
			l.at += n
			return n, nil
		}
	}
}

type way struct {
	speed func(time.Duration) int
	ended *[]bool
}

func (w way) Open(_ context.Context, at int64) (io.ReadCloser, error) {
	return open(int(at), w.speed), nil
}
func (w way) Close(done bool) { *w.ended = append(*w.ended, done) }

func always(n int) func(time.Duration) int { return func(time.Duration) int { return n } }

// The server's way takes 41 s for the file.
func TestRace(t *testing.T) {
	const server = 10 // units in 10 ms
	for _, tc := range []struct {
		name    string
		direct  func(time.Duration) int // nil: no way
		most    time.Duration           // that the copy takes
		byways  bool                    // most of it came directly
		ended   []bool
		renewed int // times that the server was asked again
	}{
		{name: "no way", most: 41 * time.Second},
		{name: "ten times as fast", direct: always(100), most: 7 * time.Second, byways: true, ended: []bool{true}},
		{name: "a little faster is not worth it", direct: always(11), most: 41 * time.Second, ended: []bool{false, false}},
		{name: "fast only at first", most: 41 * time.Second, ended: []bool{false, false},
			direct: func(age time.Duration) int {
				if age < time.Second {
					return 40
				}
				return 5
			}},
		{name: "silent in the middle", most: 40 * time.Second, renewed: 1, ended: []bool{false, false},
			direct: func(age time.Duration) int {
				if age < 4*time.Second {
					return 30
				}
				return 0
			}},
		{name: "breaks in the middle", most: 40 * time.Second, renewed: 1, ended: []bool{false, false},
			direct: func(age time.Duration) int {
				if age < 4*time.Second {
					return 30
				}
				return -1
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var ended []bool
				renewed := 0
				r := &direct.Race{
					Server: open(0, always(server)), Size: int64(len(file)),
					Again: func(_ context.Context, at int64) (io.ReadCloser, error) {
						renewed++
						return open(int(at), always(server)), nil
					},
					Connect: func(context.Context) (direct.Way, error) {
						if tc.direct == nil {
							return nil, direct.ErrNoWay
						}
						return way{tc.direct, &ended}, nil
					},
				}
				begin := time.Now()
				got, err := io.ReadAll(r)
				took := time.Since(begin)
				_ = r.Close()
				synctest.Wait()
				if err != nil || !bytes.Equal(got, file) {
					t.Fatalf("%d bytes, %v; they are the file: %v", len(got), err, bytes.Equal(got, file))
				}
				if took > tc.most {
					t.Errorf("took %s, more than %s", took, tc.most)
				}
				if by := r.Direct() > int64(len(file)/2); by != tc.byways {
					t.Errorf("%d of %d bytes came directly", r.Direct(), len(file))
				}
				if len(ended) == 0 != (len(tc.ended) == 0) || len(ended) > 0 && ended[0] != tc.ended[0] || renewed < tc.renewed {
					t.Errorf("the ways ended %v, want %v; asked the server again %d times", ended, tc.ended, renewed)
				}
			})
		})
	}
}

// pausing reads like a disk that stalls after so many bytes, once or each time.
type pausing struct {
	io.Reader
	after, every int
	times        int // at most; 0: no limit
	pause, slept time.Duration
}

func (p *pausing) Read(b []byte) (int, error) {
	n, err := p.Reader.Read(b)
	if had := p.after; had > 0 {
		if p.after -= n; p.after <= 0 {
			time.Sleep(p.pause)
			p.slept += p.pause
			if p.after = p.every; p.times == 1 {
				p.after = 0
			}
			p.times--
		}
	}
	return n, err
}

// Whoever reads the copy may pause. That says nothing about the ways.
func TestRaceReaderPauses(t *testing.T) {
	const server = 10
	dies := func(at time.Duration) func(time.Duration) int { // is silent from then on
		return func(age time.Duration) int {
			if age < at {
				return 60
			}
			return 0
		}
	}
	for _, tc := range []struct {
		name    string
		direct  func(time.Duration) int
		after   int
		every   int
		pause   time.Duration
		most    time.Duration // besides the pause
		dropped bool
	}{
		{"1.1 s", always(60), 5 * mib, 0, 1100 * time.Millisecond, 11 * time.Second, false},
		{"3 s", always(60), 5 * mib, 0, 3 * time.Second, 11 * time.Second, false},
		{"a minute", always(60), 5 * mib, 0, time.Minute, 11 * time.Second, false},
		{"again and again", always(60), 5 * mib, 512 << 10, 1100 * time.Millisecond, 11 * time.Second, false},
		{"while they race", always(60), mib, 0, 3 * time.Second, 11 * time.Second, false},
		{"while the server is measured", always(60), 100 << 10, 0, 3 * time.Second, 13 * time.Second, false},
		{"the direct way dies meanwhile", dies(5 * time.Second), 5 * mib, 0, 10 * time.Second, 41 * time.Second, true},
		{"a slow way, while they race", always(5), 300 << 10, 0, 3 * time.Second, 43 * time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Which of two things that are ready comes first is chance.
			for range 5 {
				synctest.Test(t, func(t *testing.T) {
					var ended []bool
					r := &direct.Race{
						Server: open(0, always(server)), Size: int64(len(file)),
						Again:   func(_ context.Context, at int64) (io.ReadCloser, error) { return open(int(at), always(server)), nil },
						Connect: func(context.Context) (direct.Way, error) { return way{tc.direct, &ended}, nil },
					}
					begin := time.Now()
					p := &pausing{Reader: r, after: tc.after, every: tc.every, pause: tc.pause}
					got, err := io.ReadAll(p)
					took := time.Since(begin) - p.slept
					_ = r.Close()
					synctest.Wait()
					if err != nil || !bytes.Equal(got, file) {
						t.Fatalf("%d bytes, %v; they are the file: %v", len(got), err, bytes.Equal(got, file))
					}
					if took > tc.most {
						t.Errorf("took %s besides the pause, more than %s", took, tc.most)
					}
					if dropped := slices.Contains(ended, false); dropped != tc.dropped {
						t.Errorf("the ways ended %v", ended)
					}
				})
				if t.Failed() {
					return
				}
			}
		})
	}
}

// kernel holds what a line brought and nobody read yet, up to size bytes.
type kernel struct {
	*line
	size int
	had  time.Time // the line brought all until then
}

func buffered(at, speed, size int) *kernel {
	return &kernel{open(at, always(speed)), size, time.Now()}
}

func (k *kernel) Read(p []byte) (int, error) {
	if k.at == len(file) {
		return 0, io.EOF
	}
	perByte := 10 * time.Millisecond / time.Duration(k.speed(0)*unit)
	if full := time.Now().Add(-time.Duration(max(k.size, 1)) * perByte); k.had.Before(full) {
		k.had = full
	}
	if time.Since(k.had) < 10*time.Millisecond {
		select {
		case <-k.ctx.Done():
			return 0, k.ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	n := copy(p[:min(len(p), int(time.Since(k.had)/perByte))], file[k.at:])
	k.at += n
	k.had = k.had.Add(time.Duration(n) * perByte)
	return n, nil
}

type bufferedWay struct {
	way
	units, size int
}

func (w bufferedWay) Open(_ context.Context, at int64) (io.ReadCloser, error) {
	return buffered(int(at), w.units, w.size), nil
}

// A slow disk, or a pipe into a slow program, stalls often and from the start.
// The faster way is found all the same.
func TestRaceReaderStallsOften(t *testing.T) {
	for _, tc := range []struct {
		name         string
		kernel       int
		direct       int
		every, times int
		pause        time.Duration
		most         time.Duration // with the pauses
	}{
		{"300 ms, always", 0, 60, 128 << 10, 0, 300 * time.Millisecond, 32 * time.Second},
		{"200 ms, for the first 2 MiB", 0, 20, 32 << 10, 64, 200 * time.Millisecond, 35 * time.Second},
		{"50 ms, always", 0, 20, 16 << 10, 0, 50 * time.Millisecond, 32 * time.Second},
		{"100 ms, before it ever has to wait", 256 << 10, 60, 16 << 10, 0, 100 * time.Millisecond, 20 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 {
				synctest.Test(t, func(t *testing.T) {
					var ended []bool
					r := &direct.Race{
						Server: buffered(0, 10, tc.kernel), Size: int64(len(file)),
						Again: func(_ context.Context, at int64) (io.ReadCloser, error) { return buffered(int(at), 10, tc.kernel), nil },
						Connect: func(context.Context) (direct.Way, error) {
							return bufferedWay{way{nil, &ended}, tc.direct, tc.kernel}, nil
						},
					}
					begin := time.Now()
					got, err := io.ReadAll(&pausing{Reader: r, after: tc.every, every: tc.every, times: tc.times, pause: tc.pause})
					took := time.Since(begin)
					_ = r.Close()
					synctest.Wait()
					if err != nil || !bytes.Equal(got, file) {
						t.Fatalf("%d bytes, %v", len(got), err)
					}
					if took > tc.most {
						t.Errorf("took %s, more than %s; the ways ended %v", took, tc.most, ended)
					}
				})
			}
		})
	}
}

// What the server's way says when it breaks is for the caller, who goes on.
func TestRaceServerBreaks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &direct.Race{Server: open(0, func(age time.Duration) int {
			if age > time.Second {
				return -1
			}
			return 10
		}), Size: int64(len(file)), Connect: func(context.Context) (direct.Way, error) { return nil, direct.ErrNoWay }}
		got, err := io.ReadAll(r)
		if err == nil || err.Error() != "broken" || !bytes.Equal(got, file[:len(got)]) {
			t.Fatalf("%d bytes, %v", len(got), err)
		}
		_ = r.Close()
	})
}
