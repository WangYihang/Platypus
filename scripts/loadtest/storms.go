package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The bad moments of a server with many hosts, one after the other, on a new
// server: no data has to be made first. During each, someone signs in, opens
// the host list and a terminal and runs a command once a second.
const (
	stormEnrol   = "enrol"
	stormQuiet   = "quiet"
	stormRestart = "restart"
	stormCrash   = "crash"
	stormDrop    = "drop"
	stormDue     = "due"
	stormAlerts  = "alerts"
	stormBulk    = "bulk"
	stormBulkAll = "bulkall"
	stormUpgrade = "upgrade"
	stormRelay   = "relay"
)

var stormNames = []string{stormEnrol, stormQuiet, stormRestart, stormCrash, stormDrop, stormDue, stormAlerts, stormBulk, stormBulkAll, stormUpgrade, stormRelay}

// storms is one run of them.
type storms struct {
	scenario
	db      *storage.DB
	admin   *person
	project string
	// only are the storms to measure.
	only []string
	// tooLong are the simple things that took longer than they may.
	tooLong []string
}

func measureStorms(ctx context.Context, c config, out string, res *result) error {
	s := &storms{scenario: scenario{config: c, size: sizeFor(c.hosts), out: out, res: res}}
	s.only = strings.Split(c.storms, ",")
	if c.storms == "all" {
		s.only = stormNames
	}
	for _, name := range s.only {
		if !slices.Contains(stormNames, name) {
			return fmt.Errorf("%q is no storm; there are %s", name, strings.Join(stormNames, ", "))
		}
	}
	if err := s.begin(ctx); err != nil {
		return err
	}
	defer func() { _ = s.srv.stop() }()
	defer s.fleet.halt()
	defer func() { _ = s.db.Close() }()
	// Everything else needs the hosts.
	if err := s.storm(ctx, stormEnrol, s.enrolAll); err != nil {
		return err
	}
	for _, next := range []struct {
		name string
		do   func(context.Context, *probes) error
	}{
		{stormQuiet, func(ctx context.Context, _ *probes) error { pause(ctx, s.quiet); return nil }},
		{stormBulk, s.bulkCommand(stormBulk, bulkMost, 10)}, {stormBulkAll, s.bulkCommand(stormBulkAll, s.hosts, 3)},
		{stormRestart, s.restarted(false)}, {stormCrash, s.restarted(true)}, {stormDrop, s.dropAndReturn},
		{stormDue, s.allDue}, {stormAlerts, s.allNew}, {stormUpgrade, s.upgradeAll}, {stormRelay, s.relayOn},
	} {
		if !slices.Contains(s.only, next.name) {
			continue
		}
		if err := s.storm(ctx, next.name, next.do); err != nil {
			return err
		}
	}
	if len(s.tooLong) > 0 {
		return fmt.Errorf("%w: %s", errTooLong, strings.Join(s.tooLong, "; "))
	}
	return nil
}

var errTooLong = errors.New("something simple took too long")

// judge notes whether what took longest took longer than it may.
func (s *storms) judge(storm, what string, worst time.Duration) {
	if s.longest > 0 && worst > s.longest {
		s.tooLong = append(s.tooLong, fmt.Sprintf("%s: %s took %.1f s", storm, what, worst.Seconds()))
	}
}

func (s *storms) begin(ctx context.Context) (err error) {
	if s.place, err = s.config.place("storms"); err != nil {
		return err
	}
	if err := os.RemoveAll(s.place.dir); err != nil {
		return err
	}
	if err := os.MkdirAll(s.place.data(), 0o700); err != nil {
		return err
	}
	if err := s.publish(); err != nil {
		return err
	}
	if err := s.createDatabase(ctx, "storms", ""); err != nil {
		return err
	}
	if err := s.serve(ctx); err != nil {
		return err
	}
	if s.db, err = s.place.open(); err != nil {
		return err
	}
	if s.admin, err = signIn(ctx, webClient(), adminName); err != nil {
		return err
	}
	if err := s.settle(ctx); err != nil {
		return err
	}
	var t trust
	if err := s.admin.do(ctx, http.MethodGet, "/api/v1/install/trust", nil, &t); err != nil {
		return err
	}
	s.fleet, err = newFleet(serverAddr, t, nil)
	return err
}

