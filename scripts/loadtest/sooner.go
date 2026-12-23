package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// soonerPhase has the last hosts due for their daily collections, first
// alone and then while the first s.sooner hosts are collected because of a
// suspicious login (#469): the others should not wait for them.
func (s *scenario) soonerPhase(ctx context.Context) error {
	db, err := s.place.open()
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	hosts := s.st.Hosts
	if !pause(ctx, settle) {
		return ctx.Err()
	}
	others := hosts[len(hosts)-s.sooner:]
	say("%d hosts are due", s.sooner)
	began := time.Now()
	if err := makeDue(ctx, db, others); err != nil {
		return err
	}
	if err := s.collectedAgain(ctx, db, "due, alone", others, began); err != nil {
		return err
	}
	say("%d hosts are due, and %d have a suspicious login", s.sooner, s.sooner)
	began = time.Now()
	if err := raiseLogins(ctx, db, s.st.Project, hosts[:s.sooner], began); err != nil {
		return err
	}
	// They were collected on connect, so there would be a pause.
	if err := makeDue(ctx, db, hosts); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- s.collectedAgain(ctx, db, "due, beside logins", others, began) }()
	err = s.collectedAgain(ctx, db, "after a login", hosts[:s.sooner], began)
	if other := <-done; err == nil {
		err = other
	}
	return err
}

func inList(hosts []string) (string, []any) {
	args := []any{}
	for _, v := range slices.Concat(hosts, inventory.SoonerKinds) {
		args = append(args, v)
	}
	marks := func(n int) string { return "?" + strings.Repeat(", ?", n-1) }
	return "host_id IN (" + marks(len(hosts)) + ") AND kind IN (" + marks(len(inventory.SoonerKinds)) + ")", args
}

func makeDue(ctx context.Context, db *storage.DB, hosts []string) error {
	where, args := inList(hosts)
	_, err := db.ExecContext(ctx, `UPDATE host_inventory_status SET last_attempt_unix = 0, consecutive_failures = 0 WHERE `+where, args...) //nolint:gosec // G202: only question marks
	return err
}

func raiseLogins(ctx context.Context, db *storage.DB, project string, hosts []string, at time.Time) error {
	rules, err := db.Alerts().EnabledRules(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(rules, func(r *storage.AlertRule) bool {
		return r.ProjectID == project && r.Kind == storage.AlertLoginAfterFailures
	})
	if i < 0 {
		return fmt.Errorf("no rule %s", storage.AlertLoginAfterFailures)
	}
	var c storage.AlertChanges
	for _, h := range hosts {
		c.Raise = append(c.Raise, storage.AlertRaise{Rule: rules[i], HostID: h, Subject: h + " 203.0.113.9", Severity: "critical", Title: "A login"})
	}
	return db.Alerts().Apply(ctx, c, at)
}

// collectedAgain waits until the hosts were collected since then. The first
// may wait a minute for the scheduler to look, so that has a line of its own.
func (s *scenario) collectedAgain(ctx context.Context, db *storage.DB, what string, hosts []string, since time.Time) error {
	where, args := inList(hosts)
	args = append(args, since.Unix())
	var first time.Duration
	for want := len(hosts) * len(inventory.SoonerKinds); ; {
		var done, failed int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(CASE WHEN last_error <> '' THEN 1 END) FROM host_inventory_status WHERE `+where+` AND last_attempt_unix > ?`, //nolint:gosec // G202: only question marks
			args...).Scan(&done, &failed); err != nil {
			return err
		}
		took := time.Since(since)
		if done > 0 && first == 0 {
			first = took
		}
		if done == want {
			s.res.add(what+": first collection", "s", first.Seconds(), 0)
			s.res.add(what+": from the first to the last", "s", (took - first).Seconds(), 0)
			s.res.add(what+": collections that failed", "", float64(failed), 0)
			return nil
		}
		if took > connectMost {
			return fmt.Errorf("%s: %d of %d after %s", what, done, want, took)
		}
		if !pause(ctx, 100*time.Millisecond) {
			return ctx.Err()
		}
	}
}
