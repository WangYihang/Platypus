package drain

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestShutdownLetsInFlightRequestsFinish(t *testing.T) {
	s := New()
	if err := s.Check().Fn(t.Context()); err != nil {
		t.Fatalf("ready before the drain: %v", err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		if FromContext(r.Context()) != s {
			t.Error("request context lacks the drain state")
		}
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	})
	srv := &http.Server{Handler: s.Handler(mux), ReadHeaderTimeout: time.Second}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()

	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
		if err != nil {
			body <- "error: " + err.Error()
			return
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		body <- string(b)
	}()
	<-started

	var handedOver atomic.Bool
	var idleBy time.Time
	done := make(chan struct{})
	go func() {
		s.Shutdown(t.Context(), Plan{Grace: 5 * time.Second, HTTP: srv,
			Handover: func(_ context.Context, by time.Time) { idleBy = by; handedOver.Store(true) }})
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	if err := s.Check().Fn(t.Context()); err == nil {
		t.Fatal("/readyz check passes while draining")
	}
	if _, err := net.DialTimeout("tcp", ln.Addr().String(), 200*time.Millisecond); err == nil {
		t.Error("a draining server still accepts connections")
	}
	close(release)
	if got := <-body; got != "done" {
		t.Fatalf("in-flight request: %q", got)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Shutdown did not return once the request finished")
	}
	if !handedOver.Load() || idleBy.IsZero() {
		t.Fatal("the agent hand-over did not run")
	}
	if !s.IsExpired() {
		t.Fatal("grace not marked over")
	}
}

func TestShutdownCutsLongStreamsAtTheGrace(t *testing.T) {
	s := New()
	end := s.Track()
	cut := make(chan time.Duration, 1)
	start := time.Now()
	go func() {
		<-s.Expired()
		cut <- time.Since(start)
		end()
	}()
	s.Shutdown(t.Context(), Plan{Grace: 300 * time.Millisecond})
	if d := <-cut; d < 300*time.Millisecond || d > 2*time.Second {
		t.Fatalf("long stream cut after %s; want at the grace", d)
	}
}

// A terminal does not end by itself, so nobody waits the grace for it.
func TestShutdownEndsWhatNeverEndsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, start := New(), time.Now()
		end := s.Track()
		go func() {
			<-s.Begun()
			time.Sleep(time.Second) // its recording is closed
			end()
		}()
		s.Shutdown(t.Context(), Plan{Grace: time.Hour})
		if took := time.Since(start); took < time.Second || took > 2*time.Second {
			t.Errorf("Shutdown took %s", took)
		}
	})
}

// After a restore the database is closed once Shutdown returns.
func TestShutdownWaitsForTheWorkOfTheLinks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, start := New(), time.Now()
		end := s.TrackLink()
		s.Shutdown(t.Context(), Plan{Handover: func(context.Context, time.Time) {
			time.AfterFunc(time.Second, end)
		}})
		if d := time.Since(start); d < time.Second || d >= linkWait {
			t.Errorf("Shutdown took %s; the work of a link took 1s", d)
		}
		s, start = New(), time.Now()
		s.TrackLink()
		if s.Shutdown(t.Context(), Plan{}); time.Since(start) != linkWait {
			t.Errorf("Shutdown took %s for work that does not end", time.Since(start))
		}
	})
}

// Links that do not end leave the time to close the rows of all others.
func TestEndedHasTimeLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, start := New(), time.Now()
		work, end := s.UntilBegin(t.Context())
		defer end()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		s.TrackLink()
		ended := false
		s.Shutdown(ctx, Plan{
			Handover: func(ctx context.Context, _ time.Time) {
				synctest.Wait()
				if work.Err() == nil {
					t.Error("work that a stopping server need not do goes on")
				}
				<-ctx.Done()
			},
			Ended: func(ctx context.Context) { ended = ctx.Err() == nil },
		})
		if took := time.Since(start); !ended || took != 30*time.Second-endWait {
			t.Errorf("ended %v after %s", ended, took)
		}
	})
}

// slowToClose is a listener whose connections close when free does, as those of
// a server without processor time do so late.
type slowToClose struct {
	net.Listener
	free chan struct{}
}

func (l slowToClose) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	return slowConn{c, l.free}, err
}

type slowConn struct {
	net.Conn
	free chan struct{}
}

func (c slowConn) Close() error {
	<-c.free
	return c.Conn.Close()
}

// http.Server closes its idle connections one after the other, and does not look
// at the context between them. No fake clock: they wait for its mutex.
func TestConnectionsThatAreSlowToClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := slowToClose{ln, make(chan struct{})}
	defer close(l.free)
	srv := &http.Server{Handler: http.NotFoundHandler(), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(l) }()
	res, err := http.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close() // the connection stays, idle

	const grace = 200 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	start, ended := time.Now(), make(chan time.Duration, 1)
	go New().Shutdown(ctx, Plan{Grace: grace, HTTP: srv, Ended: func(context.Context) { ended <- time.Since(start) }})
	select {
	case took := <-ended:
		if took < grace+closeWait {
			t.Errorf("the connection closed after %s", took)
		}
	case <-time.After(10 * time.Second):
		t.Error("the drain waits for a connection to close")
	}
}

func TestNilStateNeverDrains(t *testing.T) {
	var s *State
	s.Begin()
	s.Expire()
	select {
	case <-s.Begun():
		t.Error("a nil State begins to drain")
	default:
	}
	s.Track()()
	s.TrackLink()()
	if s.Draining() || s.IsExpired() || FromContext(context.Background()) != nil {
		t.Fatal("a nil State drains")
	}
}
