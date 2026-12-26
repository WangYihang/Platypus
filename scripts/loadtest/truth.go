package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/logship"
	"github.com/WangYihang/Platypus/internal/agent/neighbours"
	"github.com/WangYihang/Platypus/internal/agent/plugin"
	pluginbridge "github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	agentusage "github.com/WangYihang/Platypus/internal/agent/usage"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A simulated host is only worth something if it is like a real one.
// modeTruth lets the same server serve one of each, one after the other, and
// prints what was asked, what went over the line and what was written.
const (
	modeTruth = "truth"
	// modeRecord is the real agent of modeTruth, in the container.
	modeRecord  = "record"
	recordEnv   = "LOADTEST_RECORD"
	truthTarget = "platypus-perf-true"
)

// recording is what the container is told.
type recording struct {
	Addr, Out string
	Trust     trust
}

// recordAgent is the real agent, with its plugins, but in this program, so
// that every call can be noted. internal/cmd/agent has the same handlers.
func recordAgent(ctx context.Context) error {
	var r recording
	if err := json.Unmarshal([]byte(os.Getenv(recordEnv)), &r); err != nil {
		return err
	}
	out, err := os.Create(filepath.Join(r.Out, "calls.jsonl"))
	if err != nil {
		return err
	}
	calls := &callLog{to: out, payloads: r.Out}
	shipper := logship.New(logship.Options{})
	log.SetHandler(shipper.Handler(log.NewHandler(os.Stderr, "json")))
	root := filepath.Join(r.Out, "agent")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	plugins, err := plugin.New(plugin.Options{Paths: plugin.NewPaths(root)})
	if err != nil {
		return err
	}
	plugins.Load(ctx)
	defer plugins.Close(ctx)
	meter := agentusage.New(agent.FileSystemUsage())
	go meter.Run(ctx)
	f, err := newFleet(r.Addr, r.Trust, nil)
	if err != nil {
		return err
	}
	name, _ := os.Hostname()
	snapshot := agent.CollectSysInfo(ctx)
	snapshot.AgentSupport = plugin.AdvertisementProto()
	res, err := agent.Enroll(ctx, agent.EnrollOptions{
		ServerURL: "https://" + f.addr, PAT: enrolToken, Hostname: name, HTTPClient: f.client(0), ServerKey: f.key,
		BuildVersion: "loadtest", ProtocolVersion: link.ProtocolVersion,
		// Without it the server does not know the system, and sends the plugins of all.
		SysInfo: snapshot,
	})
	if err != nil {
		return err
	}
	f.identities = []identity{{AgentID: res.AgentID, Key: res.PrivateKey, Cert: res.Identity.CertPEM}}
	f.has = []*installed{{all: f.plugins}}
	noAddresses := func(context.Context, *v2pb.PublicAddressSources) []*v2pb.PublicAddress { return nil }
	f.dress = func(host, *link.Session, agent.AgentHandlerDeps) agent.AgentHandlerDeps {
		return calls.wrap(agent.AgentHandlerDeps{
			RPC: agent.AgentRPCHandlers{
				Exec: pluginbridge.Exec(plugins), SysInfo: agent.SysInfoOfHost(noAddresses, pluginbridge.SysInfo(plugins)),
				ProcessList: pluginbridge.ProcessList(plugins), SecurityScan: pluginbridge.SecurityScan(plugins),
				Neighbours: neighbours.Handle, PluginCall: plugins.Invoke,
			},
			PluginMgmt: plugins.HandleMgmt, PluginStream: plugins.DispatchStream,
		})
	}
	f.beside = func(ctx context.Context, _ host, sess *link.Session) {
		go func() { _ = shipper.Serve(ctx, sess) }()
		go func() { _ = meter.Serve(ctx, sess) }()
	}
	f.start(0)
	<-ctx.Done()
	f.halt()
	return nil
}

// stretch is a part of what happens to a host that is compared.
type stretch struct {
	name     string
	from, to time.Time
	bytes    int64
	rows     map[string]writes
	idle     time.Duration
}

// writes are rows of a table that were added, changed and deleted.
type writes struct{ add, change, remove int64 }

// truth has one host, real or simulated, on a server of its own.
type truth struct {
	config
	out      string
	place    place
	db       *storage.DB
	traffic  traffic
	conns    sync.Map
	stretchs []stretch
}

func measureTruth(ctx context.Context, c config, out string, res *result) error {
	c.database, res.Hosts = dbPostgres, 1
	if c.postgres == "" {
		return errors.New("truth needs -postgres")
	}
	var both [2]*truth
	for i, simulated := range []bool{false, true} {
		dir := filepath.Join(out, "real")
		if simulated {
			dir = filepath.Join(out, "simulated")
		}
		dir, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		both[i] = &truth{config: c, out: dir}
		if err := both[i].run(ctx, simulated); err != nil {
			return err
		}
	}
	table := compareTruth(both[0], both[1])
	fmt.Println(table)
	return os.WriteFile(filepath.Join(out, "truth.md"), []byte(table), 0o600)
}

