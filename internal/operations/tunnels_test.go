package operations

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// tunnelFixture is newFixture with port forwarding on, in project A for
// 10.0.0.0/8:80 and *.internal:80, and an agent on hostA that echoes.
type tunnelFixture struct {
	*fixture
	ts    *Tunnels
	links *core.AgentLinkService
	reg   *settings.Registry
	drain *drain.State
	// address is what the agent says it dialed for a target.
	address func(target string) string
	// patience is how long a tunnel may stay open before that is a failure.
	patience time.Duration
}

func newTunnelFixture(t *testing.T, db *storage.DB) *tunnelFixture {
	t.Helper()
	f := &tunnelFixture{fixture: newFixtureOn(t, db), links: core.NewAgentLinkService(), reg: settings.New(db, nil), drain: drain.New(), patience: time.Minute}
	f.address = func(target string) string {
		if strings.Contains(target, ".internal") {
			return "192.0.2.1:80"
		}
		return target
	}
	f.links.Register(f.hostA.AgentID, fakeStreamSession(t, f.agent))
	f.ts = NewTunnels(db, f.links, f.reg)
	f.svc = New(Deps{DB: db, Tunnels: f.ts, Links: f.links})
	if err := db.Hosts().SetAgentSupport(t.Context(), f.hostA.AgentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeatureTCPConnect}}); err != nil {
		t.Fatal(err)
	}
	f.set(t, settings.KeyTunnelsEnabled, true)
	f.policy(t, true, "10.0.0.0/8:80", "*.internal:80")
	return f
}

func (f *tunnelFixture) agent(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
	host, port, err := forward.ReadTarget(hdr.Metadata)
	if err != nil {
		return
	}
	if code, ok := strings.CutPrefix(host, "says-"); ok {
		code, _, _ = strings.Cut(code, ".")
		_ = forward.Reject(stream, &forward.Refusal{Code: code, Message: strings.Repeat("long\n", 1000)})
		return
	}
	if strings.HasPrefix(host, "refused") {
		_ = forward.Reject(stream, &forward.Refusal{Code: forward.CodeNotAllowed, Message: "the list does not allow it"})
		return
	}
	conn, err := forward.Accept(stream, f.address(net.JoinHostPort(host, fmt.Sprint(port))))
	if err != nil {
		return
	}
	if _, err := io.Copy(struct{ io.Writer }{conn}, struct{ io.Reader }{conn}); err == nil {
		_ = conn.CloseWrite()
	}
	_ = conn.Close()
}

func (f *tunnelFixture) set(t *testing.T, key string, v any) {
	t.Helper()
	raw, _ := json.Marshal(v)
	if err := f.reg.Set(t.Context(), key, string(raw), "u-global-admin"); err != nil {
		t.Fatal(err)
	}
}

func (f *tunnelFixture) policy(t *testing.T, enabled bool, targets ...string) {
	t.Helper()
	if err := f.db.Tunnels().SetPolicy(t.Context(), "A", &storage.TunnelPolicy{Enabled: enabled, Targets: targets}); err != nil {
		t.Fatal(err)
	}
}

func (f *tunnelFixture) request(caller string) (*NewTunnel, error) {
	return f.svc.OpenTunnel.Do(context.Background(), f.callers[caller], &OpenTunnelRequest{
		Project: "A", HostID: f.hostA.ID, Mode: TunnelModePorts,
	})
}

func (f *tunnelFixture) connect(id, code string) (*Tunnel, error) {
	return f.svc.ConnectTunnel.Do(context.Background(), &Caller{Origin: OriginREST, IP: "192.0.2.1"}, &ConnectTunnelRequest{ID: id, Code: code, Bind: "127.0.0.1:80"})
}

// openTunnel is a tunnel with the client's end of it.
type openTunnel struct {
	*Tunnel
	sess  *link.Session
	ended chan string // why
}

