package direct_test

import (
	"bytes"
	"context"
	"errors"
	"io"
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
