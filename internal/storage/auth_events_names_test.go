package storage_test

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// One attempt counts once, however many lines sshd writes for it.
func TestAuthEvents_CountsAttempts(t *testing.T) {
	const log, btmp = storage.AuthSourceAuthLog, storage.AuthSourceBtmp
	line := func(source, kind string, pid int64, at float64) *storage.AuthEvent {
		e := authEvent(source, kind, "x", at)
		e.PID = pid
		return e
	}
	closed := func(pid int64, at float64) *storage.AuthEvent {
		e := line(log, "disconnect", pid, at)
		e.Reason = "not authenticated"
		return e
	}
	// The newest first, as they are collected.
	for name, c := range map[string]struct {
		want  int64
		parts [][]*storage.AuthEvent
	}{
		"unknown name, password": {1, [][]*storage.AuthEvent{
			{line(log, "login_failed", 7, 30), line(log, "invalid_user", 7, 0)},
			{line(btmp, "login_failed", 0, 30), line(btmp, "login_failed", 0, 0)},
		}},
		"unknown name, password in an earlier part": {1, [][]*storage.AuthEvent{
			{line(log, "login_failed", 7, 100)}, {line(log, "invalid_user", 7, 0)},
			{line(btmp, "login_failed", 0, 100), line(btmp, "login_failed", 0, 0)},
		}},
		"unknown name, only keys": {1, [][]*storage.AuthEvent{
			{line(log, "disconnect", 7, 1), line(log, "invalid_user", 7, 0)}, {line(btmp, "login_failed", 0, 0)},
		}},
		"unknown name, only keys, no btmp": {1, [][]*storage.AuthEvent{{line(log, "invalid_user", 7, 0)}}},
		"unknown name, only keys, no log":  {1, [][]*storage.AuthEvent{{line(btmp, "login_failed", 0, 0)}}},
		"two connections, one with a password": {2, [][]*storage.AuthEvent{
			{line(log, "login_failed", 8, 31), line(log, "invalid_user", 8, 30), line(log, "invalid_user", 7, 0)},
			{line(btmp, "login_failed", 0, 31), line(btmp, "login_failed", 0, 30), line(btmp, "login_failed", 0, 0)},
		}},
		"known name, password": {1, [][]*storage.AuthEvent{
			{closed(7, 30), line(log, "login_failed", 7, 0)}, {line(btmp, "login_failed", 0, 0)},
		}},
		"known name, password in an earlier collection": {1, [][]*storage.AuthEvent{{line(log, "login_failed", 7, 0)}, {closed(7, 100)}}},
		"known name, only keys, three times":            {3, [][]*storage.AuthEvent{{closed(9, 2), closed(8, 1), closed(7, 0)}}},
		"known name, a login after a refused key": {0, [][]*storage.AuthEvent{
			{line(log, "disconnect", 7, 60), line(log, "login", 7, 0)},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			db := storagetest.OpenDB(t)
			h := authHost(t, db)
			for range 2 { // the overlap is read again
				for _, part := range c.parts {
					again := make([]*storage.AuthEvent, len(part))
					for i, e := range part {
						e := *e
						again[i] = &e
					}
					insertAuth(t, db, h, again...)
				}
			}
			days, err := db.AuthEvents().CountsByDay(context.Background(), h.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			var got int64
			for _, d := range days {
				if d.Kind == storage.AuthKindLoginFailed {
					got += d.Count
				}
			}
			if got != c.want {
				t.Errorf("counts %d, want %d: %+v", got, c.want, days)
			}
		})
	}
}

// A page is stored in parts, and a connection may be in two of them.
func TestAuthEvents_CountsAttemptsOfAPage(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := authHost(t, db)
	var page []*storage.AuthEvent
	for i := range 1200 {
		e := authEvent(storage.AuthSourceAuthLog, "disconnect", "x", 60-float64(i)/1000)
		if e.PID, e.Reason = int64(i%600+1), "not authenticated"; i >= 600 {
			e.Kind, e.Reason = storage.AuthKindLoginFailed, ""
		}
		page = append(page, e)
	}
	insertAuth(t, db, h, page...)
	if n := len(listAuth(t, db, storage.AuthEventFilter{HostID: h.ID, Kind: storage.AuthKindLoginFailed}, 2000)); n != 600 {
		t.Errorf("counts %d, want 600", n)
	}
}
