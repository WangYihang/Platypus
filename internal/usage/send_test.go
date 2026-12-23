package usage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// receiver stands for the Worker of the website.
type receiver struct {
	t       *testing.T
	status  int
	docs    map[string][]*WeeklyDocument
	asked   int
	headers []http.Header
	during  func() // runs while a document is on its way
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.asked++
	r.headers = append(r.headers, req.Header)
	if r.status != http.StatusNoContent {
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(r.status)
		return
	}
	raw, _ := io.ReadAll(req.Body)
	switch {
	case req.Method == http.MethodDelete && req.RequestURI == path:
		var which struct{ ID string }
		_ = json.Unmarshal(raw, &which)
		delete(r.docs, which.ID)
	case req.Method == http.MethodPost && req.RequestURI == path:
		if err := Check(raw); err != nil {
			r.t.Error(err)
		}
		var d WeeklyDocument
		_ = json.Unmarshal(raw, &d)
		r.docs[d.ID] = append(r.docs[d.ID], &d)
		if r.during != nil {
			r.during()
		}
	default:
		r.t.Errorf("%s %s", req.Method, req.URL.Path)
	}
	w.WriteHeader(http.StatusNoContent)
}

// world is a server with a receiver and a clock that the test moves.
type world struct {
	*Service
	t    *testing.T
	r    *receiver
	time time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	r := &receiver{t: t, status: http.StatusNoContent, docs: map[string][]*WeeklyDocument{}}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	w := &world{Service: newTest(t), t: t, r: r, time: time.Now().UTC()}
	w.Address = srv.URL
	w.now = func() time.Time { return w.time }
	return w
}

// pass lets time pass; the server looks every hour.
func (w *world) pass(d time.Duration) (failed error) {
	w.t.Helper()
	for end := w.time.Add(d); w.time.Before(end); {
		w.time = w.time.Add(time.Hour)
		if err := w.sendIfDue(context.Background()); err != nil {
			failed = err
		}
	}
	return failed
}

