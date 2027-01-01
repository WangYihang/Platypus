package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// receiver stands for the Worker.
type receiver struct {
	t       *testing.T
	mu      sync.Mutex
	status  int
	weeks   []string // in which a message came
	at      []time.Time
	headers []http.Header
	now     func() time.Time
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, _ := io.ReadAll(req.Body)
	if err := Check(raw); err != nil || req.Method != http.MethodPost || req.RequestURI != "/" {
		r.t.Errorf("%s %s %s: %v", req.Method, req.RequestURI, raw, err)
	}
	r.headers = append(r.headers, req.Header)
	r.at = append(r.at, r.now())
	r.weeks = append(r.weeks, weekOf(r.now()))
	w.Header().Set("Location", "/elsewhere")
	w.WriteHeader(r.status)
}

// world is a server with a receiver and a clock that the test moves.
type world struct {
	*Service
	t    *testing.T
	r    *receiver
	time time.Time
	log  *bytes.Buffer
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, log: &bytes.Buffer{}, time: time.Now().UTC()}
	now := func() time.Time { return w.time }
	w.r = &receiver{t: t, status: http.StatusNoContent, now: now}
	srv := httptest.NewServer(w.r)
	t.Cleanup(srv.Close)
	w.Service = New(Options{DB: storagetest.OpenDB(t), Address: srv.URL, Log: slog.New(slog.NewTextHandler(w.log, nil))})
	w.now = now
	return w
}

// pass lets time pass; the server looks every hour.
func (w *world) pass(d time.Duration) {
	w.t.Helper()
	for end := w.time.Add(d); w.time.Before(end); {
		w.time = w.time.Add(time.Hour)
		if err := w.sendIfDue(context.Background()); err != nil {
			w.t.Error(err)
		}
	}
}

func (w *world) share(yes bool) *Statistics {
	w.t.Helper()
	if _, err := w.Share(context.Background(), yes); err != nil {
		w.t.Fatal(err)
	}
	return w.state()
}

func (w *world) state() *Statistics {
	w.t.Helper()
	st, err := w.Statistics(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return st
}

func (w *world) sent(want int) {
	w.t.Helper()
	if got := len(w.r.weeks); got != want {
		w.t.Fatalf("%d messages, want %d", got, want)
	}
}

const day = 24 * time.Hour

// Without a yes nothing is sent: not by a new server, nor by one that has
// been running for long, nor after a no, nor if the configuration says so.
func TestNothingIsSentWithoutAYes(t *testing.T) {
	for name, prepare := range map[string]func(*world){
		"a new server": func(*world) {},
		"a server with hosts, as after an upgrade":  func(w *world) { storagetest.SeedFleet(w.t, w.DB, 1, 3) },
		"after a no, as when the page is closed":    func(w *world) { w.share(false) },
		"after a yes and a no within the first day": func(w *world) { w.share(true); w.share(false) },
		"after a yes, switched off in the configuration": func(w *world) {
			w.share(true)
			w.OffBy = OffByDoNotTrack
		},
		"after a yes, in a build without an address": func(w *world) {
			w.share(true)
			w.Address = ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.t = t
			prepare(w)
			w.pass(15 * day)
			w.sent(0)
		})
	}
}

// Run, which the leader starts, ends at once if there is nothing it could do.
func TestRunEndsWhereItMayNotSend(t *testing.T) {
	w := newWorld(t)
	w.OffBy = OffByOption
	w.Run(context.Background())
	w.OffBy, w.Address = "", ""
	w.Run(context.Background())
}

func TestAsksUntilSomebodyAnswers(t *testing.T) {
	w := newWorld(t)
	if st := w.state(); !st.Ask || st.Sharing || st.Next != nil || st.Last != nil || st.Message == nil || len(st.Fields) != len(Fields) {
		t.Fatalf("a new server: %+v", st)
	}
	w.OffBy = OffByOption
	if st := w.state(); st.Ask || st.OffBy != OffByOption || !st.Available {
		t.Errorf("switched off in the configuration: %+v", st)
	}
	if _, err := w.Share(context.Background(), true); err == nil {
		t.Error("switched on against the configuration")
	}
	w.OffBy = ""
	if st := w.share(false); st.Ask || st.Sharing {
		t.Errorf("after a no: %+v", st)
	}
	if st := w.share(true); st.Ask || !st.Sharing || !st.Next.Equal(w.time.Add(day)) {
		t.Errorf("after a yes: %+v", st)
	}
	// An own build, or that of a fork: nothing is asked, shown or switched on.
	w.Address = ""
	if st := w.state(); st.Available || st.Ask || st.Sharing || st.Message != nil || st.Fields != nil || st.Receiver != "" {
		t.Errorf("without an address: %+v", st)
	}
	if _, err := w.Share(context.Background(), true); err == nil {
		t.Error("switched on without an address")
	}
}

