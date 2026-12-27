package operations

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/relay"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// linkedAs runs the link of an agent of project A, and returns the lists it
// is sent until it ends.
func linkedAs(t *testing.T, s *Service, agentID string, said *link.HelloRelay) <-chan *v2pb.RelayHosts {
	t.Helper()
	agentConn, serverConn := net.Pipe()
	l := &AgentLink{s: s, agent: authz.Agent{AgentID: agentID, ProjectID: "A"}, relay: said}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		l.Serve(context.Background(), serverConn, AgentLinkPeer{Start: time.Now()})
	}()
	agent, err := link.NewClientSession(agentConn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close(); <-ended })
	lists := make(chan *v2pb.RelayHosts, 100)
	go func() {
		defer close(lists)
		for {
			hdr, stream, err := agent.Accept()
			if err != nil {
				return
			}
			if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS {
				h := &v2pb.RelayHosts{}
				if link.ReadFrame(stream, h) == nil {
					lists <- h
				}
			}
			_ = stream.Close()
		}
	}()
	return lists
}

// awaitList returns the first list that is as wanted.
func awaitList(t *testing.T, lists <-chan *v2pb.RelayHosts, what string, ok func(*v2pb.RelayHosts) bool) {
	t.Helper()
	var last *v2pb.RelayHosts
	for after := time.After(20 * time.Second); ; {
		select {
		case h, open := <-lists:
			if !open {
				t.Fatalf("the link ended, not told %s; last: %v", what, last)
			}
			if last = h; ok(last) {
				return
			}
		case <-after:
			t.Fatalf("not told %s; last: %v", what, last)
		}
	}
}

