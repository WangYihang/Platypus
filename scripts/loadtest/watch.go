package main

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// What someone does once a second during a storm.
const (
	probeSignIn   = "sign-in"
	probeHosts    = "host list"
	probeTerminal = "open terminal"
	probeCommand  = "command"
	probeTag      = "set a tag"

	probeEvery = time.Second
	// probeMost is when a request counts as failed.
	probeMost = 3 * time.Minute
	// stall is how long nothing may take.
	stall = 2 * time.Second
	// evidenceMost is how often a storm's stalls are looked into.
	evidenceMost = 4
)

var probeNames = []string{probeSignIn, probeHosts, probeTerminal, probeCommand, probeTag}

// probes ask for simple things during a storm.
type probes struct {
	s    *storms
	w    *watcher
	seen latencies
	ctx  context.Context //nolint:containedctx // that of one storm, for its workers
	end  context.CancelFunc
	wg   sync.WaitGroup

	mu    sync.Mutex
	hosts func() []string
	ids   map[string]string
}

func (s *storms) probe(ctx context.Context, w *watcher) *probes {
	p := &probes{s: s, w: w, ids: map[string]string{}}
	p.ctx, p.end = context.WithCancel(ctx)
	if s.fleet != nil && len(s.fleet.identities) > 0 {
		p.hostsFrom(s.fleet)
	}
	for i, one := range []struct {
		name string
		do   func(ctx context.Context, n int) error
	}{{probeSignIn, p.signIn}, {probeHosts, p.list}, {probeTerminal, p.terminal}, {probeCommand, p.command}, {probeTag, p.tag}} {
		p.wg.Go(func() {
			pause(p.ctx, time.Duration(i)*probeEvery/5)
			for n := 0; p.ctx.Err() == nil; n++ {
				begin := time.Now()
				p.one(one.name, func(ctx context.Context) error { return one.do(ctx, n) })
				pause(p.ctx, probeEvery-time.Since(begin))
			}
		})
	}
	return p
}

// errNoHost: nobody is online yet.
var errNoHost = fmt.Errorf("no host is online")

func (p *probes) one(name string, do func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(p.ctx, probeMost)
	defer cancel()
	begin := time.Now()
	slow := time.AfterFunc(stall, func() { p.w.evidence(name) })
	defer slow.Stop()
	err := do(ctx)
	if err == errNoHost || p.ctx.Err() != nil && time.Since(begin) < stall { //nolint:errorlint // never wrapped
		return
	}
	p.seen.add(name, groupPage, time.Since(begin), nil)
	if err != nil {
		p.seen.add(name, groupPage, 0, fmt.Errorf("%s after %.1f s: %w", name, time.Since(begin).Seconds(), err))
	}
}

func (p *probes) stop() { p.end(); p.wg.Wait() }

// hostsFrom takes the hosts to ask from those of f that are online.
func (p *probes) hostsFrom(f *fleet) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hosts = f.connected
}

func (p *probes) host(n int) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hosts == nil {
		return "", errNoHost
	}
	all := p.hosts()
	if len(all) == 0 {
		return "", errNoHost
	}
	return all[n*7919%len(all)], nil
}

func (p *probes) signIn(ctx context.Context, n int) error {
	client := webClient()
	defer client.CloseIdleConnections()
	_, err := signIn(ctx, client, personName(n%mostPeople))
	return err
}

func (p *probes) list(ctx context.Context, _ int) error {
	return p.s.admin.do(ctx, http.MethodGet, "/api/v1/projects/"+p.s.project+"/hosts?limit=100", nil, nil)
}

func (p *probes) command(ctx context.Context, n int) error {
	agent, err := p.host(n)
	if err != nil {
		return err
	}
	c := &crowd{people: []*person{p.s.admin}, project: p.s.project, agents: []string{agent}}
	_, err = c.bulk(ctx)
	return err
}

func (p *probes) terminal(ctx context.Context, n int) error {
	agent, err := p.host(n)
	if err != nil {
		return err
	}
	ws, _, err := websocket.Dial(ctx, fmt.Sprintf("wss://%s/api/v1/projects/%s/agents/%s/terminal/ws", serverAddr, p.s.project, agent),
		&websocket.DialOptions{HTTPClient: p.s.admin.http, Subprotocols: []string{"tty", "Bearer." + p.s.admin.token}})
	if err != nil {
		return err
	}
	defer func() { _ = ws.CloseNow() }()
	if err := ws.Write(ctx, websocket.MessageBinary, []byte(`1{"columns":180,"rows":45}`)); err != nil {
		return err
	}
	if _, frame, err := ws.Read(ctx); err != nil || len(frame) == 0 || frame[0] != '4' {
		return fmt.Errorf("no shell: %q %w", frame, err)
	}
	_ = ws.Close(websocket.StatusNormalClosure, "") // the server may be quicker
	return nil
}