func (f *tunnelFixture) open(t *testing.T, caller string) *openTunnel {
	t.Helper()
	n, err := f.request(caller)
	if err != nil {
		t.Fatal(err)
	}
	tn, err := f.connect(n.ID, n.Code)
	if err != nil {
		t.Fatal(err)
	}
	mine, theirs := net.Pipe()
	o := &openTunnel{Tunnel: tn, ended: make(chan string, 1)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		o.ended <- tn.Serve(drain.WithState(t.Context(), f.drain), theirs, func(string) { _ = theirs.Close() })
	}()
	o.sess, err = link.NewClientSession(mine)
	if err != nil {
		t.Fatal(err)
	}
	// Closing it ends whatever still waits for the tunnel or a connection in it.
	watchdog := time.AfterFunc(f.patience, func() {
		t.Errorf("the tunnel %s of %s is still open after %s", tn.row.ID, caller, f.patience)
		_ = o.sess.Close()
	})
	t.Cleanup(func() {
		watchdog.Stop()
		_ = o.sess.Close()
		<-done // it still writes to the database, which is closed next
	})
	return o
}

func (o *openTunnel) dial(host string) (*forward.Conn, error) {
	c, _, err := forward.Open(context.Background(), o.sess, host, 80, forward.Grant{}, "")
	return c, err
}

