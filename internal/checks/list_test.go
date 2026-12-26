package checks

import (
	"context"
	"errors"
	"testing"
	"time"
)

// What fails to answer is not known, and a full disk that others cannot write
// for counts once.
func TestCount(t *testing.T) {
	list := &List{}
	list.Add("backup", func(context.Context) ([]Check, error) { return nil, errors.New("no") })
	list.Add("database", func(context.Context) ([]Check, error) {
		return []Check{{Name: "database", State: Problem, Cause: "disk"}, {Name: "files", State: OK}}, nil
	})
	full := true
	list.AddOwn("disk", func(context.Context) ([]Check, error) {
		if full {
			return []Check{{Name: "disk", State: Warning}}, nil
		}
		return []Check{{Name: "disk", State: OK}}, nil
	})
	now := time.Now()
	list.Now = func() time.Time { return now }
	rows := list.Results(t.Context())
	if p, u := Count(rows); p != 1 || u != 1 {
		t.Errorf("%d problems, %d not known, want 1 and 1", p, u)
	}
	if rows[0].Name != "database" || rows[1].Name != "disk" || rows[2].Reason.Code != "not_answered" || rows[3].State != OK {
		t.Errorf("order: %+v", rows)
	}
	// Without its cause it counts itself. Others who ask share the results.
	full = false
	if p, _ := Count(list.Results(t.Context())); p != 1 || list.Results(t.Context())[1].Name != "disk" {
		t.Error("asked again too soon")
	}
	now = now.Add(resultsFor)
	if rows := list.Results(t.Context()); rows[1].Name == "disk" {
		t.Errorf("not asked again: %+v", rows)
	} else if p, _ := Count(rows); p != 1 {
		t.Errorf("%d problems without the cause, want 1", p)
	}
}

func TestSince(t *testing.T) {
	state := Warning
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	list := &List{Now: func() time.Time { return now }}
	list.Add("disk", func(context.Context) ([]Check, error) { return []Check{{Name: "disk", State: state}}, nil })
	since := func() *time.Time { now = now.Add(time.Minute); return list.Results(t.Context())[0].Since }
	if at := since(); at != nil {
		t.Errorf("since %v at the first look, which nobody knows", at)
	}
	state = Problem
	at := since()
	if at == nil || !at.Equal(now) {
		t.Fatalf("since %v, want %v", at, now)
	}
	if again := since(); again == nil || !again.Equal(*at) {
		t.Errorf("since %v, want still %v", again, at)
	}
	state = OK
	if at := since(); at != nil {
		t.Errorf("well since %v", at)
	}
}