func (p *probes) tag(ctx context.Context, n int) error {
	agent, err := p.host(0)
	if err != nil {
		return err
	}
	p.mu.Lock()
	id := p.ids[agent]
	p.mu.Unlock()
	if id == "" {
		if err := p.s.db.QueryRowContext(ctx, `SELECT id FROM hosts WHERE agent_id = ?`, agent).Scan(&id); err != nil {
			return err
		}
		p.mu.Lock()
		p.ids[agent] = id
		p.mu.Unlock()
	}
	return p.s.admin.do(ctx, http.MethodPost, "/api/v1/projects/"+p.s.project+"/hosts/"+id+"/tags", map[string]string{"key": "seen", "value": fmt.Sprint(n)}, nil)
}

// watcher notes once a second what the database is doing, and how much the
// server and the others use.
type watcher struct {
	s      *storms
	name   string
	before usage
	stopIt context.CancelFunc
	wg     sync.WaitGroup
	log    int64
	admin  *sql.DB

	mu      sync.Mutex
	samples []sample
	// holders says how often a statement was seen while its transaction held
	// the write lock, held how often anything did.
	holders    map[string]int
	held, seen int
	memory     float64
	looked     int
	lastLook   time.Time
}

// sample is what pg_stat_activity says of the server's connections.
type sample struct {
	conns, active, locked int
	// oldest is the longest wait for a lock, in seconds.
	oldest float64
	cores  float64
}

func (s *storms) watch(ctx context.Context, name string) (*watcher, error) {
	w := &watcher{s: s, name: name}
	var err error
	if s.place.dsn != "" {
		if w.admin, err = sql.Open("pgx", s.place.dsn); err != nil {
			return nil, err
		}
		w.admin.SetMaxOpenConns(2)
	}
	if info, err := os.Stat(filepath.Join(s.out, "server.log")); err == nil {
		w.log = info.Size()
	}
	if s.fleet != nil {
		if w.before, err = s.srv.usage(&s.fleet.traffic); err != nil {
			return nil, err
		}
	}
	ctx, w.stopIt = context.WithCancel(ctx)
	w.wg.Go(func() { w.sampling(ctx) })
	if w.admin != nil {
		if err := s.resetStatements(ctx); err != nil {
			return nil, err
		}
		w.holders = map[string]int{}
		w.wg.Go(func() {
			for pause(ctx, 200*time.Millisecond) {
				w.holder(ctx)
			}
		})
	}
	return w, nil
}

