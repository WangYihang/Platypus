package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// connectMost is how long the first collections may take before the run
	// goes on without the rest.
	connectMost = 10 * time.Minute
	// standstill is how long nothing may be collected before it is over.
	standstill = 45 * time.Second
	// settle is a pause before the quiet phase, for what the collections
	// started.
	settle  = 15 * time.Second
	hostDay = 24 * 60 * 60
	// bulkLength is how long bulk commands run while people type.
	bulkLength = 20 * time.Second
	mega       = 1e6
)

// scenario is one measured run.
type scenario struct {
	config
	size
	st    *state
	place place
	out   string
	res   *result
	srv   *server
	fleet *fleet
}

func measureServer(ctx context.Context, c config, out string, res *result) error {
	s := &scenario{config: c, size: sizeFor(c.hosts), out: out, res: res}
	res.People, res.Days = s.people, s.days
	var err error
	if s.st, err = prepare(ctx, c); err != nil {
		return err
	}
	if err := s.copyData(ctx); err != nil {
		return err
	}
	if s.fleet, err = newFleet(serverAddr, s.st.Trust, s.st.Identities); err != nil {
		return err
	}
	s.fleet.hang = s.hang
	if err := s.restart(ctx); err != nil {
		return err
	}
	defer func() { _ = s.srv.stop() }()
	defer s.fleet.halt()
	if s.hang > 0 {
		s.res.Notes = append(s.res.Notes, fmt.Sprintf("%d hosts answered nothing; only the restart was measured.", s.hang))
		return nil
	}
	if s.sooner > 0 {
		return s.soonerPhase(ctx)
	}
	return errors.Join(s.quietPhase(ctx), s.workPhase(ctx), s.database(ctx))
}

// copyData makes the run's own copy, so every run starts from the same.
func (s *scenario) copyData(ctx context.Context) error {
	say("copying the data")
	from, err := s.config.place(fmt.Sprint(s.hosts))
	if err != nil {
		return err
	}
	if s.place, err = s.config.place("run"); err != nil {
		return err
	}
	if err := os.RemoveAll(s.place.dir); err != nil {
		return err
	}
	if err := os.CopyFS(s.place.data(), os.DirFS(from.data())); err != nil {
		return err
	}
	if err := s.createDatabase(ctx, "run", fmt.Sprint(s.hosts)); err != nil {
		return err
	}
	// Migrations newer than the data are not part of a restart.
	db, err := s.place.open()
	if err != nil {
		return err
	}
	return db.Close()
}

// phase measures what the server uses until the returned function is
// called, which returns the difference.
func (s *scenario) phase() (func() (usage, float64, error), error) {
	before, err := s.srv.usage(&s.fleet.traffic)
	if err != nil {
		return nil, err
	}
	memory := watchMemory(s.srv.cmd.Process.Pid)
	return func() (usage, float64, error) {
		highest := memory()
		u, err := s.srv.usage(&s.fleet.traffic)
		u.server -= before.server
		u.self -= before.self
		u.machine -= before.machine
		u.traffic -= before.traffic
		u.took = u.at.Sub(before.at)
		return u, highest, err
	}, nil
}

// profileCPU records the next seconds beside whatever is measured. The
// returned function waits for the end of it: there can be only one.
func (s *scenario) profileCPU(name string, length time.Duration) func() {
	var wg sync.WaitGroup
	wg.Go(func() {
		path := fmt.Sprintf("profile?seconds=%d", int(length.Seconds()))
		if err := s.srv.profile(path, filepath.Join(s.out, name+"-cpu.pprof")); err != nil {
			say("no profile of the %s phase: %v", name, err)
		}
	})
	return wg.Wait
}