func (o *openTunnel) mustDial(t *testing.T, host string) *forward.Conn {
	t.Helper()
	c, err := o.dial(host)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func echo(c *forward.Conn) error {
	if _, err := c.Write([]byte("ping")); err != nil {
		return err
	}
	_, err := io.ReadFull(c, make([]byte, 4))
	return err
}

// rows are the tunnel's rows with action, the oldest first.
func (f *tunnelFixture) rows(t *testing.T, action, outcome string) []*storage.Activity {
	t.Helper()
	all, _, err := f.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{action}, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(all)
	return slices.DeleteFunc(all, func(a *storage.Activity) bool { return a.Outcome != outcome })
}

func tunnelMeta(t *testing.T, a *storage.Activity) map[string]any {
	t.Helper()
	m := map[string]any{}
	if a.Meta != "" {
		if err := json.Unmarshal([]byte(a.Meta), &m); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func wantKind(t *testing.T, what string, err error, kind apierror.Code, text string) {
	t.Helper()
	if KindOf(err) != kind || !strings.Contains(err.Error(), text) {
		t.Errorf("%s: %v (%v), want %v with %q", what, err, KindOf(err), kind, text)
	}
}

func TestTunnel_CarriesAndRecords(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	f.address = func(target string) string {
		if target == "meta.internal:80" {
			return "169.254.169.254:80"
		}
		return "10.0.0.1:80"
	}
	f.policy(t, true, "10.0.0.0/8:80", "*.internal:80", "169.254.169.254:80")
	tn := f.open(t, "operator")
	c := tn.mustDial(t, "10.0.0.1")
	if rows := f.rows(t, "tunnel.target", storage.OutcomeSuccess); len(rows) != 1 || rows[0].TargetLabel != "10.0.0.1:80" || rows[0].ActorUser != "u-a-operator" {
		t.Fatalf("while the connection is open: %+v", rows)
	}
	if err := echo(c); err != nil {
		t.Fatal(err)
	}
	if err := echo(tn.mustDial(t, "10.0.0.1")); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"meta.internal", "169.254.169.254"} {
		_ = tn.mustDial(t, host)
	}
	for _, r := range f.rows(t, "tunnel.target", storage.OutcomeSuccess)[1:] {
		if tunnelMeta(t, r)["metadata"] != true {
			t.Errorf("%s has no mark while it is open: %s", r.TargetLabel, r.Meta)
		}
	}
	for range 2 {
		_, err := tn.dial("192.0.2.7")
		var r *forward.Refusal
		if !errors.As(err, &r) || r.Code != forward.CodeNotAllowed {
			t.Fatalf("a target that is not listed: %v", err)
		}
	}
	for i := range 40 {
		_, _ = tn.dial(fmt.Sprintf("refused%d.internal", i))
	}

	if _, err := f.svc.EndTunnel.Do(t.Context(), f.callers["operator"], &TunnelRequest{Project: "A", ID: tn.row.ID}); err != nil {
		t.Fatal(err)
	}
	if why := <-tn.ended; why != TunnelEndedByUser {
		t.Errorf("ended because of %q", why)
	}
	first := tunnelMeta(t, f.rows(t, "tunnel.target", storage.OutcomeSuccess)[0])
	if first["addresses"] != nil {
		t.Errorf("the row of an address repeats it: %v", first)
	}
	if first["connections"] != 2.0 || first["bytes_sent"] != 8.0 || first["bytes_received"] != 8.0 {
		t.Errorf("completed row: %v", first)
	}
	denied := f.rows(t, "tunnel.target", storage.OutcomeDenied)
	if len(denied) != maxTunnelDenied+1 || tunnelMeta(t, denied[maxTunnelDenied])["refused"] != 21.0 {
		t.Errorf("%d denied rows, the last %+v", len(denied), denied[len(denied)-1])
	}
	end := f.rows(t, "tunnel.close", storage.OutcomeSuccess)
	if len(end) != 1 || tunnelMeta(t, end[0])["reason"] != TunnelEndedByUser || tunnelMeta(t, end[0])["bytes_sent"] != 8.0 || end[0].DurationMs == nil {
		t.Errorf("close: %+v", end)
	}
	if _, err := f.db.Tunnels().Get(t.Context(), tn.row.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("the row is still there: %v", err)
	}
}

// If the row of a target cannot be written there is no connection.
func TestTunnel_NoConnectionWithoutRow(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	f := newTunnelFixture(t, db)
	tn := f.open(t, "operator")
	if _, err := db.ExecContext(t.Context(), `ALTER TABLE activities RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.dial("10.0.0.1"); err == nil || !strings.Contains(err.Error(), "cannot be recorded") {
		t.Errorf("got %v", err)
	}
}

func TestTunnel_CodeWorksOnce(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	n, err := f.request("operator")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.connect(n.ID, "WRONG")
	wantKind(t, "a wrong code", err, apierror.CodeUnauthenticated, "wrong")
	_, err = f.connect(n.ID, "")
	wantKind(t, "no code", err, apierror.CodeInvalidArgument, "code")
	tn, err := f.connect(n.ID, n.Code)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.connect(n.ID, n.Code)
	wantKind(t, "a second time", err, apierror.CodeUnauthenticated, "used before")
	tn.Abandon(t.Context())

	if n, err = f.request("operator"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE tunnels SET code_expires_at = 1`); err != nil {
		t.Fatal(err)
	}
	_, err = f.connect(n.ID, n.Code)
	wantKind(t, "a minute later", err, apierror.CodeUnauthenticated, "too old")

	// Who lost the permission meanwhile gets no tunnel for the code.
	if n, err = f.request("operator"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().RemoveMember(t.Context(), "A", "u-a-operator"); err != nil {
		t.Fatal(err)
	}
	if _, err = f.connect(n.ID, n.Code); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("without the permission: %v", err)
	}
	if _, err := f.db.Tunnels().Get(t.Context(), n.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("its row is still there: %v", err)
	}
}

func TestOpenTunnel_Refusals(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	ctx := t.Context()

	for _, who := range []string{"viewer", "non-member"} {
		if _, err := f.request(who); err == nil {
			t.Errorf("%s got a tunnel", who)
		}
	}
	admin := *f.callers["admin"]
	for name, c := range map[string]struct {
		scopes []string
		mode   authz.ScopeMode
		ok     bool
	}{
		"no scopes":     {nil, authz.ScopesNone, false},
		"others only":   {[]string{"hosts:read", "hosts:exec"}, authz.ScopesEverywhere, false},
		"over MCP only": {[]string{"hosts:read"}, authz.ScopesMCPOnly, false},
		"written":       {[]string{"tunnels:open"}, authz.ScopesEverywhere, true},
	} {
		token := admin
		token.Origin, token.Token, token.TokenID, token.Scopes, token.ScopeMode = OriginREST, true, "tok", c.scopes, c.mode
		token.Limits = &storage.TokenProjects{All: true}
		f.callers["token"] = &token
		if _, err := f.request("token"); (err == nil) != c.ok || (!c.ok && KindOf(err) != apierror.CodeForbidden) {
			t.Errorf("token, %s: %v", name, err)
		}
	}
	if _, err := f.db.ExecContext(ctx, `DELETE FROM tunnels`); err != nil {
		t.Fatal(err)
	}

	f.policy(t, false, "10.0.0.0/8:80")
	_, err := f.request("admin")
	wantKind(t, "off in the project", err, apierror.CodeConflict, "this project")
	f.set(t, settings.KeyTunnelsEnabled, false)
	_, err = f.request("admin")
	wantKind(t, "off on the server", err, apierror.CodeConflict, "this server")
	f.set(t, settings.KeyTunnelsEnabled, true)
	f.policy(t, true, "10.0.0.0/8:80")

	for key, text := range map[string]string{
		settings.KeyTunnelsMaxPerUser: "a user", settings.KeyTunnelsMaxPerHost: "a host", settings.KeyTunnelsMaxPerServer: "it may",
	} {
		if _, err := f.request("admin"); err != nil {
			t.Fatal(err)
		}
		f.set(t, key, 1)
		_, err = f.request("admin")
		wantKind(t, key, err, apierror.CodeConflict, text)
		f.set(t, key, 0)
		if _, err := f.request("admin"); err != nil {
			t.Errorf("%s 0 is no limit: %v", key, err)
		}
		if _, err := f.db.ExecContext(ctx, `DELETE FROM tunnels`); err != nil {
			t.Fatal(err)
		}
	}

	if err := f.db.Hosts().SetAgentSupport(ctx, f.hostA.AgentID, nil); err != nil {
		t.Fatal(err)
	}
	_, err = f.request("admin")
	wantKind(t, "an older agent", err, apierror.CodeUnsupported, "--no-forwarding")
}

// Who may see and end whose tunnel.
func TestTunnels_ListAndEnd(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	of := map[string]string{}
	for _, who := range []string{"operator", "admin"} {
		of[who] = f.open(t, who).row.ID
	}
	for who, want := range map[string]int{"viewer": 0, "operator": 1, "admin": 2} {
		l, err := f.svc.ListTunnels.Do(t.Context(), f.callers[who], &ProjectRequest{Project: "A"})
		if err != nil || len(l.Tunnels) != want {
			t.Errorf("%s sees %+v, %v; want %d", who, l, err, want)
		}
	}
	end := func(who, project, id string) error {
		_, err := f.svc.EndTunnel.Do(t.Context(), f.callers[who], &TunnelRequest{Project: project, ID: id})
		return err
	}
	if err := end("operator", "A", of["admin"]); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("an operator ends the tunnel of an admin: %v", err)
	}
	// A token of the same user ends it only with a permission for it.
	for scope, ok := range map[string]bool{"projects:read": false, "projects:read,projects:settings": true, "projects:read,tunnels:open": true} {
		id, token := f.open(t, "admin").row.ID, *f.callers["admin"]
		token.Origin, token.Token, token.TokenID, token.Scopes, token.ScopeMode = OriginREST, true, "tok", strings.Split(scope, ","), authz.ScopesEverywhere
		token.Limits = &storage.TokenProjects{All: true}
		f.callers["token"] = &token
		if err := end("token", "A", id); (err == nil) != ok || !ok && KindOf(err) != apierror.CodeForbidden {
			t.Errorf("a token with %s: %v", scope, err)
		}
		if !ok {
			if err := end("admin", "A", id); err != nil {
				t.Error(err)
			}
		}
	}
	wantKind(t, "through another project", end("global-admin", "B", of["operator"]), apierror.CodeNotFound, "not found")
	if err := end("admin", "A", of["operator"]); err != nil {
		t.Error(err)
	}
	wantKind(t, "a second time", end("admin", "A", of["operator"]), apierror.CodeNotFound, "not found")
}

func TestTunnelPolicy(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	set := func(who string, enabled *bool, targets *[]string) (*TunnelPolicyView, error) {
		return f.svc.SetTunnelPolicy.Do(t.Context(), f.callers[who], &SetTunnelPolicyRequest{Project: "A", Enabled: enabled, Targets: targets})
	}
	on, targets := true, []string{" db.internal:5432 ", "0.0.0.0/0:443", "host:80"}
	if _, err := set("operator", &on, &targets); !Refused(err) {
		t.Errorf("an operator changed the targets: %v", err)
	}
	if _, err := set("admin", &on, nil); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("without targets: %v", err)
	}
	if _, err := set("admin", &on, &[]string{"nonsense"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("a target without a port: %v", err)
	}
	if _, err := set("admin", &on, &targets); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.GetTunnelPolicy.Do(t.Context(), f.callers["viewer"], &ProjectRequest{Project: "A"})
	want := []TunnelTarget{{"db.internal:5432", false}, {"0.0.0.0/0:443", true}, {"host:80", false}}
	if err != nil || !got.Enabled || !got.ServerEnabled || !slices.Equal(got.Targets, want) {
		t.Errorf("got %+v, %v", got, err)
	}
}

// onFakeClock runs test with a clock that jumps, on SQLite: a connection to
// PostgreSQL would stop it. Each runs in a process of its own, because yamux
// keeps used timers for all sessions of a process, and one of another clock
// breaks this one.
func onFakeClock(t *testing.T, test func(t *testing.T, f *tunnelFixture)) {
	t.Helper()
	const env = "PLATYPUS_TEST_FAKE_CLOCK"
	if os.Getenv(env) != t.Name() {
		cmd := exec.Command(os.Args[0], "-test.v", "-test.run=^"+strings.ReplaceAll(t.Name(), "/", "$/^")+"$")
		cmd.Env = append(os.Environ(), env+"="+t.Name())
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" ") {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	synctest.Test(t, func(t *testing.T) {
		db, err := storage.Open(filepath.Join(t.TempDir(), "db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			// What the end of the last tunnel writes: Close does not wait for it, and its files would come after the directory went.
			synctest.Wait()
			_ = db.Close()
		})
		f := newTunnelFixture(t, db)
		f.patience = 72 * time.Hour
		test(t, f)
	})
}

// A tunnel in steady use lives for days, and starts its log afresh each day.
func TestTunnel_ManyDays(t *testing.T) {
	onFakeClock(t, func(t *testing.T, f *tunnelFixture) {
		f.svc.accessRecheck = 25 * time.Second // fewer, to be done sooner
		tn := f.open(t, "operator")
		c := tn.mustDial(t, "10.0.0.1")
		_ = tn.mustDial(t, "10.0.0.2").Close() // on the first day only
		for range 2*24*3 + 1 {
			if err := echo(c); err != nil {
				t.Fatal(err)
			}
			time.Sleep(20 * time.Minute)
		}
		rows := f.rows(t, "tunnel.target", storage.OutcomeSuccess)
		if len(rows) != 4 {
			t.Fatalf("%d rows after two days with one target and one more on the first; want 4", len(rows))
		}
		for _, r := range rows[2:3] {
			m := tunnelMeta(t, r)
			if r.TargetLabel != "10.0.0.1:80" || m["connections"] != 1.0 || m["bytes_sent"].(float64) < 71*4 || m["bytes_sent"].(float64) > 73*4 || *r.DurationMs < (24*time.Hour).Milliseconds()-60000 {
				t.Errorf("a day: %s %s, %d ms", r.TargetLabel, r.Meta, *r.DurationMs)
			}
		}
	})
}

// Nobody tells that the access is gone; bytes flow meanwhile.
func TestTunnel_EndsWithoutEvent(t *testing.T) {
	onFakeClock(t, func(t *testing.T, f *tunnelFixture) {
		tn := f.open(t, "operator")
		c := tn.mustDial(t, "10.0.0.1")
		time.Sleep(time.Minute)
		if err := f.db.Projects().RemoveMember(t.Context(), "A", "u-a-operator"); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for echo(c) == nil {
			time.Sleep(time.Second)
		}
		if why := <-tn.ended; why != TunnelAccessEnded || time.Since(start) > 15*time.Second {
			t.Errorf("ended after %s because of %q", time.Since(start), why)
		}
	})
}

// A database that is gone ends a busy tunnel within 30 s.
func TestTunnel_EndsWithoutAnswer(t *testing.T) {
	onFakeClock(t, func(t *testing.T, f *tunnelFixture) {
		tn := f.open(t, "operator")
		c := tn.mustDial(t, "10.0.0.1")
		time.Sleep(time.Hour / 4)
		_ = f.db.Close()
		start := time.Now()
		for echo(c) == nil {
			time.Sleep(time.Second)
		}
		if why := <-tn.ended; why != TunnelAccessEnded || time.Since(start) < 15*time.Second || time.Since(start) > 31*time.Second {
			t.Errorf("ended after %s because of %q", time.Since(start), why)
		}
	})
}

func TestTunnel_TimeLimits(t *testing.T) {
	near := func(got, want time.Duration) bool { return got >= want && got <= want+15*time.Second }
	t.Run("a connection without a byte", func(t *testing.T) {
		onFakeClock(t, func(t *testing.T, f *tunnelFixture) {
			tn := f.open(t, "operator")
			busy, idle := tn.mustDial(t, "10.0.0.1"), tn.mustDial(t, "10.0.0.2")
			start, cut := time.Now(), make(chan time.Duration)
			go func() {
				_, err := idle.Read(make([]byte, 1))
				if err == nil || errors.Is(err, io.EOF) {
					t.Errorf("ended as if the peer had: %v", err)
				}
				cut <- time.Since(start)
			}()
			for range 40 {
				if err := echo(busy); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Minute)
			}
			if d := <-cut; !near(d, 30*time.Minute) {
				t.Errorf("after %s", d)
			}
		})
	})
	t.Run("a tunnel without a connection", func(t *testing.T) {
		onFakeClock(t, func(t *testing.T, f *tunnelFixture) {
			tn := f.open(t, "operator")
			c := tn.mustDial(t, "10.0.0.1")
			time.Sleep(20 * time.Minute)
			_ = c.CloseWrite()
			_, _ = io.Copy(io.Discard, struct{ io.Reader }{c})
			_ = c.Close()
			start := time.Now()
			if why := <-tn.ended; why != TunnelIdle || !near(time.Since(start), 30*time.Minute) {
				t.Errorf("after %s because of %q", time.Since(start), why)
			}
		})
	})
	t.Run("a longest life", func(t *testing.T) {
		onFakeClock(t, func(t *testing.T, f *tunnelFixture) {
			tn := f.open(t, "operator")
			start := time.Now()
			c := tn.mustDial(t, "10.0.0.1")
			f.set(t, settings.KeyTunnelsMaxHours, 2) // also for one that is open
			for echo(c) == nil {
				time.Sleep(time.Second)
			}
			if why := <-tn.ended; why != TunnelTimeLimit || !near(time.Since(start), 2*time.Hour) {
				t.Errorf("after %s because of %q", time.Since(start), why)
			}
		})
	})
}

// Fewer tunnels allowed: the latest end. Other targets: the tunnel stays, a
// connection to one that is gone does not.
func TestTunnel_FollowsChanges(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	first, second := f.open(t, "operator"), f.open(t, "operator")
	if first.row.CreatedAtMs == second.row.CreatedAtMs && second.row.ID < first.row.ID {
		first, second = second, first // opened in the same millisecond: the ids decide
	}
	kept, gone := first.mustDial(t, "10.0.0.1"), first.mustDial(t, "db.internal") // by its name only
	f.set(t, settings.KeyTunnelsMaxPerUser, 1)
	f.policy(t, true, "10.0.0.0/8:80")
	f.ts.Recheck()
	if why := <-second.ended; why != TunnelOverLimit {
		t.Errorf("the second ended because of %q", why)
	}
	if _, err := gone.Read(make([]byte, 1)); err == nil {
		t.Error("the connection to a target that is gone still reads")
	}
	if err := echo(kept); err != nil {
		t.Errorf("the other connection: %v", err)
	}
}

func TestTunnel_ConnectionLimits(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	tn, second := f.open(t, "operator"), f.open(t, "operator")
	var r *forward.Refusal
	f.ts.mu.Lock()
	f.ts.conns[connsOf{host: f.hostA.ID}] = maxTunnelHostConns
	f.ts.mu.Unlock()
	if _, err := tn.dial("10.0.0.1"); !errors.As(err, &r) || r.Code != forward.CodeBusy || !strings.Contains(r.Message, "256") {
		t.Errorf("a full host: %v", err)
	}
	f.ts.mu.Lock()
	f.ts.conns[connsOf{host: f.hostA.ID}] = 0
	f.ts.mu.Unlock()
	start := time.Now()
	for range maxTunnelUserConns {
		_ = tn.mustDial(t, "10.0.0.1")
	}
	for name, tn := range map[string]*openTunnel{"the same tunnel": tn, "another of the user": second} {
		if _, err := tn.dial("10.0.0.1"); !errors.As(err, &r) || r.Code != forward.CodeBusy || !strings.Contains(r.Message, "128") {
			t.Errorf("one too many, %s: %v", name, err)
		}
	}
	_ = f.open(t, "admin").mustDial(t, "10.0.0.1") // the others still can
	if d := time.Since(start); d < time.Second {
		t.Errorf("%d connections in %s, want at most 50 a second after the first 50", maxTunnelUserConns, d)
	}
}

// A stream counts before it has named its target, and that is short.
func TestTunnel_StreamHeader(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	tn := f.open(t, "operator")
	user := connsOf{f.hostA.ID, "u-a-operator"}
	count := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			f.ts.mu.Lock()
			n := f.ts.conns[user]
			f.ts.mu.Unlock()
			if n == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d connections are counted, want %d", n, want)
			}
		}
	}
	silent, err := tn.sess.OpenRaw()
	if err != nil {
		t.Fatal(err)
	}
	count(1)
	f.ts.Recheck()
	_ = tn.mustDial(t, "10.0.0.1") // the check does not mind one without a target
	count(2)
	_ = silent.Close()
	count(1)
	long, err := tn.sess.Open(v2pb.StreamType_STREAM_TYPE_TCP_CONNECT, make([]byte, maxTunnelHeader), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := long.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Errorf("a header that is too long: %v, want the stream closed", err)
	}
	count(1)
}

