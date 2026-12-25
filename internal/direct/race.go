package direct

import (
	"context"
	"io"
	"sync"
	"time"
)

// When to try the direct way, and when to believe in it. A copy must never take
// longer because of the try (the numbers are from trial, see the design).
const (
	// Enough is how long the server's way runs alone, to know its speed.
	Enough = time.Second
	// Worth is the least that a copy still takes by the server's way for a try.
	Worth = 15 * time.Second
	// Faster is how much faster than the server's way it has to be.
	Faster = 1.25
	// Quiet is how long it may bring nothing.
	Quiet = time.Second
	// Window is the time over which its speed counts later.
	Window = 2 * time.Second

	judge     = 1500 * time.Millisecond // then it has to be faster, over a second
	sure      = 3 * time.Second         // and then ahead: the first bytes are fast on a bad line too
	raceLimit = 5 * time.Second
	pause     = 15 * time.Second
	stall     = 10 * time.Millisecond // of the reader: something may have piled up since
	waited    = time.Millisecond      // for data: nothing is piled up any more
	tick      = 100 * time.Millisecond
	chunk     = 128 << 10
)

// Pause is how long to wait after the failed try n, from 0.
func Pause(n int) time.Duration { return pause << min(n, 6) }

// Way is a direct connection that brings a file from an offset on.
type Way interface {
	Open(ctx context.Context, at int64) (io.ReadCloser, error)
	// Close ends it; done says that all of the file has arrived.
	Close(done bool)
}

// Race reads a file that comes by way of the server. If that takes long, it
// connects directly and reads both ways from the same byte on. The direct way
// takes over once it is ahead; a doubt later brings the server's back.
type Race struct {
	// Server is the server's way, which is at the byte At of Size.
	Server   io.ReadCloser
	At, Size int64
	// Again asks the server for the rest once more.
	Again func(ctx context.Context, at int64) (io.ReadCloser, error)
	// Connect makes a direct connection.
	Connect func(ctx context.Context) (Way, error)

	ctx       context.Context
	stop      context.CancelFunc
	clock     Clock // stands still while nobody reads
	fresh     Clock // and until what piled up meanwhile is read: for the server's speed
	piled     bool  // fresh stands still for that
	tick      *time.Ticker
	rest      []byte // read, but not given yet
	server    *lane  // nil once the direct way took over
	direct    *lane
	way       Way
	connected chan Way // nil: nothing is tried now
	rate      float64  // of the server's way, bytes a second
	tries     int
	next      time.Time
	byDirect  int64
}

// lane is one way that brings bytes.
type lane struct {
	at      int64
	clock   *Clock
	counted int64 // bytes that came while clock ran
	opened  point // by the clock on the wall
	began   time.Time
	last    time.Time   // it brought something
	points  []point     // ten a second
	chunks  chan []byte // closed at the end
	err     error       // then
	stop    func()
}

type point struct {
	t  time.Time
	at int64
}

// speed over the last d, 0 if the lane is younger.
func (l *lane) speed(d time.Duration) float64 {
	now := l.clock.Now()
	for len(l.points) > 1 && now.Sub(l.points[1].t) >= d {
		l.points = l.points[1:]
	}
	if len(l.points) == 0 || now.Sub(l.points[0].t) < d {
		return 0
	}
	return float64(l.counted-l.points[0].at) / now.Sub(l.points[0].t).Seconds()
}

