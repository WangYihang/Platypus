package access

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/utils/config"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// tunnelScene is a tunnel with a connection that never pauses. The agent,
// the tunnel and whoever ends it may each be at another replica.
type tunnelScene struct {
	agentAt, tunnelAt, changeAt *agentServer

	agent   *link.Session
	root    string        // the session of an administrator
	member  string        // the credential the tunnel was opened with
	tunnel  string        // its id
	cut     chan struct{} // the target's end of the connection was cut
	closed  chan websocket.CloseError
	refused func() (int, string) // opens another one
}

func (s *tunnelScene) do(t *testing.T, method, path, token, body string) {
	t.Helper()
	if w := s.changeAt.do(method, path, token, body); w.Code >= 300 {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
}

// checkTunnelsEvery sets how often the tunnels of a test are checked.
func checkTunnelsEvery(t *testing.T, d time.Duration) {
	before := operations.TunnelCheckInterval
	operations.TunnelCheckInterval = d
	t.Cleanup(func() { operations.TunnelCheckInterval = before })
}

// Each way to lose a tunnel, with bytes flowing: both ends are cut at once,
// without the periodic check.
func TestTunnelEndsAtOnce(t *testing.T) {
	checkTunnelsEvery(t, time.Hour)
	project := func(s *tunnelScene) string { return "/api/v1/projects/" + s.agentAt.here.id }
	host := func(s *tunnelScene) string { return project(s) + "/hosts/" + s.agentAt.here.host.ID }
	for _, c := range []struct {
		name   string
		token  bool // opened with an access token
		change func(t *testing.T, s *tunnelScene)
		code   websocket.StatusCode // 0: any, as the agent's link ends as well
		reason string
	}{
		{"ended by an admin", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodDelete, project(s)+"/tunnels/"+s.tunnel, s.root, "")
		}, 4004, "ended"},
		{"signed out", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPost, "/api/v1/auth/logout", s.member, "")
		}, 4004, "access_ended"},
		{"token revoked", true, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodDelete, "/api/v1/account/pat/"+tokenIDOf(t, s.member), s.changeAt.sessionOf(t, "u-member"), "")
		}, 4004, "access_ended"},
		{"token limited to another project", true, func(t *testing.T, s *tunnelScene) {
			must(t, s.changeAt.db.Projects().AddMember(t.Context(), s.agentAt.there.id, "u-member", "viewer"))
			s.do(t, http.MethodPut, "/api/v1/account/pat/"+tokenIDOf(t, s.member), s.changeAt.sessionOf(t, "u-member"),
				`{"version":1,"kind":"token","name":"n","projects":["there"],"permissions":["projects:read"]}`)
		}, 4004, "access_ended"},
		{"new secret, the old one ends at once", true, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPost, "/api/v1/account/pat/"+tokenIDOf(t, s.member)+"/secret", s.changeAt.sessionOf(t, "u-member"),
				`{"old_secret_seconds":0}`)
		}, 4004, "access_ended"},
		{"old secret ended", true, func(t *testing.T, s *tunnelScene) {
			path, session := "/api/v1/account/pat/"+tokenIDOf(t, s.member), s.changeAt.sessionOf(t, "u-member")
			s.do(t, http.MethodPost, path+"/secret", session, "")
			select {
			case <-s.closed:
				t.Error("closed while the old secret works")
			case <-time.After(time.Second):
			}
			s.do(t, http.MethodDelete, path+"/old_secret", session, "")
		}, 4004, "access_ended"},
		{"token limited to another address", true, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPut, "/api/v1/account/pat/"+tokenIDOf(t, s.member), s.changeAt.sessionOf(t, "u-member"),
				`{"version":1,"kind":"token","name":"n","projects":"all","permissions":["tunnels:open"],"addresses":["203.0.113.0/24"]}`)
		}, 4004, "access_ended"},
		{"password set by an admin", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPatch, "/api/v1/users/u-member", s.root, `{"password":"another-Passw0rd-9"}`)
		}, 4004, "access_ended"},
		{"user deleted", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodDelete, "/api/v1/users/u-member", s.root, "")
		}, 4004, "ended"},
		{"role without the permission", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPatch, "/api/v1/admin/roles/forwarder", s.root, `{"permissions":["projects:read","hosts:read"]}`)
		}, 4004, "access_ended"},
		{"another role in the project", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPost, project(s)+"/members", s.root, `{"user_id":"u-member","role":"viewer"}`)
		}, 4004, "access_ended"},
		{"removed from the project", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodDelete, project(s)+"/members/u-member", s.root, "")
		}, 4004, "access_ended"},
		{"second factor required", false, func(t *testing.T, s *tunnelScene) {
			s.changeAt.giveSecondFactor(t, s.changeAt.root.ID)
			s.do(t, http.MethodPut, "/api/v1/admin/settings/auth.require_second_factor", s.root, `{"value":"everybody"}`)
		}, 4004, "access_ended"},
		{"administrator without a second factor", false, func(t *testing.T, s *tunnelScene) {
			key := s.changeAt.giveSecondFactor(t, s.changeAt.root.ID)
			s.changeAt.requireSecondFactor(t, "administrators")
			s.do(t, http.MethodPatch, "/api/v1/users/u-member", s.root, `{"role":"admin",`+proof(accountPassword, codeOf(t, key, 0))+`}`)
		}, 4004, "access_ended"},
		{"second factor removed by an admin", false, func(t *testing.T, s *tunnelScene) {
			s.changeAt.giveSecondFactor(t, "u-member")
			s.do(t, http.MethodPost, "/api/v1/users/u-member/second-factor/remove", s.root, "{}")
		}, 4004, "access_ended"},
		{"turned off in the project", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPut, project(s)+"/tunnel_policy", s.root, `{"enabled":false,"targets":[]}`)
		}, 4004, "turned_off"},
		{"turned off on the server", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPut, "/api/v1/admin/settings/tunnels.enabled", s.root, `{"value":false}`)
		}, 4004, "turned_off"},
		{"project deleted", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodDelete, project(s), s.root, "")
		}, 0, ""},
		{"host rejected", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodPost, host(s)+"/reject", s.root, `{}`)
		}, 4003, "link_lost"},
		{"host archived", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodDelete, host(s), s.root, "")
		}, 4003, "link_lost"},
		{"certificate revoked", false, func(t *testing.T, s *tunnelScene) {
			s.do(t, http.MethodDelete, project(s)+"/certs/"+lastSerial(t, s.agentAt), s.root, "")
		}, 4003, "link_lost"},
		{"agent connects again", false, func(t *testing.T, s *tunnelScene) {
			_ = s.changeAt.connect(t, s.agentAt.here)
		}, 4002, "agent_reconnected"},
	} {
		t.Run(c.name, func(t *testing.T) {
			onBoth(t, func(t *testing.T, s *tunnelScene) {
				s.open(t, c.token)
				start := time.Now()
				c.change(t, s)
				end := within(t, "the tunnel", s.closed)
				within(t, "the connection to the target", s.cut)
				if d := time.Since(start); d > 5*time.Second {
					t.Errorf("after %s", d)
				} else {
					t.Logf("after %s", d.Round(time.Millisecond))
				}
				if c.code != 0 && (end.Code != c.code || end.Reason != c.reason) {
					t.Errorf("closed with %d %q, want %d %q", end.Code, end.Reason, c.code, c.reason)
				}
			})
		})
	}
}

