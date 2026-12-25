package ways

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/join"
	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// joining runs a new host with key until it has joined or has failed rounds
// times. It reaches the server only if direct.
func (l *lab) joining(root string, key *joinkey.Key, direct bool, rounds int) error {
	ctx, cancel := context.WithTimeout(l.t.Context(), 20*time.Second)
	defer cancel()
	failed := 0
	return join.Run(ctx, join.Options{
		Key: key, Enroll: agent.BootstrapV2Options{IdentityDir: root, Hostname: "new"}, Log: slog.Default(),
		Keep: func(server, through string) error {
			if err := os.WriteFile(filepath.Join(root, "server"), []byte(server), 0o600); err != nil {
				return err
			}
			return Prepare(root, through)
		},
		Look: func(context.Context, []byte) ([]string, error) { return nil, nil },
		Dial: func(ctx context.Context, addr string) (net.Conn, error) {
			if addr == l.addr && !direct {
				return nil, errors.New("not reached")
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
		Pause: func(context.Context, time.Duration) {
			if failed++; failed == rounds {
				cancel()
			}
		},
	})
}

func TestJoin(t *testing.T) {
	l := newLab(t)
	yes := new(atomic.Bool)
	yes.Store(true)
	portG, portA := freePort(t), freePort(t)
	at := func(port int) string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) }
	hosts := []*v2pb.RelayHost{{AgentId: "g", Addrs: []string{at(portG)}}, {AgentId: "a", Addrs: []string{at(portA)}}}
	l.list = &v2pb.RelayHosts{On: true, Carry: true, Hosts: hosts}
	key := &joinkey.Key{ServerKey: link.EncodeServerKey(l.key.Public), Token: "plt_id.SECRET", Addrs: []string{at(portA)}}

	l.start("g", portG, yes)
	l.start("a", portA, new(atomic.Bool)) // only through g, which it does not know
	until(t, "g is linked", func() bool { _, ok := l.next("g"); return ok })
	// a finds g as the other hosts do: by the list of a time before.
	b := l.startIn(prepared(t, l, "b", at(portG)), "b", freePort(t), new(atomic.Bool), "")
	until(t, "b goes through g", func() bool { by, ok := l.next("b"); return ok && by == "g" })
	portB := b.o.Port
	key.Addrs = []string{at(freePort(t)), at(portB)}

	root := t.TempDir()
	if err := l.joining(root, key, false, 2); !errors.Is(err, context.Canceled) || agent.HasPersistedIdentity(root) {
		t.Fatalf("joined although no host was told of the key: %v", err)
	}
	l.tell(&v2pb.RelayHosts{On: true, Carry: true, Hosts: hosts, Doors: []*v2pb.RelayDoor{{Door: key.Door(), SecondsLeft: 3600}}})

	// Through b and g, over two hosts; the first try gets no answer.
	l.lose.Store(1)
	if err := l.joining(root, key, false, 20); err != nil {
		t.Fatal(err)
	}
	if n := len(l.asked()); n != 2 || l.asked()[0].csr != l.asked()[1].csr {
		t.Errorf("the server was asked %d times, not twice with one request", n)
	}
	if b, err := os.ReadFile(filepath.Join(root, "server")); err != nil || string(b) != "platypus.test:9443" {
		t.Errorf("server = %q, %v", b, err)
	}
	id, err := agent.LoadActiveIdentity(root)
	if err != nil || !id.PinsServerKey(key.ServerKey) || string(id.TLSCAPEM) != string(l.caPEM) {
		t.Fatalf("identity: %+v, %v", id, err)
	}
	l.startIn(root, "new", freePort(t), new(atomic.Bool), "")
	until(t, "the new host is linked through b", func() bool { by, ok := l.next("new"); return ok && by != "" })

	// Straight to the server, whose certificate nobody signed for this host.
	direct := *key
	direct.Server, direct.Addrs = l.addr, nil
	root = t.TempDir()
	if err := l.joining(root, &direct, true, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, stateFile)); !os.IsNotExist(err) {
		t.Errorf("a host to go first: %v", err)
	}

	// Through a host that runs since before the server moved. The address that
	// it started with leads nowhere now.
	moved := freePort(t)
	l.before = at(freePort(t))
	l.start("m", moved, yes)
	l.before = ""
	until(t, "m is linked", func() bool { _, ok := l.next("m"); return ok })
	key.Addrs = []string{at(moved)}
	if err := l.joining(t.TempDir(), key, false, 20); err != nil {
		t.Errorf("through a host that knew the server by another address: %v", err)
	}

	// A no of the server is not the end.
	l.refuse.Store(2)
	if err := l.joining(t.TempDir(), &direct, true, 5); err != nil {
		t.Errorf("after two refusals: %v", err)
	}
	// Another server with this address gets nothing, and is not believed.
	other, _ := link.GenerateStaticKey()
	wrong := direct
	wrong.ServerKey = link.EncodeServerKey(other.Public)
	before := len(l.asked())
	if err := l.joining(t.TempDir(), &wrong, true, 1); !errors.Is(err, context.Canceled) || len(l.asked()) != before {
		t.Errorf("another server: %v", err)
	}
}

// prepared is an enrolled agent that knows the host at first.
func prepared(t *testing.T, l *lab, name, first string) string {
	t.Helper()
	root := l.enrolled(name)
	if err := Prepare(root, first); err != nil {
		t.Fatal(err)
	}
	return root
}

// joinRequest is what the lab's server read of a request with a join key.
type joinRequest struct{ csr string }

func (l *lab) asked() []joinRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.requests
}

// joinAnswer is the lab's server for join keys. It tells whether to go on.
func (l *lab) joinAnswer(w http.ResponseWriter, req *v2pb.EnrollRequest, resp *v2pb.EnrollResponse) bool {
	if !strings.HasPrefix(req.GetPat(), "plt_") {
		return true
	}
	l.mu.Lock()
	l.requests = append(l.requests, joinRequest{string(req.GetCsrPem())})
	l.mu.Unlock()
	if l.lose.Add(-1) >= 0 {
		http.Error(w, "lost", http.StatusBadGateway)
		return false
	}
	if l.refuse.Add(-1) >= 0 {
		http.Error(w, "the join key was revoked", http.StatusUnauthorized)
		return false
	}
	proto.Merge(resp, &v2pb.EnrollResponse{ServerEndpoint: "platypus.test:9443", TlsCaPem: string(l.caPEM)})
	return true
}