// Official builds alone have an address, so this one has none.
func TestTheSourceHasNoAddress(t *testing.T) {
	if Address != "" {
		t.Errorf("Address is %q", Address)
	}
}

func TestSharePassesOnWhatChanged(t *testing.T) {
	w := newWorld(t)
	for i, c := range []struct{ share, changed bool }{{false, false}, {false, false}, {true, true}, {true, false}, {false, true}, {false, false}} {
		if changed, err := w.Share(context.Background(), c.share); err != nil || changed != c.changed {
			t.Errorf("%d: %v: changed %v, %v", i, c.share, changed, err)
		}
	}
}

func TestSendsOnceAWeek(t *testing.T) {
	w := newWorld(t)
	w.time = time.Date(2027, 1, 4, 1, 0, 0, 0, time.UTC) // a Monday
	w.share(true)
	w.pass(23 * time.Hour)
	w.sent(0)
	w.share(true) // changes nothing
	w.pass(time.Hour)
	w.sent(1)
	st := w.state()
	if st.Last == nil || !st.Last.Arrived || st.Last.Message == nil || weekOf(*st.Next) == weekOf(st.Last.At) {
		t.Errorf("%+v, last %+v", st, st.Last)
	}
	w.pass(34*day - 2*time.Hour) // to the end of the fifth week
	w.sent(5)
	for i, at := range w.r.at[1:] {
		if want := weekOf(w.r.at[i].Add(week)); w.r.weeks[i+1] != want {
			t.Errorf("message %d in the week of %s, want %s", i+1, w.r.weeks[i+1], want)
		}
		if i > 0 && at.Sub(w.r.at[i]) != week {
			t.Errorf("message %d after %s", i+1, at.Sub(w.r.at[i]))
		}
	}
	for _, h := range w.r.headers {
		if len(h) > 5 || h.Get("User-Agent") != "Platypus" {
			t.Errorf("the request says more than it has to: %v", h)
		}
	}
	// Switched off for a month and on again: nothing of the past.
	w.share(false)
	w.pass(30 * day)
	w.sent(5)
	w.share(true)
	w.pass(day)
	w.sent(6)
}

// Off and on again in a week that was sent: no second message in it.
func TestOnAgainInTheSameWeek(t *testing.T) {
	w := newWorld(t)
	w.time = time.Date(2027, 1, 4, 1, 0, 0, 0, time.UTC)
	w.share(true)
	w.pass(day)
	w.sent(1)
	w.share(false)
	w.share(true)
	w.time = w.time.Add(day)
	w.pass(4 * day)
	w.sent(1)
	w.pass(8 * day)
	w.sent(2)
}

// The random time of the week is in the week, whatever it is.
func TestTheTimeOfTheWeek(t *testing.T) {
	w := newWorld(t)
	seen := map[time.Duration]bool{}
	for range 20 {
		w.share(false)
		w.share(true)
		a, _, err := w.answer(context.Background())
		if err != nil || a.Offset < 0 || a.Offset >= week {
			t.Fatalf("%+v, %v", a, err)
		}
		seen[a.Offset] = true
	}
	if len(seen) < 15 {
		t.Errorf("only %d different times", len(seen))
	}
	if got := weekOf(time.Date(2027, 1, 3, 23, 59, 0, 0, time.UTC)); got != "2026-12-28" {
		t.Error(got)
	}
	if got := weekOf(time.Date(2027, 1, 4, 7, 0, 0, 0, time.FixedZone("", 8*3600))); got != "2026-12-28" {
		t.Error(got)
	}
}