// restart starts the server and all agents at the same moment, as after a
// short outage.
func (s *scenario) restart(ctx context.Context) error {
	say("starting the server and %d agents", s.hosts)
	var err error
	if s.srv, err = startServer(s.server, s.place.data(), s.place.dsn, filepath.Join(s.out, "server.log")); err != nil {
		return err
	}
	s.fleet.start(0)
	end, err := s.phase()
	if err == nil {
		if err = s.srv.ready(ctx); err == nil {
			s.res.add("server answers after its start", "s", time.Since(s.srv.started).Seconds(), 0)
			defer s.profileCPU("restart", 20*time.Second)()
			waits := s.workDuringRestart(ctx)
			err = errors.Join(s.settled(ctx), waits())
		}
	}
	if err != nil {
		s.fleet.halt()
		return errors.Join(err, s.srv.stop())
	}
	u, memory, err := end()
	s.res.add("half of the hosts online", "s", s.fleet.onlineAfter(0.5).Seconds(), 0)
	s.res.add("all hosts online", "s", s.fleet.onlineAfter(1).Seconds(), s.online)
	s.usage("restart", u, memory, 0)
	failures, logErr := countLines(filepath.Join(s.out, "server.log"), "collection failed", "database is locked")
	s.res.add("restart: collections that failed", "", float64(failures[0]), 0)
	s.res.add("restart: writes given up, database busy", "", float64(failures[1]), 0)
	if wal, err := os.Stat(filepath.Join(s.place.data(), "platypus.db-wal")); err == nil {
		s.res.add("restart: SQLite log (WAL), highest", "MB", float64(wal.Size())/mega, 0)
	}
	s.res.add("restart: server CPU time", "s", u.server.Seconds(), 0)
	s.res.add("restart: traffic of one host", "MB", float64(u.traffic)/mega/float64(s.hosts), 0)
	return errors.Join(err, logErr, s.stored(ctx), s.srv.profile("heap", filepath.Join(s.out, "restart-heap.pprof")))
}

// workDuringRestart opens the host list and sets a tag once a second, as
// someone who looks after the outage does, until the returned function is
// called.
func (s *scenario) workDuringRestart(ctx context.Context) func() error {
	ctx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	var seen latencies
	var failed error
	wg.Go(func() {
		p, err := signIn(ctx, webClient(), personName(0))
		if err != nil {
			failed = err
			return
		}
		hosts := "/api/v1/projects/" + s.st.Project + "/hosts"
		timed := func(name, method, path string, body any) {
			start := time.Now()
			err := p.do(ctx, method, path, body, nil)
			if ctx.Err() == nil {
				seen.add(name, groupPage, time.Since(start), err)
			}
		}
		for i := 0; pause(ctx, time.Second); i++ {
			timed("host list", http.MethodGet, hosts+"?limit=100", nil)
			timed("tag", http.MethodPost, hosts+"/"+s.st.Hosts[i%len(s.st.Hosts)]+"/tags", map[string]string{"key": "seen", "value": fmt.Sprint(i)})
		}
	})
	return func() error {
		stop()
		wg.Wait()
		s.res.latency("restart: host list", seen.times["host list"], 0, 0)
		s.res.latency("restart: setting a tag", seen.times["tag"], 0, 0)
		s.res.add("restart: slowest tag", "ms", ms(quantile(seen.times["tag"], 1)), 0)
		s.res.add("restart: requests that failed", "", float64(len(seen.failed)), 0)
		if len(seen.failed) > 0 {
			s.res.Notes = append(s.res.Notes, "First failed request in the restart: "+seen.failed[0])
		}
		return failed
	}
}

