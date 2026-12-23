package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// largeRecording is the size of a recording somebody left running.
	largeRecording = 1 << 30
	// readers play or export at the same moment.
	readers = 5
)

// changedAt, when set, is when something new came to every host, in Unix
// seconds.
var changedAt atomic.Int64

// morePhase measures what the other phases leave out: large recordings and
// exports, and new things on every host at once with every alert rule on.
func (s *scenario) morePhase(ctx context.Context) error {
	db, err := s.place.open()
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	s.fleet.calm(ctx, connectMost)
	if err := s.exports(ctx, db); err != nil {
		return err
	}
	return s.everyRule(ctx, db)
}

func (s *scenario) exports(ctx context.Context, db *storage.DB) error {
	id, err := s.leaveRunning(ctx, db)
	if err != nil {
		return err
	}
	project := "/api/v1/projects/" + s.st.Project + "/"
	for _, e := range []struct{ name, path string }{
		{"recording of 1 GB", "recordings/" + id + "/cast"},
		{"environment, CSV", "inventory/env/export?name=PATH"},
		{"environment, JSON", "inventory/env/export?name=PATH&format=json"},
		{"shell history, JSON", "inventory/command-history/export?format=json"},
		{"logins, JSON", "inventory/auth-events/export?format=json"},
		{"activity, all", "activities/export"},
	} {
		for _, n := range []int{1, readers} {
			if err := s.export(ctx, fmt.Sprintf("export, %s, %d at once", e.name, n), project+e.path, n); err != nil {
				return err
			}
		}
	}
	return nil
}

// export has n people read path to its end at the same time.
func (s *scenario) export(ctx context.Context, name, path string, n int) error {
	say("%s", name)
	people := make([]*person, n)
	for i := range people {
		var err error
		if people[i], err = signIn(ctx, webClient(), personName(i)); err != nil {
			return err
		}
	}
	if !pause(ctx, settle) {
		return ctx.Err()
	}
	end, err := s.phase()
	if err != nil {
		return err
	}
	var read atomic.Int64
	err = parallel(n, n, func(i int) error {
		size, err := people[i].read(ctx, path)
		read.Add(size)
		return err
	})
	u, memory, usageErr := end()
	s.res.add(name+": size of each", "MB", float64(read.Load())/mega/float64(n), 0)
	s.res.add(name+": took", "s", u.took.Seconds(), 0)
	s.res.add(name+": memory, highest", "MB", memory, s.memoryMB)
	if err != nil {
		return err
	}
	return usageErr
}

// read gets path without keeping it, and returns its size.
func (p *person) read(ctx context.Context, path string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+serverAddr+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	resp, err := p.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s: %s", path, resp.Status)
	}
	return io.Copy(io.Discard, resp.Body)
}

// leaveRunning stores a recording of largeRecording bytes.
func (s *scenario) leaveRunning(ctx context.Context, db *storage.DB) (string, error) {
	const id = "large-recording"
	dir := filepath.Join(s.place.data(), "recordings")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.Create(filepath.Join(dir, id+".cast")) //nolint:gosec // G304: the run's own folder
	if err != nil {
		return "", err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	size, err := w.WriteString(`{"version":2,"width":120,"height":40,"timestamp":1790000000}` + "\n")
	line, _ := json.Marshal([]any{1.5, "o", strings.Repeat("a line of a log that goes on and on\r\n", 25)})
	for line = append(line, '\n'); err == nil && size < largeRecording; size += len(line) {
		_, err = w.Write(line)
	}
	if err == nil {
		err = w.Flush()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	host, err := db.Hosts().GetByID(ctx, s.st.Hosts[0])
	if err != nil {
		return "", err
	}
	var user string
	if err := db.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, personName(0)).Scan(&user); err != nil {
		return "", err
	}
	if err := db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
		ID: id, ProjectID: s.st.Project, HostID: host.ID, AgentID: host.AgentID, UserID: user, Cols: 120, Rows: 40, Shell: "/bin/bash",
		FilePath: "recordings/" + id + ".cast", Status: storage.RecordingStatusRecording, StartedAt: time.Now().Add(-time.Hour),
	}); err != nil {
		return "", err
	}
	return id, db.TerminalRecordings().Finish(ctx, id, storage.RecordingStatusCompleted, int64(size), 3_600_000, int64(size/len(line)), "", time.Now())
}

// everyRule turns every alert rule on, puts something new on every host and
// has all of them connect and be collected at once.
func (s *scenario) everyRule(ctx context.Context, db *storage.DB) error {
	if _, err := db.ExecContext(ctx, `UPDATE alert_rules SET enabled = 1`); err != nil {
		return err
	}
	say("every rule is on; waiting for what the server knows of each host")
	if err := s.evaluated(ctx, db); err != nil {
		return err
	}
	var before int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts`).Scan(&before); err != nil {
		return err
	}
	s.fleet.halt()
	if _, err := db.ExecContext(ctx, `UPDATE host_inventory_status SET last_attempt_unix = 0, consecutive_failures = 0`); err != nil {
		return err
	}
	say("something new on every host, and all connect")
	changedAt.Store(time.Now().Unix())
	s.fleet.collected.Store(0)
	end, err := s.phase()
	if err != nil {
		return err
	}
	began := time.Now()
	s.fleet.start(0)
	stopWork := s.profileCPU("rules", 20*time.Second)
	limited, giveUp := context.WithTimeout(ctx, connectMost)
	defer giveUp()
	if err := s.fleet.settled(limited, progress()); err != nil {
		return err
	}
	s.res.add("new on every host: collections end", "s", time.Since(began).Seconds(), 0)
	stopWork()
	if err := s.evaluated(ctx, db); err != nil {
		return err
	}
	s.res.add("new on every host: last alert", "s", time.Since(began).Seconds(), 0)
	u, memory, err := end()
	if err != nil {
		return err
	}
	s.res.add("new on every host: server CPU time", "s", u.server.Seconds(), 0)
	s.res.add("new on every host: memory, highest", "MB", memory, s.memoryMB)
	return s.countAlerts(ctx, db, before)
}

// evaluated waits until no collection waits for the alert rules, three
// seconds long.
func (s *scenario) evaluated(ctx context.Context, db *storage.DB) error {
	for quiet, begin := 0, time.Now(); quiet < 3; {
		pending, err := db.Alerts().PendingSources(ctx, nil, 1)
		if err != nil {
			return err
		}
		if quiet++; len(pending) > 0 {
			quiet = 0
		}
		if time.Since(begin) > connectMost {
			return fmt.Errorf("the alert rules did not end within %s", connectMost)
		}
		if !pause(ctx, time.Second) {
			return ctx.Err()
		}
	}
	return nil
}

func (s *scenario) countAlerts(ctx context.Context, db *storage.DB, before int) error {
	var all int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts`).Scan(&all); err != nil {
		return err
	}
	s.res.add("new on every host: alerts", "", float64(all-before), 0)
	rows, err := db.QueryContext(ctx, `SELECT kind, COUNT(*) FROM alerts WHERE opened_at >= ? GROUP BY kind ORDER BY kind`, changedAt.Load()*1000)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return err
		}
		s.res.add("new on every host: alerts, "+kind, "", float64(n), 0)
	}
	return rows.Err()
}