// settle makes what the server needs before the first host: people, and
// everything turned on if asked for.
func (s *storms) settle(ctx context.Context) error {
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM projects WHERE slug = 'default'`).Scan(&s.project); err != nil {
		return err
	}
	for i := range mostPeople {
		user := map[string]any{"username": personName(i), "password": password, "role": "admin", "account_password": password}
		if err := s.admin.do(ctx, http.MethodPost, "/api/v1/users", user, nil); err != nil {
			return err
		}
	}
	if s.everything {
		return everythingOn(ctx, s.admin, s.db)
	}
	return nil
}

func (s *storms) serve(ctx context.Context) (err error) {
	var settings []string
	if s.connections > 0 {
		settings = append(settings, fmt.Sprintf("PLATYPUS_DATABASE_MAX_CONNECTIONS=%d", s.connections))
	}
	if s.srv, err = startServer(s.server, s.place.data(), s.place.dsn, filepath.Join(s.out, "server.log"), settings...); err != nil {
		return err
	}
	return s.srv.ready(ctx)
}

// newVersion is what the agents are upgraded to.
const newVersion = "9.9.9"

// publish has the server offer an agent of a usual size. No simulated agent
// checks the signature.
func (s *storms) publish() error {
	raw, err := os.ReadFile(s.agent)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.place.data(), "releases")
	key := "artifacts/" + newVersion + "/linux/amd64/platypus-agent"
	sum := sha256.Sum256(raw)
	manifest, err := json.Marshal(core.Manifest{Version: newVersion, Channel: "stable", ReleasedAt: time.Now(), Artifacts: []core.ManifestArtifact{
		{OS: "linux", Arch: "amd64", Key: key, Size: int64(len(raw)), SHA256: hex.EncodeToString(sum[:])},
	}})
	if err != nil {
		return err
	}
	for name, content := range map[string][]byte{key: raw, "manifest/stable.json": manifest, "manifest/stable.json.sig": []byte("none")} {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(file, content, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// storm measures what do causes, beside the probes.
func (s *storms) storm(ctx context.Context, name string, do func(context.Context, *probes) error) error {
	say("%s", name)
	w, err := s.watch(ctx, name)
	if err != nil {
		return err
	}
	p := s.probe(ctx, w)
	profiled := make(chan struct{})
	go func() {
		defer close(profiled)
		if name == stormRestart || name == stormCrash {
			pause(ctx, 5*time.Second) // until the new one runs
		}
		s.profileCPU(name, 20*time.Second)()
	}()
	err = do(ctx, p)
	p.stop()
	err = errors.Join(err, w.end(), s.report(name, p))
	<-profiled
	return err
}

func (s *storms) add(storm, name, unit string, value float64) {
	s.res.add(storm+": "+name, unit, value, 0)
	say("  %s: %.4g %s", name, value, unit)
}

func (s *storms) report(name string, p *probes) error {
	for _, q := range probeNames {
		times := p.seen.times[q]
		s.add(name, q+", p50", "ms", ms(quantile(times, .5)))
		s.add(name, q+", p95", "ms", ms(quantile(times, .95)))
		s.add(name, q+", worst", "ms", ms(quantile(times, 1)))
		s.judge(name, q, quantile(times, 1))
	}
	s.add(name, "requests that failed", "", float64(len(p.seen.failed)))
	if len(p.seen.failed) > 0 {
		if s.longest > 0 && name != stormRestart && name != stormCrash {
			s.tooLong = append(s.tooLong, name+": "+p.seen.failed[0])
		}
		s.res.Notes = append(s.res.Notes, name+": first failed request: "+p.seen.failed[0])
		say("  first failed request: %s", p.seen.failed[0])
	}
	return nil
}

// online waits until want agents are, and says how long half, most and all
// took.
func (s *storms) allOnline(ctx context.Context, name string, begin time.Time, want int) error {
	marks := map[string]int{"half online": want / 2, "95 % online": want * 95 / 100, "all online": want}
	for last := time.Now(); len(marks) > 0; {
		n := int(s.fleet.online.Load())
		for _, mark := range []string{"half online", "95 % online", "all online"} {
			if need, waits := marks[mark]; waits && n >= need {
				s.add(name, mark, "s", time.Since(begin).Seconds())
				delete(marks, mark)
			}
		}
		if time.Since(last) > 20*time.Second {
			last = time.Now()
			say("  %d of %d online after %.0f s; last error: %v", n, want, time.Since(begin).Seconds(), s.fleet.lastError.Load())
		}
		if time.Since(begin) > s.patience {
			s.add(name, "online when the wait ended", "", float64(n))
			return nil
		}
		if !pause(ctx, 200*time.Millisecond) {
			return ctx.Err()
		}
	}
	return nil
}

// allCollected waits until left is 0, or for no longer than the patience, and
// says how quick it went.
func (s *storms) allCollected(ctx context.Context, name, what string, begin time.Time, left func() (int, error)) error {
	first := -1
	for last := time.Now(); ; {
		n, err := left()
		if err != nil {
			return err
		}
		if first < 0 {
			first = max(n, s.enrolling(name))
		}
		took := time.Since(begin)
		switch {
		case n == 0:
			s.add(name, what+", all", "s", took.Seconds())
			return nil
		case took > s.patience:
			s.add(name, what+", done when the wait ended", "%", 100*float64(first-n)/float64(first))
			s.add(name, what+", each minute", "", float64(first-n)/took.Minutes())
			if n < first {
				s.add(name, what+", all, at this pace", "s", took.Seconds()*float64(first)/float64(first-n))
			}
			return nil
		}
		if time.Since(last) > 20*time.Second {
			last = time.Now()
			say("  %s: %d left after %.0f s", what, n, took.Seconds())
		}
		if !pause(ctx, time.Second) {
			return ctx.Err()
		}
	}
}

// enrolling is how many hosts there were to do at the beginning of name, when
// that is long ago by the time somebody counts.
func (s *storms) enrolling(name string) int {
	if name == stormEnrol {
		return s.hosts
	}
	return 0
}

// enrolAll has all hosts installed within the spread.
func (s *storms) enrolAll(ctx context.Context, p *probes) error {
	begin := time.Now()
	s.fleet.arrive(s.hosts, s.spread, enrolToken)
	p.hostsFrom(s.fleet)
	if err := s.allOnline(ctx, stormEnrol, begin, s.hosts); err != nil {
		return err
	}
	lacking := func(what string) func() (int, error) {
		return func() (n int, err error) {
			err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts h WHERE (SELECT COUNT(*) FROM `+what+`) = 0`).Scan(&n)
			return n, err
		}
	}
	// The files come last of all kinds.
	err := s.allCollected(ctx, stormEnrol, "hosts with their plugins", begin, lacking("host_plugins p WHERE p.host_id = h.id AND p.plugin_id = 'com.platypus.sys-file-caps-linux'"))
	if waited := s.fleet.usable(); len(waited) > 0 {
		s.add(stormEnrol, "a new host has a terminal and files, p50", "s", quantile(waited, .5).Seconds())
		s.add(stormEnrol, "a new host has a terminal and files, worst", "s", quantile(waited, 1).Seconds())
	}
	return errors.Join(err,
		s.allCollected(ctx, stormEnrol, "hosts collected", begin, lacking("host_inventory_status i WHERE i.host_id = h.id AND i.kind = 'file_integrity'")))
}