// Nothing of this ends the tunnel, nor do several of its checks.
func TestTunnelStaysOpen(t *testing.T) {
	checkTunnelsEvery(t, time.Second)
	onBoth(t, func(t *testing.T, s *tunnelScene) {
		s.open(t, false)
		s.changeAt.session(t, "somebody", "viewer", s.agentAt.here.id, "operator")
		s.do(t, http.MethodDelete, "/api/v1/projects/"+s.agentAt.here.id+"/members/u-somebody", s.root, "")
		s.do(t, http.MethodPut, "/api/v1/admin/settings/tunnels.max_per_user", s.root, `{"value":1}`)
		s.changeAt.giveSecondFactor(t, "u-member")
		s.changeAt.giveSecondFactor(t, s.changeAt.root.ID)
		s.do(t, http.MethodPut, "/api/v1/admin/settings/auth.require_second_factor", s.root, `{"value":"everybody"}`)
		select {
		case <-s.cut:
			t.Error("the connection was cut")
		case e := <-s.closed:
			t.Errorf("the tunnel was closed: %v", e)
		case <-time.After(5 * time.Second):
		}
		if code, body := s.refused(); code != http.StatusConflict || !strings.Contains(body, "a user may have") {
			t.Errorf("one more than the limit: %d %s", code, body)
		}
	})
}