func (r *Race) lane(clock *Clock, open func(ctx context.Context) (io.ReadCloser, error)) *lane {
	ctx, cancel := context.WithCancel(r.ctx)
	now := r.clock.Now()
	l := &lane{at: r.At, began: now, last: now, clock: clock, chunks: make(chan []byte, 4)}
	l.opened, l.points = point{time.Now(), l.at}, []point{{clock.Now(), 0}}
	l.stop = sync.OnceFunc(cancel)
	go func() {
		defer close(l.chunks)
		body, err := open(ctx)
		if err != nil {
			l.err = err
			return
		}
		defer func() { _ = body.Close() }()
		defer context.AfterFunc(ctx, func() { _ = body.Close() })() // ends a Read
		for {
			b := make([]byte, chunk)
			n, err := body.Read(b)
			if n > 0 {
				select {
				case l.chunks <- b[:n]:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				l.err = err
				return
			}
		}
	}()
	return l
}

func (r *Race) begin() {
	r.ctx, r.stop = context.WithCancel(context.Background())
	r.tick = time.NewTicker(tick)
	r.server = r.lane(&r.fresh, func(context.Context) (io.ReadCloser, error) { return r.Server, nil })
}

// Read implements io.Reader.
func (r *Race) Read(p []byte) (int, error) {
	if r.ctx == nil {
		r.begin()
	} else if d := r.clock.Go(); d > stall && !r.piled {
		r.piled = true
		r.fresh.skip(d)
		r.fresh.Stop()
	}
	defer r.clock.Stop()
	for len(r.rest) == 0 {
		if r.At >= r.Size {
			return 0, io.EOF
		}
		if err := r.step(); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

// step waits for something to happen.
func (r *Race) step() error {
	var server, direct chan []byte
	if r.server != nil {
		server = r.server.chunks
	}
	if r.direct != nil {
		direct = r.direct.chunks
	}
	defer r.unpile(time.Now())
	select {
	case b, ok := <-server:
		if ok {
			r.take(r.server, b)
			return nil
		}
		if r.direct != nil && r.direct.at >= r.At { // it broke; the other way goes on
			r.server = nil
			return nil
		}
		if r.server.err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		return r.server.err
	case b, ok := <-direct:
		if !ok {
			return r.leave()
		}
		r.take(r.direct, b)
	case w := <-r.connected:
		r.connected = nil
		if w == nil {
			r.later()
			return nil
		}
		r.way = w
		at := r.At
		r.direct = r.lane(&r.clock, func(ctx context.Context) (io.ReadCloser, error) { return w.Open(ctx, at) })
	case <-r.tick.C:
		return r.consider()
	}
	return nil
}

// unpile notes that nothing is piled up any more, if a step since began had to
// wait for data.
func (r *Race) unpile(began time.Time) {
	if r.piled && time.Since(began) >= waited {
		r.piled = false
		r.fresh.Go()
	}
}

// take gives what is new in b. The server's way counts no less for what the
// other brought first.
func (r *Race) take(l *lane, b []byte) {
	l.at, l.last = l.at+int64(len(b)), r.clock.Now()
	if l == r.direct || !r.piled {
		l.counted += int64(len(b))
	}
	if fresh := l.at - r.At; fresh > 0 {
		b = b[max(0, int64(len(b))-fresh):]
		if len(r.rest) == 0 {
			r.rest = b
		} else {
			r.rest = append(r.rest, b...)
		}
		r.At = l.at
		if l == r.direct {
			r.byDirect += fresh
		}
	}
}

// drain takes what has arrived, before anybody judges the lane.
func (r *Race) drain(l *lane) {
	for range len(l.chunks) {
		if b, ok := <-l.chunks; ok {
			r.take(l, b)
		}
	}
}

// consider begins and ends races.
func (r *Race) consider() error {
	now := r.clock.Now()
	for _, l := range []*lane{r.server, r.direct} {
		if l != nil {
			r.drain(l)
			l.points = append(l.points, point{l.clock.Now(), l.counted})
		}
	}
	switch {
	case r.direct == nil:
		r.mayTry(now)
	case r.server != nil:
		age, fast := now.Sub(r.direct.began), r.direct.speed(time.Second) >= Faster*r.rate
		if age >= judge && !fast || age >= raceLimit {
			return r.leave()
		}
		if age >= sure && r.direct.at >= r.server.at {
			r.server.stop()
			r.server = nil
		}
	default:
		if s := r.direct.speed(Window); now.Sub(r.direct.last) > Quiet || s > 0 && s < r.rate {
			return r.leave()
		}
	}
	return nil
}

// mayTry looks for a direct way if the rest takes long enough.
func (r *Race) mayTry(now time.Time) {
	if s := r.server.speed(Enough); s > 0 {
		r.rate = s
	} else if d := time.Since(r.server.opened.t); d >= Window && r.rate == 0 { // the reader always pauses again before it has to wait
		r.rate = float64(r.server.at-r.server.opened.at) / d.Seconds()
	}
	if r.connected == nil && r.rate > 0 && now.After(r.next) && float64(r.Size-r.At)/r.rate >= Worth.Seconds() {
		r.try()
	}
}

func (r *Race) try() {
	c, ctx := make(chan Way, 1), r.ctx
	r.connected = c
	go func() {
		w, err := r.Connect(ctx)
		if err != nil {
			w = nil
		}
		c <- w
		if w != nil && ctx.Err() != nil {
			w.Close(false)
		}
	}()
}

// leave gives the direct way up, and goes on with the server's.
func (r *Race) leave() error {
	r.direct.stop()
	r.way.Close(false)
	r.direct, r.way = nil, nil
	r.tries++ // a race costs more than a try that finds no way
	r.later()
	if r.server == nil {
		at := r.At
		r.server = r.lane(&r.fresh, func(ctx context.Context) (io.ReadCloser, error) { return r.Again(ctx, at) })
	}
	return nil
}

func (r *Race) later() {
	r.next = r.clock.Now().Add(Pause(r.tries))
	r.tries++
}

// Direct is how many bytes came first by the direct way.
func (r *Race) Direct() int64 { return r.byDirect }

// Close implements io.Closer.
func (r *Race) Close() error {
	if r.ctx == nil {
		return r.Server.Close()
	}
	r.stop() // the lanes close what they read
	r.tick.Stop()
	select {
	case r.way = <-r.connected: // nobody asked for it yet
	default:
	}
	if r.way != nil {
		r.way.Close(r.direct != nil && r.At >= r.Size && (r.server == nil || r.server.at < r.Size))
	}
	return nil
}
