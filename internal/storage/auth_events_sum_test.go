package storage_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// authMonthLater is when the tests' events are old enough to be summed.
var authMonthLater = time.UnixMicro(authAt).Add(storage.AuthSumAge + 3*time.Hour)

func sumAuth(t testing.TB, db *storage.DB, now time.Time) int64 {
	t.Helper()
	n, err := db.AuthEvents().SumFailed(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// authHost is a host whose login events were collected.
func authHost(t testing.TB, db *storage.DB) *storage.Host {
	t.Helper()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	if err := db.AuthEvents().SaveSource(context.Background(), h.ID, h.ProjectID, &storage.AuthSourceState{Source: storage.AuthSourceLog}); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSumFailed(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := authHost(t, db)
	log, failed := storage.AuthSourceJournal, storage.AuthKindLoginFailed
	hour := float64(3600 - authAt/second%3600) // the next full one
	ended := func(user, reason string, at float64) *storage.AuthEvent {
		e := authEvent(log, "disconnect", user, at)
		e.Reason = reason
		return e
	}
	no := false
	first, next := authEvent(log, failed, "root", 0), authEvent(log, failed, "root", 100)
	first.Success, next.Success = &no, &no
	insertAuth(t, db, h,
		first, next, authEvent(log, failed, "root", hour+1),
		authEvent(log, failed, "bob", 100), authEvent(log, storage.AuthKindLogin, "root", 100),
		ended("root", "not authenticated", 1), ended("root", "not authenticated", 101), ended("root", "", 102),
		authEvent(log, failed, "root", 30*24*3600))
	insertAuth(t, db, h, authEvent(storage.AuthSourceBtmp, failed, "root", 0), authEvent(storage.AuthSourceBtmp, failed, "root", 101))
	counts := func() any {
		t.Helper()
		days, err := db.AuthEvents().CountsByDay(context.Background(), h.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		remotes, err := db.AuthEvents().TopFailedRemotes(context.Background(), h.ID, 0, 9)
		if err != nil {
			t.Fatal(err)
		}
		return []any{days, remotes}
	}
	before := counts()

	if n := sumAuth(t, db, authMonthLater); n != 6 {
		t.Errorf("summed %d", n)
	}
	if after := counts(); !reflect.DeepEqual(before, after) {
		t.Errorf("counted %v before and %v after", before, after)
	}
	show := func() (out []string) {
		for _, e := range listAuth(t, db, storage.AuthEventFilter{HostID: h.ID}, 3) {
			from := ""
			if e.SumFromUs != 0 {
				from = fmt.Sprint(" since ", (e.SumFromUs-authAt)/second)
			}
			out = append(out, fmt.Sprintf("%s %s %d x%d%s", e.Kind, e.User, (e.TsUs-authAt)/second, e.Count, from))
		}
		slices.Sort(out)
		return out
	}
	want := []string{
		"disconnect root 101 x2 since 1", "disconnect root 102 x1", "login root 100 x1",
		"login_failed bob 100 x1 since 100", "login_failed root 100 x2 since 0",
		fmt.Sprintf("login_failed root %d x1 since %[1]d", int(hour)+1), "login_failed root 2592000 x1",
	}
	slices.Sort(want)
	if got := show(); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	if e := listAuth(t, db, storage.AuthEventFilter{HostID: h.ID, Success: &no, Remote: "192.0.2.1"}, 9); len(e) != 1 || e[0].Count != 2 {
		t.Errorf("found as failed: %+v", e)
	}

	// One that a gap brings later is added to its sum, a day after it came.
	late := authEvent(log, failed, "root", 50)
	if _, err := db.AuthEvents().Insert(context.Background(), h.ID, h.ProjectID, []*storage.AuthEvent{late}, authMonthLater.Unix()); err != nil {
		t.Fatal(err)
	}
	if n := sumAuth(t, db, authMonthLater.Add(time.Hour)); n != 0 {
		t.Errorf("summed %d that just came", n)
	}
	if n := sumAuth(t, db, authMonthLater.Add(25*time.Hour)); n != 1 {
		t.Errorf("summed %d late", n)
	}
	if got := show(); !slices.Contains(got, "login_failed root 100 x3 since 0") {
		t.Errorf("with a late one: %q", got)
	}
}

// More than one step takes, by two servers at once.
func TestSumFailed_TwoAtOnce(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := authHost(t, db)
	const all = 1300
	events := make([]*storage.AuthEvent, all)
	for i := range events {
		events[i] = authEvent(storage.AuthSourceBtmp, storage.AuthKindLoginFailed, fmt.Sprint("u", i%3), float64(i)/100)
	}
	insertAuth(t, db, h, events...)
	done := make(chan error)
	for range 2 {
		go func() {
			_, err := db.AuthEvents().SumFailed(context.Background(), authMonthLater)
			done <- err
		}()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	rows, times := listAuth(t, db, storage.AuthEventFilter{HostID: h.ID}, 50), int64(0)
	for _, e := range rows {
		times += e.Count
	}
	if len(rows) != 3 || times != all {
		t.Errorf("%d rows with %d attempts, want 3 with %d", len(rows), times, all)
	}
}