func (w *world) share(yes bool) *Statistics {
	w.t.Helper()
	if err := w.Share(context.Background(), yes); err != nil {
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

const day = 24 * time.Hour

// Without a yes nothing is sent: not by a new server, nor by one that has
// been running for long, nor after a no, nor if the configuration says so.
func TestNothingIsSentWithoutAYes(t *testing.T) {
	for name, prepare := range map[string]func(*world){
		"a new server": func(*world) {},
		"a server with hosts, as after an upgrade": func(w *world) { storagetest.SeedFleet(t, w.DB, 1, 3) },
		"after a no": func(w *world) { w.share(false) },
		"after a yes and a no within the first day": func(w *world) {
			w.share(true)
			w.share(false)
		},
		"after a yes, switched off in the configuration": func(w *world) {
			w.share(true)
			w.Off = true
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
			if err := w.pass(30 * day); err != nil || w.r.asked != 0 {
				t.Errorf("%d requests, %v", w.r.asked, err)
			}
		})
	}
}

func TestAsksOnceWithTheFirstHost(t *testing.T) {
	w := newWorld(t)
	if st := w.state(); st.Ask || st.Sharing || st.ID != "" || st.Next != nil || st.Last != nil || st.Document.ID != "" {
		t.Fatalf("a new server: %+v", st)
	}
	storagetest.SeedFleet(t, w.DB, 1, 1)
	if !w.state().Ask {
		t.Fatal("does not ask with a host")
	}
	w.Off = true
	if w.state().Ask {
		t.Error("asks although the configuration switched it off")
	}
	w.Off = false
	if st := w.share(false); st.Ask || st.ID != "" {
		t.Errorf("after a no: %+v", st)
	}
	if st := w.share(true); st.Ask || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(st.ID) || st.Document.ID != st.ID {
		t.Errorf("after a yes: %+v", st)
	}
}

func TestSendsOnceAWeek(t *testing.T) {
	w := newWorld(t)
	id := w.share(true).ID
	if _ = w.pass(23 * time.Hour); w.r.asked != 0 {
		t.Fatal("sent on the first day")
	}
	w.share(true) // changes nothing
	if err := w.pass(time.Hour); err != nil || len(w.r.docs[id]) != 1 {
		t.Fatalf("%d documents after a day, %v", len(w.r.docs[id]), err)
	}
	st := w.state()
	if st.Last == nil || !st.Last.OK || st.Last.Error != "" || st.Last.Document.ID != id || !st.Next.Equal(st.Last.At.Add(7*day)) {
		t.Errorf("%+v, last %+v", st, st.Last)
	}
	if err := w.pass(21 * day); err != nil || len(w.r.docs[id]) != 4 {
		t.Errorf("%d documents after 22 days, %v", len(w.r.docs[id]), err)
	}
	for _, h := range w.r.headers {
		if len(h) > 4 || h.Get("User-Agent") != "Platypus" {
			t.Errorf("the request says more than it has to: %v", h)
		}
	}
	// Switched off for a month and on again: no document of the past.
	w.share(false)
	_ = w.pass(30 * day)
	if len(w.r.docs[id]) != 4 {
		t.Error("sent although switched off")
	}
	if st := w.share(true); st.ID != id || !st.Next.Equal(w.time.Add(day)) {
		t.Errorf("on again: %+v", st)
	}
}

func TestAFailureIsShownAndNotRepeated(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusFound, http.StatusOK} {
		w := newWorld(t)
		w.share(true)
		w.r.status = status
		if err := w.pass(6 * day); err == nil || w.r.asked != 1 {
			t.Errorf("%d: asked %d times, %v", status, w.r.asked, err)
		}
		if last := w.state().Last; last == nil || last.OK || last.Error == "" {
			t.Errorf("%d: last %+v", status, last)
		}
		w.r.status = http.StatusNoContent
		if err := w.pass(2 * day); err != nil || w.r.asked != 2 || !w.state().Last.OK {
			t.Errorf("%d: a week later asked %d times, %v", status, w.r.asked, err)
		}
	}
}

// One too many at the receiver: one more try within a day, then the usual week.
func TestTriesASecondTimeIfThereWereTooMany(t *testing.T) {
	w := newWorld(t)
	first := *w.share(true).Next
	w.r.status = http.StatusTooManyRequests
	_ = w.pass(day)
	if next := w.state().Next; w.r.asked != 1 || next.Before(first.Add(time.Hour)) || next.After(first.Add(25*time.Hour)) {
		t.Fatalf("asked %d times, next %v", w.r.asked, next)
	}
	_ = w.pass(6 * day)
	if next := w.state().Next; w.r.asked != 2 || !next.Equal(first.Add(7*day)) {
		t.Fatalf("asked %d times, next %v, want %v", w.r.asked, next, first.Add(7*day))
	}
	w.r.status = http.StatusNoContent
	if err := w.pass(2 * day); err != nil || w.r.asked != 3 {
		t.Errorf("asked %d times, %v", w.r.asked, err)
	}
}

// A yes is for what was shown: after an update that sends something else,
// nothing goes out before a new one. A no stays a no.
func TestAsksAgainWhenTheDocumentChanges(t *testing.T) {
	was := Format
	defer func() { Format = was }()
	for _, yes := range []bool{true, false} {
		Format = was
		w := newWorld(t)
		id := w.share(true).ID
		_ = w.pass(2 * day)
		w.share(yes)
		Format++
		if err := w.pass(30 * day); err != nil || w.r.asked != 1 {
			t.Errorf("yes %v: %d requests, %v", yes, w.r.asked, err)
		}
		if st := w.state(); st.Ask != yes || st.Sharing || st.Next != nil || st.ID != id {
			t.Errorf("yes %v: %+v", yes, st)
		}
		if st := w.share(true); st.Ask || !st.Sharing || st.ID != id || !st.Next.Equal(w.time.Add(day)) {
			t.Errorf("yes %v, agreed again: %+v", yes, st)
		}
	}
}