// sampling notes each second what the server and its database do.
func (w *watcher) sampling(ctx context.Context) {
	var last usage
	var pid int
	for pause(ctx, time.Second) {
		srv := w.s.srv
		now, err := srv.usage(nil)
		if err != nil {
			continue // between its end and its start
		}
		one := sample{}
		if pid == srv.cmd.Process.Pid {
			one.cores = (now.server - last.server).Seconds() / now.at.Sub(last.at).Seconds()
		}
		last, pid = now, srv.cmd.Process.Pid
		if w.admin != nil {
			_ = w.admin.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE state <> 'idle'), COUNT(*) FILTER (WHERE wait_event_type = 'Lock'),
				COALESCE(MAX(EXTRACT(EPOCH FROM now() - query_start)) FILTER (WHERE wait_event_type = 'Lock'), 0)::float8
				FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()`).Scan(&one.conns, &one.active, &one.locked, &one.oldest)
		}
		w.mu.Lock()
		w.samples = append(w.samples, one)
		w.memory = max(w.memory, memoryMB(pid, memoryNow))
		w.mu.Unlock()
	}
}

// holder notes who has the lock that every write waits for (pgdriver.go).
func (w *watcher) holder(ctx context.Context) {
	var query string
	err := w.admin.QueryRowContext(ctx, `SELECT left(regexp_replace(a.query, '\s+', ' ', 'g'), 110) FROM pg_locks l JOIN pg_stat_activity a USING (pid)
		WHERE l.locktype = 'advisory' AND l.granted AND l.objid = 1886151028 AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database()) LIMIT 1`).Scan(&query)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen++; err == nil {
		w.held++
		w.holders[query]++
	}
}

// evidence keeps what the server and the database are doing while something
// simple waits.
func (w *watcher) evidence(what string) {
	w.mu.Lock()
	if w.looked >= evidenceMost || time.Since(w.lastLook) < 10*time.Second {
		w.mu.Unlock()
		return
	}
	w.looked++
	w.lastLook = time.Now()
	n := w.looked
	w.mu.Unlock()
	base := filepath.Join(w.s.out, fmt.Sprintf("%s-stall-%d", w.name, n))
	say("  %s waits for more than %s: see %s-*", what, stall, base)
	if w.admin != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = os.WriteFile(base+"-activity.txt", w.activity(ctx), 0o600)
	}
	if err := w.s.srv.profile("goroutine?debug=1", base+"-goroutines.txt"); err != nil {
		say("  no goroutines: %v", err)
	}
}

func (w *watcher) activity(ctx context.Context) []byte {
	var b bytes.Buffer
	rows, err := w.admin.QueryContext(ctx, `SELECT format('%s %s %s/%s blocked by %s, transaction %s s, statement %s s: %s', pid, state, wait_event_type, wait_event, pg_blocking_pids(pid),
		round(EXTRACT(EPOCH FROM now() - xact_start), 2), round(EXTRACT(EPOCH FROM now() - query_start), 2), left(regexp_replace(query, '\s+', ' ', 'g'), 300))
		FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid() ORDER BY xact_start`)
	if err != nil {
		return []byte(err.Error())
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err == nil {
			fmt.Fprintln(&b, line)
		}
	}
	if err := rows.Err(); err != nil {
		fmt.Fprintln(&b, err)
	}
	return b.Bytes()
}

func (w *watcher) end() error {
	w.stopIt()
	w.wg.Wait()
	if w.admin != nil {
		defer func() { _ = w.admin.Close() }()
	}
	s, u := w.s, usage{}
	var err error
	if u, err = s.srv.usage(&s.fleet.traffic); err != nil {
		return err
	}
	var cores, conns, active, locked []float64
	var oldest, all float64
	for _, one := range w.samples {
		cores, conns = append(cores, one.cores), append(conns, float64(one.conns))
		active, locked = append(active, float64(one.active)), append(locked, float64(one.locked))
		oldest = max(oldest, one.oldest)
		all += one.cores
	}
	took := u.at.Sub(w.before.at).Seconds()
	self := (u.self - w.before.self).Seconds()
	s.add(w.name, "took", "s", took)
	s.add(w.name, "server CPU", "cores", all/float64(max(len(cores), 1)))
	s.add(w.name, "server CPU, busiest second", "cores", most(cores))
	s.add(w.name, "load generator CPU", "cores", self/took)
	s.add(w.name, "PostgreSQL and system CPU", "cores", (u.machine-w.before.machine).Seconds()/took-self/took-all/float64(max(len(cores), 1)))
	s.add(w.name, "server memory, highest", "MB", w.memory)
	s.add(w.name, "traffic of all hosts", "MB", float64(u.traffic-w.before.traffic)/mega)
	if w.admin != nil {
		s.add(w.name, "connections, highest", "", most(conns))
		s.add(w.name, "connections at work, p95", "", at95(active))
		s.add(w.name, "connections that wait for a lock, p95", "", at95(locked))
		s.add(w.name, "connections that wait for a lock, highest", "", most(locked))
		s.add(w.name, "longest wait for a lock", "s", oldest)
		s.add(w.name, "write lock held", "% of the time", 100*float64(w.held)/float64(max(w.seen, 1)))
		var b bytes.Buffer
		for _, q := range slices.SortedFunc(maps.Keys(w.holders), func(a, b string) int { return cmp.Compare(w.holders[b], w.holders[a]) }) {
			fmt.Fprintf(&b, "%5.1f %%  %s\n", 100*float64(w.holders[q])/float64(w.held), q)
		}
		if err := errors.Join(os.WriteFile(filepath.Join(s.out, w.name+"-holders.txt"), b.Bytes(), 0o600), s.saveStatements(context.Background(), w.name+"-statements.txt")); err != nil {
			return err
		}
	}
	s.add(w.name, "stalls looked into", "", float64(w.looked))
	return w.errors()
}

func most(of []float64) float64 {
	if len(of) == 0 {
		return 0
	}
	return slices.Max(of)
}

func at95(of []float64) float64 {
	if len(of) == 0 {
		return 0
	}
	slices.Sort(of)
	return of[len(of)*95/100]
}

// errors counts the warnings and errors that the server wrote.
func (w *watcher) errors() error {
	f, err := os.Open(filepath.Join(w.s.out, "server.log"))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	// After a restart it is another file.
	if info, err := f.Stat(); err == nil && info.Size() > w.log {
		_, _ = f.Seek(w.log, io.SeekStart)
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	counts := map[string]int{}
	first := map[string]string{}
	for line := range bytes.Lines(raw) {
		var l struct{ Level, Msg, Error string }
		if json.Unmarshal(line, &l) != nil || l.Level != "ERROR" && l.Level != "WARN" && l.Level != "error" && l.Level != "warn" {
			continue
		}
		key := l.Level + " " + l.Msg
		if counts[key]++; first[key] == "" {
			first[key] = l.Error
		}
	}
	all := 0
	for _, n := range counts {
		all += n
	}
	w.s.add(w.name, "warnings and errors in the log", "", float64(all))
	names := slices.SortedFunc(maps.Keys(counts), func(a, b string) int { return cmp.Compare(counts[b], counts[a]) })
	for _, name := range names[:min(len(names), 5)] {
		line := fmt.Sprintf("%s: %d × %s (%.160s)", w.name, counts[name], name, first[name])
		w.s.res.Notes = append(w.s.res.Notes, line)
		say("  %s", line)
	}
	return nil
}
