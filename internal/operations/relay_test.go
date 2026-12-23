package operations

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// linkedAs runs the link of an agent of project A, and returns the lists it
// is sent.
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
		case last = <-lists:
			if ok(last) {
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

	if _, err := set("admin", &no); err != nil {
		t.Fatal(err)
	}
	awaitList(t, web, "that it is off again", func(h *v2pb.RelayHosts) bool { return !h.GetOn() })
}

// A database that does not answer switches nothing off.
func TestRelayHosts_Error(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	f.svc = New(Deps{DB: f.db, Settings: settings.New(f.db, nil)})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.svc.relayProject(ctx, "A"); err == nil {
		t.Error("no error")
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
	for _, id := range []string{"ag-web-a", "ag-db-a"} {
		if err := f.db.Relay().SetReported(ctx, id, []string{"10.0.0.1:7420"}, ""); err != nil {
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

func TestRelayReported(t *testing.T) {
	addrs, _ := relayReported(&link.HelloRelay{Addrs: []string{
		"10.0.0.1:7420", "10.0.0.1:7420", "[::ffff:10.0.0.1]:7420", "[2001:db8::1]:7420", // two of them
		"10.0.0.1:22", "127.0.0.1:7420", "0.0.0.0:7420", "224.0.0.1:7420", "169.254.1.1:7420", "[fe80::1%eth0]:7420", "host:7420", "",
	}})
	if want := []string{"10.0.0.1:7420", "[2001:db8::1]:7420"}; !slices.Equal(addrs, want) {
		t.Errorf("%q", addrs)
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