// Two that both think they lead send one message together, each week.
func TestSeveralReplicasSendOnce(t *testing.T) {
	w := newWorld(t)
	w.share(true)
	others := make([]*Service, 6)
	for i := range others {
		others[i] = New(w.Options)
		others[i].now = w.now
	}
	for range 3 {
		w.time = w.time.Add(15 * day)
		var wg sync.WaitGroup
		for _, s := range others {
			wg.Go(func() {
				if err := s.sendIfDue(context.Background()); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	w.sent(3)
}

// Whatever the receiver does, the server tries once a week, goes on, and shows
// nothing that the receiver wrote.
func TestABadReceiver(t *testing.T) {
	const secret = "VISIT-EVIL"
	hijack := func(answer string) http.HandlerFunc {
		return func(rw http.ResponseWriter, _ *http.Request) {
			conn, _, err := http.NewResponseController(rw).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = conn.Write([]byte(answer))
			_ = conn.Close()
		}
	}
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed a redirect") }))
	defer elsewhere.Close()
	for name, handler := range map[string]http.HandlerFunc{
		"error": func(rw http.ResponseWriter, _ *http.Request) { http.Error(rw, secret, http.StatusInternalServerError) },
		"too many": func(rw http.ResponseWriter, _ *http.Request) {
			rw.Header().Set("Retry-After", "1")
			rw.WriteHeader(http.StatusTooManyRequests)
		},
		"another success": func(rw http.ResponseWriter, _ *http.Request) { _, _ = rw.Write([]byte(secret)) },
		"redirect": func(rw http.ResponseWriter, req *http.Request) {
			http.Redirect(rw, req, elsewhere.URL+"/"+secret, http.StatusTemporaryRedirect)
		},
		"a long status":  hijack("HTTP/1.1 " + strings.Repeat(secret, 1000) + "\r\n\r\n"),
		"a long header":  hijack("HTTP/1.1 204 No Content\r\nX: " + strings.Repeat(secret, 10000) + "\r\n\r\n"),
		"nothing at all": hijack(""),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			asked := 0
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				asked++
				handler(rw, req)
			}))
			defer srv.Close()
			w.Address = srv.URL
			w.time = time.Date(2027, 1, 4, 1, 0, 0, 0, time.UTC)
			w.share(true)
			w.pass(5 * day)
			if asked != 1 {
				t.Errorf("asked %d times in a week", asked)
			}
			st := w.state()
			raw, _ := json.Marshal(st)
			if st.Last == nil || st.Last.Arrived || !st.Sharing || strings.Contains(string(raw), secret) {
				t.Errorf("%s", raw)
			}
			if log := w.log.String(); strings.Count(log, "\n") != 1 || !strings.Contains(log, "level=INFO msg=usage_statistics.not_arrived") || strings.Contains(log, secret) {
				t.Errorf("log: %s", log)
			}
		})
	}
}

// A receiver that answers slowly or endlessly holds nothing up for long.
func TestASlowReceiver(t *testing.T) {
	was := client.Timeout
	client.Timeout = 100 * time.Millisecond
	defer func() { client.Timeout = was }()
	if was != 10*time.Second {
		t.Errorf("gives up after %s", was)
	}
	for name, before := range map[string]bool{"no answer": false, "an endless one": true} {
		w := newWorld(t)
		stop := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
			for i := 0; before && i < 100; i++ {
				_, _ = rw.Write(make([]byte, 1<<20))
			}
			<-stop
		}))
		w.Address = srv.URL
		w.share(true)
		start := time.Now()
		w.pass(day)
		if took := time.Since(start); took > 3*time.Second || w.state().Last.Arrived {
			t.Errorf("%s: %s, %+v", name, took, w.state().Last)
		}
		close(stop)
		srv.Close()
	}
}

// A certificate that the system does not trust gets no message.
func TestChecksTheCertificate(t *testing.T) {
	w := newWorld(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent to a server that is not trusted") }))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	srv.StartTLS()
	defer srv.Close()
	w.Address = srv.URL
	w.share(true)
	w.pass(day)
	if !strings.Contains(w.log.String(), "the certificate is not trusted") || w.state().Last.Arrived {
		t.Error(w.log)
	}
}

// A yes is for what was shown: after an update that sends something else,
// nothing goes out before a new one. A no stays a no.
func TestAsksAgainWhenTheMessageChanges(t *testing.T) {
	was := Format
	defer func() { Format = was; field("format").Value = was }()
	for _, yes := range []bool{true, false} {
		Format = was
		field("format").Value = was
		w := newWorld(t)
		w.share(true)
		w.pass(day)
		w.share(yes)
		Format++
		field("format").Value++
		w.pass(15 * day)
		w.sent(1)
		if st := w.state(); st.Ask != yes || st.Sharing || st.Next != nil {
			t.Errorf("yes %v: %+v", yes, st)
		}
		if changed, err := w.Share(context.Background(), true); err != nil || !changed {
			t.Errorf("yes %v, agreed again: %v, %v", yes, changed, err)
		}
		w.pass(day)
		w.sent(2)
	}
}

// Switched off while the message is made: it does not leave.
func TestANoMeanwhile(t *testing.T) {
	w := newWorld(t)
	w.share(true)
	w.time = w.time.Add(8 * day)
	calls := 0
	w.now = func() time.Time {
		if calls++; calls == 2 { // in message, after the answer was read
			if err := w.DB.SetState(context.Background(), keyAnswer, answer{Format: Format}); err != nil {
				t.Error(err)
			}
		}
		return w.time
	}
	if err := w.sendIfDue(context.Background()); err != nil || calls < 2 {
		t.Fatal(calls, err)
	}
	w.sent(0)
}

func TestRaiseState(t *testing.T) {
	db, ctx := storagetest.OpenDB(t), context.Background()
	for i, c := range []struct {
		value string
		want  bool
	}{{"2027-01-04", true}, {"2027-01-04", false}, {"2026-12-28", false}, {"2027-01-11", true}} {
		if got, err := db.RaiseState(ctx, keyWeek, c.value); err != nil || got != c.want {
			t.Errorf("%d: %v, %v", i, got, err)
		}
	}
	var got string
	if _, err := db.State(ctx, keyWeek, &got); err != nil || got != "2027-01-11" {
		t.Error(got, err)
	}
}