func (t *truth) run(ctx context.Context, simulated bool) (err error) {
	if t.place, err = t.config.place("truth"); err != nil {
		return err
	}
	if err := os.RemoveAll(t.place.dir); err != nil {
		return err
	}
	if err := os.MkdirAll(t.place.data(), 0o700); err != nil {
		return err
	}
	if err := t.createDatabase(ctx, "truth", ""); err != nil {
		return err
	}
	srv, err := startServer(t.server, t.place.data(), t.place.dsn, filepath.Join(t.out, "server.log"))
	if err != nil {
		return err
	}
	defer func() { _ = srv.stop() }()
	if err := srv.ready(ctx); err != nil {
		return err
	}
	admin, err := signIn(ctx, webClient(), adminName)
	if err != nil {
		return err
	}
	if t.db, err = t.place.open(); err != nil {
		return err
	}
	defer func() { _ = t.db.Close() }()
	if err := everythingOn(ctx, admin, t.db); err != nil {
		return err
	}
	var trusted trust
	if err := admin.do(ctx, http.MethodGet, "/api/v1/install/trust", nil, &trusted); err != nil {
		return err
	}
	addr, err := t.forward(ctx)
	if err != nil {
		return err
	}
	if simulated {
		return t.simulated(ctx, addr, trusted)
	}
	return t.real(ctx, addr, trusted)
}