// restarted ends the server and starts it again: after a signal, as an upgrade
// of it does, or killed.
func (s *storms) restarted(killed bool) func(context.Context, *probes) error {
	return func(ctx context.Context, p *probes) error {
		name := stormRestart
		if killed {
			name = stormCrash
		}
		begin := time.Now()
		if killed {
			_ = s.srv.cmd.Process.Kill()
			<-s.srv.done
		} else if err := s.srv.stop(); err != nil {
			s.res.Notes = append(s.res.Notes, name+": the server said at its end: "+err.Error())
		}
		s.add(name, "server ended", "s", time.Since(begin).Seconds())
		if err := os.Rename(filepath.Join(s.out, "server.log"), filepath.Join(s.out, "server-before-"+name+".log")); err != nil {
			return err
		}
		if err := s.serve(ctx); err != nil {
			return err
		}
		s.add(name, "server answers", "s", time.Since(begin).Seconds())
		if err := s.allOnline(ctx, name, begin, s.hosts); err != nil {
			return err
		}
		pause(ctx, 30*time.Second)
		return nil
	}
}

// dropAndReturn cuts the line to many hosts, without a word on either side,
// and mends it after two minutes.
func (s *storms) dropAndReturn(ctx context.Context, _ *probes) error {
	dropped := min(2000, s.hosts*2/5)
	s.fleet.cut(dropped)
	begin := time.Now()
	for s.hosts-dropped < int(s.fleet.online.Load()) && time.Since(begin) < 2*time.Minute {
		if !pause(ctx, time.Second) {
			return ctx.Err()
		}
	}
	s.add(stormDrop, "hosts dropped", "", float64(dropped))
	pause(ctx, 2*time.Minute-time.Since(begin))
	s.fleet.cut(0)
	if err := s.allOnline(ctx, stormDrop, time.Now(), s.hosts); err != nil {
		return err
	}
	pause(ctx, 20*time.Second)
	return nil
}