// patience is for a busy machine: whoever waits goes on as soon as it is there.
const patience = 40 * time.Second

func within[T any](t *testing.T, what string, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(patience):
		t.Fatalf("%s is still open", what)
		panic("unreachable")
	}
}

func tokenIDOf(t *testing.T, token string) string {
	t.Helper()
	id, _, err := optoken.Parse(token, optoken.PATPrefix)
	must(t, err)
	return id
}

func lastSerial(t *testing.T, s *agentServer) string {
	t.Helper()
	var serial int64
	must(t, s.db.QueryRow(`SELECT MAX(serial) FROM issued_certs WHERE project_id = ?`, s.here.id).Scan(&serial))
	return fmt.Sprint(serial)
}

// onBoth runs test with everything on one server, and with the agent at one
// replica, the tunnel at the second and the change at the first or, for the
// agent's own replica to learn of it too, a third.
func onBoth(t *testing.T, test func(t *testing.T, s *tunnelScene)) {
	t.Helper()
	t.Run("one server", func(t *testing.T) {
		s := newAgentServer(t)
		test(t, &tunnelScene{agentAt: s, tunnelAt: s, changeAt: s})
	})
	t.Run("three replicas", func(t *testing.T) {
		if testing.Short() {
			t.Skip("starts three servers")
		}
		if !pgtest.Enabled() {
			t.Skip("needs PostgreSQL: the other run of this package has it")
		}
		url, dir := pgtest.NewDatabase(t, ""), t.TempDir()
		replica := func(id string) (*storage.DB, *config.Options) {
			db, err := storage.OpenURL(url)
			must(t, err)
			t.Cleanup(func() { _ = db.Close() })
			l, err := net.Listen("tcp", "127.0.0.1:0")
			must(t, err)
			_ = l.Close()
			return db, &config.Options{
				DatabaseURL: url, Cluster: true, ReplicaID: id, ReplicaListen: l.Addr().String(), ReplicaAdvertise: l.Addr().String(),
				ReplicaSecret: strings.Repeat("tunnel-test-", 4),
			}
		}
		db, cfg := replica("a")
		first := newAccessServerOn(t, db, dir, cfg)
		more := func(id string) *agentServer {
			db, cfg := replica(id)
			s := *first
			s.db = db
			s.run(t, dir, cfg)
			return s.listen(t)
		}
		test(t, &tunnelScene{agentAt: first.listen(t), tunnelAt: more("b"), changeAt: more("c")})
	})
}