func TestRelayHosts(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	reg := settings.New(f.db, nil)
	f.svc = New(Deps{DB: f.db, Links: newLinks(), Settings: reg})
	f.svc.relays.every, f.svc.relays.fresh = 20*time.Millisecond, time.Nanosecond
	yes, no := true, false
	set := func(who string, on *bool) (*RelayPolicy, error) {
		return f.svc.SetRelayPolicy.Do(ctx, f.callers[who], &SetRelayPolicyRequest{Project: "A", Enabled: on})
	}
	mark := func(who string, never *bool) error {
		_, err := f.svc.SetHostRelay.Do(ctx, f.callers[who], &SetHostRelayRequest{HostTarget: HostTarget{HostID: f.dbA.ID}, Never: never})
		return err
	}
	if _, err := set("operator", &yes); !Refused(err) {
		t.Errorf("an operator switched it on: %v", err)
	}
	if err := mark("operator", &yes); !Refused(err) {
		t.Errorf("an operator marked a host: %v", err)
	}
	if _, err := set("admin", nil); err == nil {
		t.Error("no switch was taken")
	}
	if mark("admin", nil) == nil {
		t.Error("no mark was taken")
	}

	web := linkedAs(t, f.svc, "ag-web-a", &link.HelloRelay{Addrs: []string{"10.0.0.1:7420"}})
	linkedAs(t, f.svc, "ag-db-a", &link.HelloRelay{Addrs: []string{"10.0.0.2:7420", "10.0.0.2:22"}, Next: "ag-web-a"})
	awaitList(t, web, "that it is off", func(h *v2pb.RelayHosts) bool { return !h.GetOn() })

	p, err := set("admin", &yes)
	if err != nil || !p.Enabled || p.ServerEnabled {
		t.Fatalf("%+v, %v", p, err)
	}
	if got, err := f.svc.relayProject(ctx, "A"); err != nil || got != nil {
		t.Errorf("on without the server's switch: %v, %v", got, err)
	}
	if err := reg.Set(ctx, settings.KeyRelayEnabled, "true", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	db := &v2pb.RelayHost{AgentId: "ag-db-a", Addrs: []string{"10.0.0.2:7420"}}
	awaitList(t, web, "of the other host", func(h *v2pb.RelayHosts) bool {
		return h.GetOn() && h.GetCarry() && len(h.GetHosts()) == 1 && h.GetHosts()[0].GetAgentId() == db.GetAgentId() && slices.Equal(h.GetHosts()[0].GetAddrs(), db.GetAddrs())
	})

	if err := mark("admin", &yes); err != nil {
		t.Fatal(err)
	}
	if p, err := f.svc.GetRelayPolicy.Do(ctx, f.callers["viewer"], &ProjectRequest{Project: "A"}); err != nil || !p.ServerEnabled || !slices.Equal(p.NeverHosts, []string{f.dbA.ID}) {
		t.Errorf("%+v, %v", p, err)
	}
	awaitList(t, web, "that the other host is marked", func(h *v2pb.RelayHosts) bool { return h.GetOn() && len(h.GetHosts()) == 0 })

	// The other host refuses by itself: without the mark it still carries nobody.
	if err := mark("admin", &no); err != nil {
		t.Fatal(err)
	}
	awaitList(t, web, "that the mark is gone", func(h *v2pb.RelayHosts) bool { return len(h.GetHosts()) == 1 })
	refusing := linkedAs(t, f.svc, "ag-db-a", &link.HelloRelay{Addrs: []string{"10.0.0.2:7420"}, Refuses: true})
	awaitList(t, refusing, "its list", func(h *v2pb.RelayHosts) bool { return h.GetOn() })
	f.db.Relay().Notify() // no waiting for the next look
	awaitList(t, web, "that the other host refuses", func(h *v2pb.RelayHosts) bool { return h.GetOn() && len(h.GetHosts()) == 0 })
	if p, err := f.svc.GetRelayPolicy.Do(ctx, f.callers["viewer"], &ProjectRequest{Project: "A"}); err != nil || len(p.NeverHosts) != 0 || !slices.Equal(p.RefusingHosts, []string{f.dbA.ID}) {
		t.Errorf("%+v, %v", p, err)
	}
	if g, err := f.db.Relay().Gateways(ctx, "A", time.Now().Add(-time.Hour), 9); err != nil || slices.ContainsFunc(g, func(g storage.RelayGateway) bool { return g.HostID == f.dbA.ID }) {
		t.Errorf("new hosts are sent through it: %+v, %v", g, err)
	}

	if _, err := set("admin", &no); err != nil {
		t.Fatal(err)
	}
	awaitList(t, web, "that it is off again", func(h *v2pb.RelayHosts) bool { return !h.GetOn() })
}

func TestEnrollThrough(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	reg := settings.New(f.db, nil)
	f.svc = New(Deps{DB: f.db, Links: newLinks(), Settings: reg})
	f.svc.relays.every = time.Hour // it does not wait for the next look
	// As in the server, where each group of routes has a service of its own.
	rest := New(Deps{DB: f.db, Settings: reg, Enrollment: enrollment.New(f.db)})
	issue := func() *enrollment.InstallArtifact {
		t.Helper()
		a, err := rest.IssueInstallArtifact.Do(ctx, f.callers["admin"], &IssueInstallArtifactRequest{Project: "A", ServerEndpoint: "server:9443"})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	web := linkedAs(t, f.svc, "ag-web-a", &link.HelloRelay{Addrs: []string{"10.0.0.1:7420"}})
	awaitList(t, web, "that it is off", func(h *v2pb.RelayHosts) bool { return !h.GetOn() })
	if a := issue(); a.Through != nil {
		t.Errorf("a ticket although it is off: %+v", a.Through)
	}

	if err := reg.Set(ctx, settings.KeyRelayEnabled, "true", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	yes := true
	if _, err := rest.SetRelayPolicy.Do(ctx, f.callers["admin"], &SetRelayPolicyRequest{Project: "A", Enabled: &yes}); err != nil {
		t.Fatal(err)
	}
	awaitList(t, web, "that it is on", func(h *v2pb.RelayHosts) bool { return h.GetOn() && len(h.GetTickets()) == 0 })

	a := issue()
	if a.Through == nil || len(a.Through.Gateways) != 1 || a.Through.Gateways[0].HostID != f.hostA.ID || time.Until(a.Through.ExpiresAt) > time.Hour {
		t.Fatalf("%+v", a.Through)
	}
	awaitList(t, web, "of the ticket", func(h *v2pb.RelayHosts) bool {
		return len(h.GetTickets()) == 1 && h.GetTickets()[0].GetHash() == relay.TicketHash(a.Through.Ticket) && h.GetTickets()[0].GetSecondsLeft() <= 3600
	})
	if _, err := rest.RevokeInstallArtifact.Do(ctx, f.callers["admin"], &InstallArtifactRequest{Project: "A", DownloadID: a.DownloadID}); err != nil {
		t.Fatal(err)
	}
	awaitList(t, web, "that the ticket is gone", func(h *v2pb.RelayHosts) bool { return h.GetOn() && len(h.GetTickets()) == 0 })

	issue()
	if p, err := f.db.Relay().Project(ctx, "A", time.Now(), time.Now().Add(61*time.Minute)); err != nil || len(p.Tickets) != 0 {
		t.Errorf("after an hour: %+v, %v", p, err)
	}
	if p, err := f.db.Relay().Project(ctx, "B", time.Now(), time.Now()); err != nil || len(p.Tickets) != 0 {
		t.Errorf("in another project: %+v, %v", p, err)
	}
	if _, err := rest.SetHostRelay.Do(ctx, f.callers["admin"], &SetHostRelayRequest{HostTarget: HostTarget{HostID: f.hostA.ID}, Never: &yes}); err != nil {
		t.Fatal(err)
	}
	if a := issue(); a.Through != nil {
		t.Errorf("through a host that carries nobody: %+v", a.Through)
	}
	awaitList(t, web, "that it carries nobody", func(h *v2pb.RelayHosts) bool { return h.GetOn() && !h.GetCarry() && len(h.GetTickets()) == 0 })
}

// The others hear of a rejected host at once, as it may be carried by them.
func TestRejectHost_IsNews(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	changed := f.db.Relay().Changed()
	if _, err := f.svc.RejectHost.Do(t.Context(), f.callers["admin"], &HostDecisionRequest{HostTarget: HostTarget{HostID: f.dbA.ID}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Error("nobody is told")
	}
}

// A database that does not answer switches nothing off.
// A host between that goes on carrying while it is off gains nothing by it.
func TestRelayHosts_OffEndsLinksThroughOthers(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	reg := settings.New(f.db, nil)
	f.svc = New(Deps{DB: f.db, Links: newLinks(), Settings: reg})
	f.svc.relays.every, f.svc.relays.fresh, f.svc.relays.end = 20*time.Millisecond, time.Nanosecond, 100*time.Millisecond
	set := func(on bool) {
		if _, err := f.svc.SetRelayPolicy.Do(ctx, f.callers["admin"], &SetRelayPolicyRequest{Project: "A", Enabled: &on}); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.Set(ctx, settings.KeyRelayEnabled, "true", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	set(true)
	web := linkedAs(t, f.svc, "ag-web-a", &link.HelloRelay{Addrs: []string{"10.0.0.1:7420"}})
	on := func(h *v2pb.RelayHosts) bool { return h.GetOn() }
	off := func(h *v2pb.RelayHosts) bool { return !h.GetOn() }
	awaitList(t, web, "that it is on", on)
	behind := &link.HelloRelay{Addrs: []string{"10.0.0.2:7420"}, Next: "ag-web-a"}
	db := linkedAs(t, f.svc, "ag-db-a", behind)
	awaitList(t, db, "that it is on", on)
	ends := func(lists <-chan *v2pb.RelayHosts) {
		t.Helper()
		awaitList(t, lists, "that it is off", off)
		for after := time.After(20 * time.Second); ; {
			select {
			case _, open := <-lists:
				if !open {
					return
				}
			case <-after:
				t.Fatal("still linked through another host")
			}
		}
	}
	set(false)
	ends(db)
	ends(linkedAs(t, f.svc, "ag-db-a", behind)) // and so does the next one
	awaitList(t, web, "that it is off", off)
	set(true)
	awaitList(t, web, "that it is on again: its own link stays", on)
}

func TestRelayBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var ended atomic.Int32
		b := &relayBehind{after: relayEnd, end: func() { ended.Add(1) }}
		b.told(true)
		b.told(false)
		time.Sleep(relayEnd / 2)
		b.told(true) // in time
		time.Sleep(time.Hour)
		if ended.Load() != 0 {
			t.Error("it ended although it was on again")
		}
		b.told(false)
		time.Sleep(relayEnd / 2)
		b.told(false) // does not begin anew
		time.Sleep(relayEnd/2 + time.Second)
		if ended.Load() != 1 {
			t.Errorf("ended %d times", ended.Load())
		}
	})
}

func TestRelayHosts_Error(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	f.svc = New(Deps{DB: f.db, Settings: settings.New(f.db, nil)})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.svc.relayProject(ctx, "A"); err == nil {
		t.Error("no error")
	}
}

// A project that was deleted is off, and no error at each look.
func TestRelayProject_Deleted(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	reg := settings.New(f.db, nil)
	if err := reg.Set(t.Context(), settings.KeyRelayEnabled, "true", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	if p, err := New(Deps{DB: f.db, Settings: reg}).relayProject(t.Context(), "deleted"); p != nil || err != nil {
		t.Errorf("%+v, %v", p, err)
	}
}

func TestRelayProject_WhoIsBarred(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx, now := t.Context(), time.Now()
	kek := make([]byte, 32)
	t.Setenv(pki.KEKEnvVar, hex.EncodeToString(kek))
	ca := pki.New(f.db)
	if _, err := ca.EnsureCA(ctx, "A", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	issue := func(agentID string) int64 {
		pub, _, _ := ed25519.GenerateKey(rand.Reader)
		c, err := ca.IssueAgentCert(ctx, pki.IssueInput{ProjectID: "A", AgentID: agentID, AgentPubKey: pub})
		if err != nil {
			t.Fatal(err)
		}
		return c.Serial
	}
	old := issue("ag-web-a")
	issue("ag-web-a")
	issue("ag-db-a")
	if err := f.db.IssuedCerts().Revoke(ctx, "A", old, "", "lost", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Hosts().Archive(ctx, f.dbA.ID, "u-global-admin", "", now); err != nil {
		t.Fatal(err)
	}
	if p, err := f.db.Relay().Project(ctx, "A", now, now); err != nil || len(p.Barred) != 0 {
		t.Errorf("an archived host may come back, but: %+v, %v", p, err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET approval_status = 'rejected' WHERE id = ?`, f.dbA.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ag-web-a", "ag-db-a"} {
		if err := f.db.Relay().SetReported(ctx, id, storage.RelayReport{Addrs: []string{"10.0.0.1:7420"}}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	p, err := f.db.Relay().Project(ctx, "A", now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.RevokedCerts, []int64{old}) || !slices.Equal(p.Barred, []string{"ag-db-a"}) || len(p.Hosts) != 1 || p.Hosts[0].AgentID != "ag-web-a" {
		t.Errorf("%+v", p)
	}
	// Its certificates have expired by then.
	if p, err := f.db.Relay().Project(ctx, "A", now, now.Add(10*365*24*time.Hour)); err != nil || len(p.RevokedCerts)+len(p.Barred)+len(p.Hosts) != 0 {
		t.Errorf("later: %+v, %v", p, err)
	}
}

// A marked host does not carry others when it comes back after a long time.
func TestRelayHostsFor_MarkedAndLongAway(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx, now := t.Context(), time.Now()
	if err := f.db.Relay().SetNever(ctx, f.dbA.ID, true); err != nil {
		t.Fatal(err)
	}
	p, err := f.db.Relay().Project(ctx, "A", now.Add(time.Hour), now) // nobody was seen since
	if err != nil {
		t.Fatal(err)
	}
	if l := relayHostsFor(p, "ag-db-a", nil); !l.GetOn() || l.GetCarry() {
		t.Errorf("told %+v", l)
	}
}

func TestRelayReported(t *testing.T) {
	bad := []string{
		"10.0.0.1:22", "127.0.0.1:7420", "[::1]:7420", "0.0.0.0:7420", "0.1.2.3:7420", "224.0.0.1:7420", "[ff02::1]:7420",
		"255.255.255.255:7420", "250.0.0.1:7420", "169.254.169.254:7420", "[::ffff:169.254.169.254]:7420", "[fe80::1%eth0]:7420",
		"100.100.100.200:7420", "168.63.129.16:7420", "192.0.0.192:7420", "[fd00:ec2::254]:7420", "[fd20:ce::254]:7420", "host:7420", "",
	}
	if addrs, _ := relayReported(&link.HelloRelay{Addrs: bad}, ""); len(addrs) != 0 {
		t.Errorf("believed %q", addrs)
	}
	good := []string{"10.0.0.1:7420", "10.0.0.1:7420", "[::ffff:10.0.0.1]:7420", "[2001:db8::1]:7420", "192.168.1.9:7420"}
	for _, c := range []struct {
		seen, next string
		want       []string
	}{
		{"192.168.1.9", "", []string{"192.168.1.9:7420", "10.0.0.1:7420", "[2001:db8::1]:7420"}},
		{"::ffff:192.168.1.9", "", []string{"192.168.1.9:7420", "10.0.0.1:7420", "[2001:db8::1]:7420"}},
		{"192.168.1.9", "a gateway", []string{"10.0.0.1:7420", "[2001:db8::1]:7420", "192.168.1.9:7420"}}, // its address, not this host's
		{"203.0.113.1", "", []string{"10.0.0.1:7420", "[2001:db8::1]:7420", "192.168.1.9:7420"}},          // of a router, say
	} {
		if addrs, next := relayReported(&link.HelloRelay{Addrs: good, Next: c.next}, c.seen); !slices.Equal(addrs, c.want) || next != c.next {
			t.Errorf("%+v: %q", c, addrs)
		}
	}
	many := make([]string, 0, 3000)
	for i := range cap(many) {
		many = append(many, fmt.Sprintf("10.1.%d.%d:7420", i/200, i%200+1))
	}
	if addrs, _ := relayReported(&link.HelloRelay{Addrs: many}, "10.1.0.8"); len(addrs) != relayAddrs || addrs[0] != "10.1.0.8:7420" {
		t.Errorf("of many: %q", addrs)
	}
}

// An agent that says it is behind itself has not said behind whom.
func TestReported_BehindItself(t *testing.T) {
	for next, want := range map[string]string{"me": "", "other": "other"} {
		l := &AgentLink{agent: authz.Agent{AgentID: "me"}, relay: &link.HelloRelay{Next: next}}
		if _, got := l.reported(""); got != want || l.way().Through != want {
			t.Errorf("next %q is %q, and %q in the past; want %q", next, got, l.way().Through, want)
		}
	}
}

// Of many hosts an agent is told of those near it, those in use and some more.
func TestRelayHostsFor_Many(t *testing.T) {
	p := &storage.RelayProject{}
	for i := range 3000 {
		p.Hosts = append(p.Hosts, storage.RelayHost{
			AgentID: fmt.Sprintf("h%04d", i), Addrs: []string{fmt.Sprintf("10.0.%d.%d:7420", i/200, i%200+1)}, Next: "h2999",
		})
	}
	self := p.Hosts[0]
	got := relayHostsFor(p, self.AgentID, self.Addrs)
	near, gateway := 0, false
	for _, h := range got.GetHosts() {
		if h.GetAgentId() < "h0200" {
			near++
		}
		gateway = gateway || h.GetAgentId() == "h2999"
		if h.GetAgentId() == self.AgentID {
			t.Error("told of itself")
		}
	}
	if len(got.GetHosts()) != relayMost || near != relayNear || !gateway {
		t.Errorf("%d hosts, %d near, gateway %v", len(got.GetHosts()), near, gateway)
	}
	if n := len(relayHostsFor(p, "h2999", nil).GetHosts()); n != relayMost {
		t.Errorf("%d hosts without addresses", n)
	}
}

// What an agent says of its way is kept with the session of the link.
func TestLinkKeepsItsWay(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	f.svc = New(Deps{DB: f.db, Links: newLinks(), Settings: settings.New(f.db, nil)})
	linkedAs(t, f.svc, "ag-db-a", &link.HelloRelay{Next: "ag-web-a", Why: link.LeftSilent, QuietMS: 7000})
	linkedAs(t, f.svc, "ag-web-a", &link.HelloRelay{Why: "made up", Better: &link.Better{WasRTTMS: 240, RTTMS: -1, WasLoad: 1 << 40, Load: 3}})
	row := func(agent string) (via, why string, rtt *int64) {
		err := f.db.QueryRow(`SELECT COALESCE(v.agent_id, ''), s.why, s.rtt_ms FROM sessions s
			JOIN hosts h ON h.id = s.host_id LEFT JOIN hosts v ON v.id = s.via_host_id
			WHERE h.agent_id = ? AND s.disconnected_at IS NULL`, agent).Scan(&via, &why, &rtt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		return via, why, rtt
	}
	for begin := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		_, _, a := row("ag-db-a")
		if _, _, b := row("ag-web-a"); a != nil && b != nil {
			break
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("no round trip is stored")
		}
	}
	if via, why, _ := row("ag-db-a"); via != "ag-web-a" || why != link.LeftSilent {
		t.Errorf("db is through %q as %q", via, why)
	}
	if via, why, _ := row("ag-web-a"); via != "" || why != "" {
		t.Errorf("web is through %q as %q", via, why)
	}
	// Numbers that cannot be are not stored as they are.
	var b storage.BetterWay
	if err := f.db.QueryRow(`SELECT was_rtt_ms, new_rtt_ms, was_load, new_load FROM sessions WHERE was_rtt_ms IS NOT NULL`).Scan(&b.WasRTTMS, &b.RTTMS, &b.WasLoad, &b.Load); err != nil {
		t.Fatal(err)
	}
	if want := (storage.BetterWay{WasRTTMS: 240, WasLoad: mostLoad, Load: 3}); b != want {
		t.Errorf("got %+v, want %+v", b, want)
	}
}