// A no that comes while somebody else's answer is stored is not overwritten.
func TestANoMeanwhileStays(t *testing.T) {
	w := newWorld(t)
	w.share(true)
	runs := 0
	err := w.change(context.Background(), func(a *answer, _ bool) (bool, error) {
		if runs++; runs == 1 {
			w.share(false)
		}
		a.Since = w.time
		return true, nil
	})
	if st := w.state(); err != nil || runs != 2 || st.Sharing {
		t.Errorf("%d runs, %v, %+v", runs, err, st)
	}
}

// What a broken receiver answers is stored as the error: only the start of it.
func TestALongAnswerIsCut(t *testing.T) {
	w := newWorld(t)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(rw).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = conn.Write([]byte("HTTP/1.1 " + strings.Repeat("x", 8<<10) + "\r\n\r\n"))
		_ = conn.Close()
	}))
	defer srv.Close()
	w.Address = srv.URL
	w.share(true)
	_ = w.pass(day)
	if last := w.state().Last; last == nil || last.OK || last.Error == "" || len(last.Error) > 200 {
		t.Errorf("last %+v", last)
	}
}

func TestDelete(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	old := w.share(true).ID
	_ = w.pass(8 * day)

	w.r.status = http.StatusInternalServerError
	err := w.Delete(ctx)
	if err == nil || strings.Contains(err.Error(), old) {
		t.Fatalf("error %v", err)
	}
	if st := w.state(); st.ID != old || st.Last == nil {
		t.Fatalf("a failure changed %+v", st)
	}
	w.r.status = http.StatusNoContent

	// While sharing: a new number, and a day before it is used.
	if err := w.Delete(ctx); err != nil || len(w.r.docs) != 0 {
		t.Fatalf("left %v, %v", w.r.docs, err)
	}
	st := w.state()
	if !st.Sharing || st.ID == "" || st.ID == old || st.Last != nil || !st.Next.Equal(w.time.Add(day)) {
		t.Fatalf("%+v", st)
	}
	_ = w.pass(2 * day)
	if len(w.r.docs[st.ID]) != 1 {
		t.Fatalf("documents %v", w.r.docs)
	}

	// Switched off, the number stays until what was sent is deleted.
	if off := w.share(false); off.ID != st.ID || off.Next != nil {
		t.Fatalf("%+v", off)
	}
	if err := w.Delete(ctx); err != nil || len(w.r.docs) != 0 {
		t.Fatalf("left %v, %v", w.r.docs, err)
	}
	if st := w.state(); st.ID != "" || st.Sharing || st.Last != nil {
		t.Fatalf("%+v", st)
	}
	asked := w.r.asked
	if err := w.Delete(ctx); err != nil || w.r.asked != asked {
		t.Errorf("deletes without a number: %v", err)
	}
}

// Deleted while a document is on its way: that one goes too.
func TestDeleteWhileSending(t *testing.T) {
	w := newWorld(t)
	old := w.share(true).ID
	w.r.during = func() {
		w.r.during = nil
		if err := w.Delete(context.Background()); err != nil {
			t.Error(err)
		}
		// As if the document came after it was deleted.
		w.r.docs[old] = []*WeeklyDocument{{}}
	}
	if err := w.pass(25 * time.Hour); err != nil || len(w.r.docs) != 0 {
		t.Errorf("left %v, %v", w.r.docs, err)
	}
	if st := w.state(); st.ID == old || st.Last != nil {
		t.Errorf("%+v", st)
	}
}

func TestShareNeedsAnAddressAndTheConfiguration(t *testing.T) {
	w := newWorld(t)
	w.Off = true
	if err := w.Share(context.Background(), true); err == nil {
		t.Error("switched on against the configuration")
	}
	w.Off, w.Address = false, ""
	if err := w.Share(context.Background(), true); err == nil {
		t.Error("switched on without an address")
	}
	if st := w.state(); st.Available || st.Document != nil {
		t.Errorf("%+v", st)
	}
}