// makeAllDue has the scheduler collect everything anew.
func (s *storms) makeAllDue(ctx context.Context, name string) error {
	begin := time.Now()
	if _, err := s.db.ExecContext(ctx, `UPDATE host_inventory_status SET last_attempt_unix = 1, last_success_unix = 1, consecutive_failures = 0`); err != nil {
		return err
	}
	return s.allCollected(ctx, name, "inventories collected", begin, func() (n int, err error) {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_inventory_status WHERE last_attempt_unix < ?`, begin.Unix()).Scan(&n)
		return n, err
	})
}

func (s *storms) allDue(ctx context.Context, _ *probes) error { return s.makeAllDue(ctx, stormDue) }

// allNew turns every rule on and puts something new on every host.
func (s *storms) allNew(ctx context.Context, _ *probes) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE alert_rules SET enabled = 1`); err != nil {
		return err
	}
	changedAt.Store(time.Now().Unix())
	if err := s.makeAllDue(ctx, stormAlerts); err != nil {
		return err
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts WHERE opened_at >= ?`, changedAt.Load()*1000).Scan(&n); err != nil {
		return err
	}
	s.add(stormAlerts, "alerts", "", float64(n))
	return nil
}

func (s *storms) agents() []string {
	var out []string
	for _, id := range s.fleet.identities {
		out = append(out, id.AgentID)
	}
	return out
}

func (s *storms) bulkCommand(name string, most, times int) func(context.Context, *probes) error {
	return func(ctx context.Context, _ *probes) error {
		c := &crowd{people: []*person{s.admin}, project: s.project, agents: s.agents()[:min(most, s.hosts)]}
		var took []time.Duration
		for range times {
			t, err := c.bulk(ctx)
			if err != nil {
				return err
			}
			took = append(took, t)
			pause(ctx, time.Second)
		}
		s.add(name, fmt.Sprintf("command on %d hosts, p50", len(c.agents)), "ms", ms(quantile(took, .5)))
		s.add(name, fmt.Sprintf("command on %d hosts, worst", len(c.agents)), "ms", ms(quantile(took, 1)))
		return nil
	}
}

// upgradeAll starts the batches for all hosts, as many as one may have.
func (s *storms) upgradeAll(ctx context.Context, _ *probes) error {
	begin := time.Now()
	s.fleet.upgraded.Store(0)
	for part := range slices.Chunk(s.agents(), bulkMost) {
		body := map[string]any{"agent_ids": part, "channel": "stable", "target_version": newVersion}
		if err := s.admin.do(ctx, http.MethodPost, "/api/v1/projects/"+s.project+"/agent_upgrades", body, nil); err != nil {
			return err
		}
	}
	if err := s.allCollected(ctx, stormUpgrade, "agents upgraded", begin, func() (int, error) { return s.hosts - int(s.fleet.upgraded.Load()), nil }); err != nil {
		return err
	}
	return s.allOnline(ctx, stormUpgrade, begin, s.hosts)
}

// relayOn lets hosts carry others, which every host is told.
func (s *storms) relayOn(ctx context.Context, _ *probes) error {
	if err := everythingOn(ctx, s.admin, s.db); err != nil {
		return err
	}
	pause(ctx, max(s.quiet, time.Minute))
	s.add(stormRelay, "lists of hosts sent", "", float64(s.fleet.lists.Load()))
	return nil
}
