package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The agents and the generator must describe the same host, in every run.
func TestHostIsRepeatable(t *testing.T) {
	for name, of := range map[string]func(host) any{
		"system info": func(h host) any { return h.sysInfo().GetMachineId() },
		"history":     func(h host) any { return h.history() },
		"logins":      func(h host) any { return h.logins(20_000) },
		"environment": func(h host) any { return h.envFiles() },
		"containers":  func(h host) any { return h.containers() },
	} {
		if !reflect.DeepEqual(of(3), of(3)) {
			t.Errorf("%s of a host differs from one call to the next", name)
		}
		if reflect.DeepEqual(of(3), of(6)) {
			t.Errorf("%s of two hosts is the same", name)
		}
	}
	if n := len(host(1).logins(20_000)); n != 10 {
		t.Errorf("%d login events a day, want 10", n)
	}
}

// Reading all pages gives every event since the time asked for, newest
// first, and only those of the logs asked for.
func TestLoginsPages(t *testing.T) {
	h, now := host(exposedEvery), int64(20_000*86_400+40_000)
	since := now - 2*86_400
	want := 0
	for d := int64(19_998); d <= 20_000; d++ {
		for _, e := range h.logins(d) {
			if e.Source == storage.AuthSourceJournal && e.TsUs >= since*1_000_000 && e.TsUs <= now*1_000_000 {
				want++
			}
		}
	}
	req := map[string]any{"sources": []string{storage.AuthSourceJournal}, "since": map[string]int64{storage.AuthSourceJournal: since}, "now": now, "cursor": ""}
	got, last := 0, now*1_000_000
	for range 20 {
		payload, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := h.pluginCall("collect_auth_events", payload)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Events []*storage.AuthEvent `json:"events"`
			Next   string               `json:"next_cursor"`
			Done   bool                 `json:"done"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatal(err)
		}
		for _, e := range page.Events {
			if e.TsUs > last || e.Source != storage.AuthSourceJournal {
				t.Fatalf("%s event at %d after one at %d", e.Source, e.TsUs, last)
			}
			last = e.TsUs
		}
		got += len(page.Events)
		if page.Done {
			if got != want || got == 0 {
				t.Fatalf("%d events, want %d", got, want)
			}
			return
		}
		req["cursor"] = page.Next
	}
	t.Fatal("the pages do not end")
}

// The server must find every plugin it would install.
func TestInstalledPlugins(t *testing.T) {
	plugins, err := allPlugins()
	if err != nil || len(plugins) < 10 {
		t.Fatalf("%d plugins, error %v", len(plugins), err)
	}
	for _, p := range plugins {
		if strings.HasSuffix(p.GetId(), "-windows") || p.GetVersion() == "" || p.GetPublisherKeyId() == "" {
			t.Errorf("unexpected plugin %v", p)
		}
	}
}

// A few days of data for a few hosts fill every table that grows.
func TestHistoryFillsTables(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", masterKey)
	db, err := storage.Open(filepath.Join(t.TempDir(), "platypus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	// A fixed day, because what happens follows from the date.
	ctx, now := t.Context(), time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	if err := db.Users().Create(ctx, &user.User{ID: "u", Username: "u", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p", Name: "p", Slug: "p", CreatedAt: now, CreatedBy: "u"}); err != nil {
		t.Fatal(err)
	}
	g := &history{db: db, users: []string{"u"}, now: now, days: 7, minuteDays: 1, log: t.Logf}
	for i := range 40 {
		name := host(i).name()
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: "p", MachineID: name, Fingerprint: name, Hostname: name, OS: "linux", SeenAt: now,
			AgentID: "agent-" + name, InitialApproval: storage.HostApprovalApproved,
		})
		if err != nil {
			t.Fatal(err)
		}
		g.hosts = append(g.hosts, h)
	}
	if err := g.write(ctx); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{
		"host_auth_events", "activities", "terminal_recordings", "file_transfers", "sessions", "alerts", "bulk_task_hosts", "host_reports", "host_security_findings", "host_metrics_hours", "host_metrics_minutes",
	} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil || n == 0 {
			t.Errorf("%s has %d rows, error %v", table, n, err)
		}
	}
}

func TestReport(t *testing.T) {
	times := []time.Duration{4 * time.Millisecond, time.Millisecond, 3 * time.Millisecond, 2 * time.Millisecond}
	if got := quantile(times, 0.5); got != 3*time.Millisecond {
		t.Errorf("median %s", got)
	}
	r := &result{Database: dbSQLite, Hosts: 5, Days: yearDays}
	r.add("all hosts online", "s", 90, 60)
	r.add("search, p95", "ms", 12.34, 100)
	old := &result{}
	old.add("all hosts online", "s", 60, 60)
	var b strings.Builder
	if err := r.write(&b, old); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"| all hosts online | 90.0 s | 60.0 | over | 60.0 | +50% |", "| search, p95 | 12.3 ms | 100 | ok | | |"} {
		if !strings.Contains(strings.Join(strings.Fields(b.String()), " "), line) {
			t.Errorf("no line %q in\n%s", line, b.String())
		}
	}
}

// The release test fails by judge alone: a fast server that also fails, or a
// slow one that passes, would make it worthless.
func TestJudgeKeepsWhatTookTooLong(t *testing.T) {
	s := &storms{config: config{longest: 2 * time.Second}}
	s.judge("restart", "sign-in", 2*time.Second)
	if len(s.tooLong) != 0 {
		t.Errorf("2 s are allowed, and it noted %q", s.tooLong)
	}
	s.judge("restart", "sign-in", 2100*time.Millisecond)
	if len(s.tooLong) != 1 || s.tooLong[0] != "restart: sign-in took 2.1 s" {
		t.Errorf("noted %q", s.tooLong)
	}
	s = &storms{}
	if s.judge("restart", "sign-in", time.Hour); len(s.tooLong) != 0 {
		t.Errorf("without a limit it noted %q", s.tooLong)
	}
}