// open connects the agent, turns port forwarding on, and opens a tunnel with
// one connection on which both ends send all the time.
func (s *tunnelScene) open(t *testing.T, withToken bool) {
	t.Helper()
	a := s.agentAt
	target, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = target.Close() })
	s.cut, s.closed = make(chan struct{}), make(chan websocket.CloseError, 1)
	go func() {
		conn, err := target.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		// It is cut for the one of the two that is told first.
		cut := sync.OnceFunc(func() { close(s.cut) })
		go func() {
			if _, err := io.Copy(conn, zeros{}); err != nil {
				cut()
			}
		}()
		if _, err := io.Copy(io.Discard, conn); err != nil {
			cut()
		}
		<-s.cut
	}()

	s.agent = a.connect(t, a.here)
	connector := forward.NewConnector()
	go serve(s.agent, func(h *v2pb.StreamHeader, st io.ReadWriteCloser) {
		if h.Type == v2pb.StreamType_STREAM_TYPE_TCP_CONNECT {
			_ = connector.Serve(context.Background(), st, h.Metadata)
		}
	})
	must(t, a.db.Hosts().SetAgentSupport(t.Context(), a.here.host.AgentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeatureTCPConnect}}))

	s.root = a.sessionOf(t, a.root.ID)
	must(t, a.db.Projects().AddMember(t.Context(), a.here.id, a.root.ID, "admin")) // a project keeps an admin
	a.role(t, "forwarder", "projects:read", "hosts:read", "tunnels:open")
	s.member = a.session(t, "member", "viewer", a.here.id, "forwarder")
	if withToken {
		s.member = a.token(t, "u-member", "tunnels:open")
	}
	s.do(t, http.MethodPut, "/api/v1/admin/settings/tunnels.enabled", s.root, `{"value":true}`)
	port := target.Addr().(*net.TCPAddr).Port
	s.do(t, http.MethodPut, "/api/v1/projects/"+a.here.id+"/tunnel_policy", s.root, fmt.Sprintf(`{"enabled":true,"targets":["host:%d"]}`, port))

	s.refused = func() (int, string) {
		w := s.tunnelAt.do(http.MethodPost, "/api/v1/projects/"+a.here.id+"/tunnels", s.member, `{"host":"`+a.here.host.ID+`","mode":"ports"}`)
		return w.Code, w.Body.String()
	}
	var opened struct{ ID, Code string }
	for range 100 { // the link needs a moment to be known everywhere
		code, body := s.refused()
		if code == http.StatusCreated {
			must(t, json.Unmarshal([]byte(body), &opened))
			break
		}
		if code != http.StatusServiceUnavailable && code != http.StatusNotFound && code != http.StatusConflict {
			t.Fatalf("open: %d %s", code, body)
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.tunnel = opened.ID
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(s.tunnelAt.srv.URL, "http")+"/api/v1/tunnels/"+opened.ID+"/ws?bind=127.0.0.1:5432", &websocket.DialOptions{ //nolint:bodyclose // closed with ws
		HTTPHeader: http.Header{"Authorization": {"Bearer " + opened.Code}}, HTTPClient: &http.Client{Transport: &http.Transport{}},
	})
	must(t, err)
	t.Cleanup(func() { _ = ws.CloseNow() })
	sess, err := link.NewClientSession(&closeReader{Conn: websocket.NetConn(context.Background(), ws, websocket.MessageBinary), closed: s.closed, failed: make(chan struct{})})
	must(t, err)
	conn, _, err := forward.Open(t.Context(), sess, "127.0.0.1", uint16(port), forward.Grant{}, "")
	must(t, err)
	go func() { _, _ = io.Copy(struct{ io.Writer }{conn}, zeros{}) }()
	_, err = io.CopyN(io.Discard, struct{ io.Reader }{conn}, 1<<20)
	must(t, err)
	go func() { _, _ = io.Copy(io.Discard, struct{ io.Reader }{conn}) }()
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }

// closeReader is a WebSocket that notes how its server closed it.
type closeReader struct {
	net.Conn
	closed chan websocket.CloseError
	once   sync.Once
	failed chan struct{} // closed once nothing more is read
}

// Write that fails waits for the reason, as the CLI does.
func (c *closeReader) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if err != nil {
		<-c.failed
	}
	return n, err
}

func (c *closeReader) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	var e websocket.CloseError
	switch {
	case errors.As(err, &e):
	case err != nil:
		e.Reason = err.Error()
	default:
		return n, nil
	}
	c.once.Do(func() {
		c.closed <- e
		close(c.failed)
	})
	return n, err
}