// settled waits until the server has asked every host for all it collects
// on connect, or gives up on the rest: it does not ask again.
func (s *scenario) settled(ctx context.Context) error {
	limited, giveUp := context.WithTimeout(ctx, connectMost)
	defer giveUp()
	show := progress()
	var last, still int
	err := s.fleet.settled(limited, func(online, collected int) {
		show(online, collected)
		if still++; collected != last || online < s.hosts {
			last, still = collected, 0
		}
		// Hosts that hang can hold up the others for longer than that.
		if s.hang == 0 && still > int(standstill.Seconds()) {
			giveUp()
		}
	})
	took := time.Since(s.srv.started)
	if err != nil && ctx.Err() == nil && limited.Err() != nil {
		missing := s.hosts - s.hang - int(s.fleet.collected.Load())
		s.res.Notes = append(s.res.Notes, fmt.Sprintf("The server stopped asking after some time: %d hosts were never asked for everything.", missing))
		s.res.add("restart: hosts not asked for everything", "", float64(missing), 0)
		err = nil
		if s.hang == 0 {
			took -= standstill
		}
	}
	s.res.add("restart: collections end", "s", took.Seconds(), 0)
	return err
}

// stored adds how much of what the server collects on connect it has
// stored since its start.
func (s *scenario) stored(ctx context.Context) error {
	db, err := s.place.open()
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var share float64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN last_success_unix >= ? THEN 1 END) * 100.0 / COUNT(*) FROM host_inventory_status`,
		s.srv.started.Unix()).Scan(&share); err != nil {
		return err
	}
	s.res.add("restart: collections stored", "%", share, 0)
	return nil
}

// countLines counts the lines of a file with each of the texts.
func countLines(path string, texts ...string) ([]int, error) {
	raw, err := os.ReadFile(path)
	counts := make([]int, len(texts))
	for line := range strings.Lines(string(raw)) {
		for i, text := range texts {
			if strings.Contains(line, text) {
				counts[i]++
			}
		}
	}
	return counts, err
}

// usage adds what a phase used. What is left of the machine is the
// database, when it is not in the server, and the system.
func (s *scenario) usage(phase string, u usage, memory, cpuTarget float64) {
	cores := func(d time.Duration) float64 { return d.Seconds() / u.took.Seconds() }
	s.res.add(phase+": server CPU", "cores", cores(u.server), cpuTarget)
	s.res.add(phase+": agents and people CPU", "cores", cores(u.self), 0)
	s.res.add(phase+": other CPU (PostgreSQL, system)", "cores", cores(max(u.machine-u.server-u.self, 0)), 0)
	s.res.add(phase+": server memory, highest", "MB", memory, s.memoryMB)
}

func (s *scenario) quietPhase(ctx context.Context) error {
	s.fleet.calm(ctx, connectMost)
	say("the first collections are over; nobody works for %s", s.quiet)
	if !pause(ctx, settle) {
		return ctx.Err()
	}
	end, err := s.phase()
	if err != nil {
		return err
	}
	profiled := s.profileCPU("quiet", s.quiet*3/4)
	if !pause(ctx, s.quiet) {
		return ctx.Err()
	}
	profiled()
	u, memory, err := end()
	s.usage("quiet", u, memory, s.quietCPU)
	s.res.add("quiet: traffic of one host in a day", "MB", float64(u.traffic)/mega/float64(s.hosts)/u.took.Seconds()*hostDay, 0)
	return err
}

func (s *scenario) workPhase(ctx context.Context) error {
	say("%d people work for %s", s.people, s.work)
	c := &crowd{project: s.st.Project, hosts: s.st.Hosts}
	for _, id := range s.st.Identities {
		c.agents = append(c.agents, id.AgentID)
	}
	for i := range s.people {
		p, err := signIn(ctx, webClient(), personName(i))
		if err != nil {
			return err
		}
		c.people = append(c.people, p)
	}
	if err := s.resetStatements(ctx); err != nil {
		return err
	}
	end, err := s.phase()
	if err != nil {
		return err
	}
	profiled := s.profileCPU("work", s.work*3/4)
	c.work(ctx, s.work)
	profiled()
	u, memory, err := end()
	s.usage("work", u, memory, 0)
	s.res.latency("pages, one request", c.seen.group(groupPage), s.page[0], s.page[1])
	s.res.latency("search", c.seen.group(groupSearch), s.search[0], s.search[1])
	s.res.latency("live request to a host", c.seen.group(groupLive), 0, s.live)
	s.res.latency("terminal, one key", c.seen.group(groupTerminal), 0, s.key)
	say("every request alone")
	alone := c.alone(ctx)
	s.res.each(alone)
	say("one command on every host, again and again for %s", bulkLength)
	took, keys, bulkFailed := c.typeDuringBulk(ctx, bulkLength)
	s.res.latency("one command on every host", took, 0, 0)
	s.res.latency("terminal, one key, during it", keys, 0, s.key)
	failed := slices.Concat(c.seen.failed, alone.failed, bulkFailed)
	s.res.add("requests that failed", "", float64(len(failed)), 0)
	if len(failed) > 0 {
		s.res.Notes = append(s.res.Notes, "First failed request: "+failed[0])
	}
	return errors.Join(err, s.srv.profile("heap", filepath.Join(s.out, "work-heap.pprof")), s.saveStatements(ctx))
}

// database reports the size after a year, calculated when the data covers
// less.
func (s *scenario) database(context.Context) error {
	// These grow with every day; the others hold what a host has now. The
	// metrics of #553 belong here, in history.write (data.go) and, as one
	// call for each host and minute, in the answers of the agents.
	growing := map[string]bool{
		"host_auth_events": true, "activities": true, "terminal_recordings": true, "alerts": true, "bulk_tasks": true, "bulk_task_hosts": true,
		"host_reports": true, "file_transfers": true,
	}
	var now, year float64
	var largest []string
	var growth []metric
	for i, t := range s.st.Tables {
		size := float64(t.Bytes)
		now += size
		if growing[t.Name] {
			size *= yearDays / float64(s.days)
			growth = append(growth, metric{Name: "growth, host and year: " + t.Name, Unit: "MB", Value: size / mega / float64(s.hosts)})
		}
		year += size
		if i < 8 {
			largest = append(largest, fmt.Sprintf("%s %.0f MB", t.Name, float64(t.Bytes)/mega))
		}
	}
	s.res.add("database after a year", "GB", year/1e9, s.databaseGB)
	if s.days != yearDays {
		s.res.add("database as measured", "GB", now/1e9, 0)
		s.res.Notes = append(s.res.Notes, fmt.Sprintf("The data covers %d days; the size after a year is calculated from it.", s.days))
	}
	s.res.Metrics = append(s.res.Metrics, growth...)
	s.res.Notes = append(s.res.Notes, "Largest tables, with indexes: "+strings.Join(largest, ", ")+".")
	return nil
}

// resetStatements starts PostgreSQL's statistics anew, where they are on.
func (s *scenario) resetStatements(ctx context.Context) error {
	_, err := s.statements(ctx, `SELECT pg_stat_statements_reset()::text`)
	return err
}

// saveStatements keeps the statements that took PostgreSQL the longest
// while people worked.
func (s *scenario) saveStatements(ctx context.Context) error {
	lines, err := s.statements(ctx, `SELECT format('%s ms in %s calls, %s ms each, %s rows: %s', round(total_exec_time), calls, round(mean_exec_time::numeric, 1), rows, query)
		FROM pg_stat_statements WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) ORDER BY total_exec_time DESC LIMIT 40`)
	if err != nil || len(lines) == 0 {
		return err
	}
	return os.WriteFile(filepath.Join(s.out, "statements.txt"), []byte(strings.Join(lines, "\n\n")+"\n"), 0o600)
}

func (s *scenario) statements(ctx context.Context, query string) ([]string, error) {
	if s.place.dsn == "" {
		return nil, nil
	}
	db, err := s.place.open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `CREATE EXTENSION IF NOT EXISTS pg_stat_statements`); err != nil {
		say("no statistics of statements: %v", err)
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		say("no statistics of statements: %v", err)
		return nil, nil
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	return out, rows.Err()
}