// A row tells where a name led, and that a target never answered.
func TestTunnel_RecordsWhereAndFailures(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	led, fails := 0, ""
	f.address = func(string) string { led++; return fmt.Sprintf("192.0.2.%d:80", led) }
	tn := f.open(t, "operator")
	for range maxTunnelAddrs + 2 {
		_ = tn.mustDial(t, "db.internal")
	}
	for _, code := range []string{forward.CodeConnectionRefused, forward.CodeTimeout, forward.CodeUnresolved, "made_up"} {
		host := "says-" + code + ".internal"
		for range 2 {
			var r *forward.Refusal
			if _, err := tn.dial(host); !errors.As(err, &r) || len(r.Message) > 300 || strings.Contains(r.Message, "\n") {
				t.Fatalf("%s: %v", host, err)
			}
			fails = r.Code
		}
		if code == "made_up" {
			code = forward.CodeUnreachable
		}
		if fails != code {
			t.Errorf("%s: the client is told %s", host, fails)
		}
		rows := f.rows(t, "tunnel.target", storage.OutcomeError) // while the tunnel is open
		if last := rows[len(rows)-1]; last.TargetLabel != host+":80" || tunnelMeta(t, last)["last_failure"] != code {
			t.Errorf("%s: %+v", host, last)
		}
	}
	if _, err := f.svc.EndTunnel.Do(t.Context(), f.callers["operator"], &TunnelRequest{Project: "A", ID: tn.row.ID}); err != nil {
		t.Fatal(err)
	}
	<-tn.ended
	for _, r := range f.rows(t, "tunnel.target", storage.OutcomeError) {
		if m := tunnelMeta(t, r); m["failures"] != 2.0 || m["connections"] != 0.0 {
			t.Errorf("%s: %v", r.TargetLabel, m)
		}
	}
	ok := f.rows(t, "tunnel.target", storage.OutcomeSuccess)
	if len(ok) != 1 {
		t.Fatalf("%d rows look like success, want the one of db.internal", len(ok))
	}
	want := []any{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4", "192.0.2.5"}
	if got, _ := tunnelMeta(t, ok[0])["addresses"].([]any); !slices.Equal(got, want) {
		t.Errorf("addresses %v, want %v", got, want)
	}
}

// A target that answers after a failure is a success that had one.
func TestTunnel_AnswersLater(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	address := "nonsense"
	f.address = func(string) string { return address }
	tn := f.open(t, "operator")
	if _, err := tn.dial("db.internal"); err == nil {
		t.Fatal("connected to nowhere")
	}
	address = "192.0.2.1:80"
	_ = tn.mustDial(t, "db.internal")
	rows := f.rows(t, "tunnel.target", storage.OutcomeSuccess)
	if len(rows) != 1 {
		t.Fatalf("%d rows of success", len(rows))
	}
	if m := tunnelMeta(t, rows[0]); m["failures"] != 1.0 || m["connections"] != 1.0 {
		t.Errorf("%v", m)
	}
}

// Where the agent says that it connected to has to be on the list too.
func TestTunnel_JudgesTheAnswer(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	tn := f.open(t, "operator")
	for _, to := range []string{"192.0.2.1:80", "127.0.0.1:80", "169.254.169.254:80"} {
		f.address = func(string) string { return to }
		var r *forward.Refusal
		if _, err := tn.dial("10.0.0.1"); !errors.As(err, &r) || r.Code != forward.CodeNotAllowed {
			t.Errorf("10.0.0.1 leads to %s: %v", to, err)
		}
	}
}

// The streams of a tunnel take no more memory than the limits say, and a
// tunnel whose CLI does not close them ends.
func TestTunnel_StreamsLeftOpen(t *testing.T) {
	heap := func() int {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int(m.HeapAlloc)
	}
	onFakeClock(t, func(t *testing.T, f *tunnelFixture) {
		tn := f.open(t, "operator")
		before := heap()
		data := make([]byte, 256<<10-4)
		binary.BigEndian.PutUint32(data, maxTunnelHeader+1)
		var opened atomic.Int64
		for range 4 * (maxTunnelStreams + forward.MaxWaiting) {
			go func() {
				s, err := tn.sess.OpenRaw()
				if err != nil {
					return
				}
				opened.Add(1)
				_, _ = s.Write(data)
			}()
			time.Sleep(time.Second / 50)
		}
		// 256 KiB a stream, as much again for how buffers grow, and 16 MiB
		// for all else, such as the CLI's end.
		const most = (maxTunnelStreams+forward.MaxWaiting)*512<<10 + 16<<20
		top := 0
		for start := time.Now(); time.Since(start) < 10*time.Minute; time.Sleep(5 * time.Second) {
			used := heap() - before
			if top = max(top, used); used > most {
				t.Fatalf("%d MiB after %s, want at most %d", used>>20, time.Since(start), most>>20)
			}
			select {
			case why := <-tn.ended:
				if why != TunnelLeftOpen {
					t.Errorf("ended because of %q", why)
				}
				t.Logf("%d streams were opened, at most %d MiB, ended after %s", opened.Load(), top>>20, time.Since(start))
				return
			default:
			}
		}
		t.Error("the tunnel goes on")
	})
}

// Connections that both ends close do not count, however many there are.
func TestTunnel_ManyStreams(t *testing.T) {
	onFakeClock(t, func(t *testing.T, f *tunnelFixture) {
		tn := f.open(t, "operator")
		for range 3 * maxTunnelStreams {
			if _, err := tn.dial("192.0.2.7"); err == nil {
				t.Fatal("connected to a target that is not listed")
			}
			c := tn.mustDial(t, "10.0.0.1")
			if err := echo(c); err != nil {
				t.Fatal(err)
			}
			_ = c.Close()
		}
	})
}

// A server that stops tells its tunnels to connect elsewhere.
func TestTunnel_EndsWithTheServer(t *testing.T) {
	f := newTunnelFixture(t, storagetest.OpenDB(t))
	tn := f.open(t, "operator")
	c := tn.mustDial(t, "10.0.0.1")
	f.drain.Expire()
	if why := <-tn.ended; why != drain.CloseReason {
		t.Errorf("ended because of %q", why)
	}
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, io.EOF) {
		t.Errorf("the connection: %v, want an error", err)
	}
}