// everythingOn turns on what is off by default but costs something: hosts that
// carry others, neighbours and known vulnerabilities.
func everythingOn(ctx context.Context, admin *person, db *storage.DB) error {
	for key, value := range map[string]any{"relay.enabled": true, "vulnerabilities.enabled": true, "vulnerabilities.download": false} {
		if err := admin.do(ctx, http.MethodPut, "/api/v1/admin/settings/"+key, map[string]any{"value": value}, nil); err != nil {
			return err
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE projects SET relay_enabled = 1`); err != nil {
		return err
	}
	var project string
	if err := db.QueryRowContext(ctx, `SELECT id FROM projects WHERE slug = 'default'`).Scan(&project); err != nil {
		return err
	}
	return db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: project, Mode: storage.InventoryModeFull})
}

// forward counts what goes to the server and can end all connections.
func (t *truth) forward(ctx context.Context) (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	context.AfterFunc(ctx, func() { _ = l.Close() })
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = in.Close() }()
				out, err := t.traffic.dial(ctx, "tcp", serverAddr)
				if err != nil {
					return
				}
				t.conns.Store(out, true)
				defer t.conns.Delete(out)
				go func() { _, _ = io.Copy(out, in); _ = out.Close() }()
				_, _ = io.Copy(in, out)
			}()
		}
	}()
	return l.Addr().String(), nil
}

func (t *truth) real(ctx context.Context, addr string, trusted trust) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	told, err := json.Marshal(recording{addr, "/out", trusted})
	if err != nil {
		return err
	}
	_ = docker(ctx, nil, "rm", "-f", truthTarget)
	if err := docker(ctx, nil, "run", "-d", "--name", truthTarget, "--privileged", "--cgroupns=host", "--network", "host", "--tmpfs", "/run", "-v", "/sys/fs/cgroup:/sys/fs/cgroup:rw",
		"-v", self+":/loadtest:ro", "-v", t.out+":/out", t.image, "/sbin/init"); err != nil {
		return err
	}
	defer func() { _ = docker(context.WithoutCancel(ctx), nil, "rm", "-f", truthTarget) }()
	if !pause(ctx, 5*time.Second) {
		return ctx.Err()
	}
	if err := docker(ctx, nil, "exec", "-d", "-e", recordEnv+"="+string(told), truthTarget, "sh", "-c", "/loadtest record > /out/agent.log 2>&1"); err != nil {
		return err
	}
	return t.stretches(ctx)
}

func (t *truth) simulated(ctx context.Context, addr string, trusted trust) error {
	f, err := newFleet(addr, trusted, nil)
	if err != nil {
		return err
	}
	out, err := os.Create(filepath.Join(t.out, "calls.jsonl"))
	if err != nil {
		return err
	}
	calls := &callLog{to: out}
	f.dress = func(_ host, _ *link.Session, deps agent.AgentHandlerDeps) agent.AgentHandlerDeps {
		return calls.wrap(deps)
	}
	go func() {
		if err := f.enrol(ctx, 1, enrolToken); err != nil {
			say("%v", err)
			return
		}
		f.start(0)
	}()
	if err := t.stretches(ctx); err != nil {
		return err
	}
	f.halt()
	return nil
}

// stretches are the first connection, a second one, everything due again and a
// quiet time.
func (t *truth) stretches(ctx context.Context) error {
	for _, part := range []struct {
		name  string
		begin func() error
		// still is how long nothing may be asked before it is over.
		still time.Duration
	}{
		{"first connection", nil, 15 * time.Second},
		{"connects again", func() error {
			t.conns.Range(func(c, _ any) bool { _ = c.(net.Conn).Close(); return true })
			return nil
		}, 25 * time.Second},
		{"everything due", func() error {
			_, err := t.db.ExecContext(ctx, `UPDATE host_inventory_status SET last_attempt_unix = 1, last_success_unix = 1`)
			return err
		}, 65 * time.Second},
	} {
		say("%s: %s", filepath.Base(t.out), part.name)
		if err := t.stretch(ctx, part.name, part.begin, part.still); err != nil {
			return err
		}
	}
	return nil
}

// untilStill waits until the server has called nothing for as long as still.
func (t *truth) untilStill(ctx context.Context, from time.Time, still time.Duration) error {
	for last, size := time.Now(), int64(0); time.Since(last) < still; {
		if !pause(ctx, time.Second) {
			return ctx.Err()
		}
		info, err := os.Stat(filepath.Join(t.out, "calls.jsonl"))
		if err == nil && info.Size() != size {
			last, size = time.Now(), info.Size()
		} else if err != nil && time.Since(from) < time.Minute {
			last = time.Now()
		}
	}
	return nil
}

func (t *truth) stretch(ctx context.Context, name string, begin func() error, still time.Duration) error {
	before, err := tableWrites(ctx, t.place.dsn)
	if err != nil {
		return err
	}
	s := stretch{name: name, from: time.Now(), bytes: t.traffic.bytes.Load()}
	if begin != nil {
		if err := begin(); err != nil {
			return err
		}
	}
	if err := t.untilStill(ctx, s.from, still); err != nil {
		return err
	}
	s.to, s.bytes = time.Now(), t.traffic.bytes.Load()-s.bytes
	after, err := tableWrites(ctx, t.place.dsn)
	if err != nil {
		return err
	}
	s.rows = map[string]writes{}
	for table, w := range after {
		b := before[table]
		if d := (writes{w.add - b.add, w.change - b.change, w.remove - b.remove}); d != (writes{}) {
			s.rows[table] = d
		}
	}
	t.stretchs = append(t.stretchs, s)
	return nil
}

// tableWrites is what PostgreSQL counted so far.
func tableWrites(ctx context.Context, dsn string) (map[string]writes, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT relname, n_tup_ins, n_tup_upd, n_tup_del FROM pg_stat_user_tables`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]writes{}
	for rows.Next() {
		var name string
		var w writes
		if err := rows.Scan(&name, &w.add, &w.change, &w.remove); err != nil {
			return nil, err
		}
		out[name] = w
	}
	return out, rows.Err()
}

// callSum are the calls of one name in a stretch.
type callSum struct {
	n, in, out int
	took       time.Duration
}

func (t *truth) calls(s stretch) map[string]callSum {
	out := map[string]callSum{}
	raw, _ := os.ReadFile(filepath.Join(t.out, "calls.jsonl"))
	for sc := bufio.NewScanner(bytes.NewReader(raw)); sc.Scan(); {
		var c call
		if json.Unmarshal(sc.Bytes(), &c) != nil || c.At.Before(s.from) || c.At.After(s.to) {
			continue
		}
		sum := out[c.Name]
		out[c.Name] = callSum{sum.n + 1, sum.in + c.In, sum.out + c.Out, sum.took + c.Took}
	}
	return out
}

func compareTruth(real, simulated *truth) string {
	var b strings.Builder
	for i, r := range real.stretchs {
		s := simulated.stretchs[i]
		fmt.Fprintf(&b, "\n## %s\n\n%.0f kB over the line for the real host, %.0f kB for the simulated one.\n\n", r.name, float64(r.bytes)/1e3, float64(s.bytes)/1e3)
		b.WriteString("| Asked | Real: calls, kB asked, kB answered, ms | Simulated |\n|---|---|---|\n")
		rc, sc := real.calls(r), simulated.calls(s)
		show := func(c callSum) string {
			return fmt.Sprintf("%d, %.1f, %.1f, %d", c.n, float64(c.in)/1e3, float64(c.out)/1e3, c.took.Milliseconds())
		}
		for _, name := range both(rc, sc) {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", name, show(rc[name]), show(sc[name]))
		}
		b.WriteString("\n| Rows of | Real: added, changed, deleted | Simulated |\n|---|---|---|\n")
		for _, name := range both(r.rows, s.rows) {
			x, y := r.rows[name], s.rows[name]
			fmt.Fprintf(&b, "| %s | %d, %d, %d | %d, %d, %d |\n", name, x.add, x.change, x.remove, y.add, y.change, y.remove)
		}
	}
	return b.String()
}

// both are the names in either map, in order.
func both[V any](a, b map[string]V) []string {
	names := slices.AppendSeq(slices.Collect(maps.Keys(a)), maps.Keys(b))
	slices.SortFunc(names, cmp.Compare)
	return slices.Compact(names)
}
