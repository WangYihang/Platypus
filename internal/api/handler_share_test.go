package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// page is a WebSocket of somebody in a shared terminal.
type page struct {
	t  *testing.T
	ws *websocket.Conn
}

// shared is an open terminal on a shell that echoes, with its owner's page.
type shared struct {
	*agentRouteFixture
	srv   *httptest.Server
	term  page
	owner page
	id    string
}

func dialPage(t *testing.T, srv *httptest.Server, token, path string) (page, *http.Response) {
	t.Helper()
	ws, resp, err := websocket.Dial(t.Context(), strings.Replace(srv.URL, "http", "ws", 1)+path, &websocket.DialOptions{ //nolint:bodyclose // closed with ws
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		if resp == nil {
			t.Fatal(err)
		}
		return page{}, resp
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return page{t, ws}, resp
}

func (p page) send(typ websocket.MessageType, s string) {
	p.t.Helper()
	if err := p.ws.Write(p.t.Context(), typ, []byte(s)); err != nil {
		p.t.Fatal(err)
	}
}

// until reads to the message that has all of want, and returns it.
func (p page) until(want ...string) string {
	p.t.Helper()
	return p.untilWithout("\x00never", want...)
}

// untilWithout fails if a message before that one has not.
func (p page) untilWithout(not string, want ...string) string {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), 10*time.Second)
	defer cancel()
	var seen []string
	for {
		_, b, err := p.ws.Read(ctx)
		if err != nil {
			p.t.Fatalf("no %q: %v, after %q", want, err, seen)
		}
		if !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(string(b), w) }) {
			return string(b)
		}
		if strings.Contains(string(b), not) {
			p.t.Errorf("%q before %q", b, want)
		}
		seen = append(seen, string(b))
	}
}

func (p page) wantClosed(code websocket.StatusCode, reason string) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), 10*time.Second)
	defer cancel()
	for {
		_, _, err := p.ws.Read(ctx)
		if ce, ok := errors.AsType[websocket.CloseError](err); ok {
			if ce.Code != code || ce.Reason != reason {
				p.t.Errorf("closed with %v, want %d %s", ce, code, reason)
			}
			return
		}
		if err != nil {
			p.t.Fatal(err)
		}
	}
}

// echoShell registers a link whose shells echo what they get.
func echoShell(t *testing.T, links *core.AgentLinkService, agentID string) {
	t.Helper()
	a, b := net.Pipe()
	peers := make(chan *link.Session, 1)
	go func() {
		s, _ := link.NewServerSession(a)
		peers <- s
	}()
	sess, err := link.NewClientSession(b)
	if err != nil {
		t.Fatal(err)
	}
	peer := <-peers
	t.Cleanup(func() { _ = sess.Close(); _ = peer.Close() })
	links.Register(agentID, sess)
	go func() {
		for {
			_, st, err := peer.Accept()
			if err != nil {
				return
			}
			go func(st io.ReadWriteCloser) {
				_ = link.WriteFrame(st, &v2pb.ProcessOpenResponse{Pid: 1})
				for {
					var f v2pb.ProcessFrame
					if link.ReadFrame(st, &f) != nil {
						return
					}
					if in := f.GetStdin(); len(in) > 0 {
						_ = link.WriteFrame(st, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: in}})
					}
				}
			}(st)
		}
	}()
}

func openShared(t *testing.T) *shared {
	t.Helper()
	return openSharedOn(t, nil)
}

// openSharedOn is openShared on a server that dr stops.
func openSharedOn(t *testing.T, dr *drain.State) *shared {
	t.Helper()
	gin.SetMode(gin.TestMode)
	f := newAgentRouteFixture(t, "agent-shared")
	f.RBAC.accessRecheck = 10 * time.Millisecond
	f.DB.ReplicaID = "r1"
	links, hub, r := core.NewAgentLinkService(), share.NewHub(), gin.New()
	echoShell(t, links, f.AgentID)
	var open sync.WaitGroup // the server does not wait for WebSockets
	r.Use(func(c *gin.Context) {
		open.Add(1)
		defer open.Done()
		c.Next()
	})
	RegisterV2TerminalRoute(r, links, f.RBAC, recording.New(f.DB, t.TempDir(), true), hub)
	RegisterV1ShareRoutes(r, f.RBAC, hub, nil, FileArchiveDeps{})
	s := &shared{agentRouteFixture: f, srv: httptest.NewServer(dr.Handler(r))}
	t.Cleanup(func() {
		s.srv.Close()
		open.Wait()
	})
	s.term, _ = dialPage(t, s.srv, f.Token, f.URL("/terminal/ws?keep=true&page=first"))
	s.term.send(websocket.MessageBinary, `1{"columns":80,"rows":24}`)
	var m shareMessage
	if err := json.Unmarshal([]byte(s.term.until(`7{"id"`)[1:]), &m); err != nil {
		t.Fatal(err)
	}
	s.id = m.ID
	shell := hub.Get(s.id).Stream.(*hostShell)
	t.Cleanup(func() {
		_ = s.term.ws.CloseNow()
		shell.endWith(errClosedByUser)
		<-shell.over
		shell.note() // after those that run
	})
	s.owner, _ = dialPage(t, s.srv, f.Token, s.path(ownerPage))
	s.owner.until(`"shared":false`)
	s.term.send(websocket.MessageBinary, "0the screen")
	s.term.until("the screen")
	return s
}

const ownerPage = "owner"

func (s *shared) path(rest string) string {
	if rest == ownerPage {
		return "/api/v1/shared/" + s.id + "/owner/ws"
	}
	return "/api/v1/projects/" + s.ProjectID + "/shared/" + s.id + rest
}

// user returns the token of a new user with this role in the project.
func (s *shared) user(t *testing.T, name, role string) string {
	t.Helper()
	u := seedUserForAPITest(t, s.DB, name, user.RoleViewer)
	if err := s.DB.Projects().AddMember(t.Context(), s.ProjectID, u.ID, user.Role(role)); err != nil {
		t.Fatal(err)
	}
	return mintSessionForTest(t, s.DB, u)
}

// A guest gets the screen and what follows, types only while the owner lets
// them, and leaves with the end of the sharing.
func TestSharedTerminal(t *testing.T) {
	s := openShared(t)
	lina := s.user(t, "lina", "operator")
	if _, resp := dialPage(t, s.srv, lina, s.path("/ws")); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("not shared yet: %d", resp.StatusCode)
	}
	s.owner.send(websocket.MessageText, `{"type":"share"}`)
	s.owner.until(`"shared":true`)

	g, _ := dialPage(t, s.srv, lina, s.path("/ws"))
	g.until(`"about"`, `"owner":"agent-route-admin"`, `"host":"host-agent-shared"`)
	g.until("the screen")
	s.term.send(websocket.MessageBinary, "0uptime")
	g.until("uptime")

	g.send(websocket.MessageBinary, "forbidden")
	g.send(websocket.MessageText, `{"type":"ask"}`)
	s.owner.until(`"name":"lina","asks":true`)
	s.owner.send(websocket.MessageText, `{"type":"allow","guest":1}`)
	g.until(`"typing":"lina"`, `"you":"types"`)
	g.send(websocket.MessageBinary, "allowed")
	g.untilWithout("forbidden", "allowed")
	s.owner.send(websocket.MessageText, `{"type":"take_back"}`)
	g.until(`"you":"looks"`, `"last":"taken_back"`)

	s.owner.send(websocket.MessageText, `{"type":"unshare"}`)
	g.wantClosed(shareEndedCloseCode, share.Unshared)
}

// Who may look on, uninvited or not, and end it.
func TestSharedTerminal_Permissions(t *testing.T) {
	s := openShared(t)
	for slug, perms := range map[string][]string{
		"no-recordings": {"projects:read", "hosts:read", "hosts:exec"}, "no-hosts": {"projects:read", "recordings:read"}, "looks": {"projects:read", "hosts:read", "recordings:read"},
	} {
		if err := s.DB.Roles().Create(t.Context(), &storage.Role{Slug: slug, Name: slug, IsProject: true, CreatedAt: time.Now()}, perms); err != nil {
			t.Fatal(err)
		}
	}
	looks, admin := s.user(t, "looks", "looks"), s.user(t, "zhaomin", "admin")
	for _, c := range []struct {
		who, token, path string
		want             int
	}{
		{"without recordings:read", s.user(t, "a", "no-recordings"), "/ws", http.StatusForbidden},
		{"without hosts:read", s.user(t, "b", "no-hosts"), "/ws", http.StatusForbidden},
		{"uninvited without projects:settings", looks, "/ws?uninvited=true", http.StatusForbidden},
		{"an admin, invited", admin, "/ws", http.StatusNotFound},
		{"an admin on the owner's page", admin, ownerPage, http.StatusNotFound},
		{"another sign-in of the owner", s.again(t), ownerPage, http.StatusNotFound},
	} {
		if _, resp := dialPage(t, s.srv, c.token, s.path(c.path)); resp.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.who, resp.StatusCode, c.want)
		}
	}
}

// again returns another session of the owner.
func (s *shared) again(t *testing.T) string {
	t.Helper()
	return s.signIn(t, optoken.UserSessionPrefix)
}

func (s *shared) signIn(t *testing.T, prefix string) string {
	t.Helper()
	u, err := s.DB.Users().GetByID(t.Context(), "u-agent-route-admin")
	if err != nil {
		t.Fatal(err)
	}
	return mintSessionOf(t, s.DB, u, prefix)
}

// An admin looks on uninvited only while the owner's page shows it, and ends
// the terminal with their name.
func TestSharedTerminal_Admin(t *testing.T) {
	s := openShared(t)
	admin := s.user(t, "zhaomin", "admin")
	g, _ := dialPage(t, s.srv, admin, s.path("/ws?uninvited=true"))
	g.until("the screen")
	s.owner.until(`"name":"zhaomin","uninvited":true`)
	_ = s.owner.ws.CloseNow()
	g.wantClosed(shareEndedCloseCode, share.Unseen)
	if _, resp := dialPage(t, s.srv, admin, s.path("/ws?uninvited=true")); resp.StatusCode != http.StatusConflict {
		t.Errorf("unseen: %d", resp.StatusCode)
	}

	end := func(token string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, s.srv.URL+s.path(""), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := end(s.user(t, "lina", "operator")); code != http.StatusForbidden {
		t.Errorf("an operator ends it: %d", code)
	}
	if code := end(admin); code != http.StatusNoContent {
		t.Errorf("an admin ends it: %d", code)
	}
	s.term.wantClosed(accessEndedCloseCode, "ended_by:zhaomin")
}

// Who types loses that with the right to run commands, and stays to look on;
// who may not see the recordings any more leaves.
func TestSharedTerminal_AccessEnds(t *testing.T) {
	s := openShared(t)
	lina := s.user(t, "lina", "operator")
	s.owner.send(websocket.MessageText, `{"type":"share"}`)
	s.owner.until(`"shared":true`)
	g, _ := dialPage(t, s.srv, lina, s.path("/ws"))
	g.send(websocket.MessageText, `{"type":"ask"}`)
	s.owner.until(`"asks":true`)
	s.owner.send(websocket.MessageText, `{"type":"allow","guest":1}`)
	g.until(`"you":"types"`)
	role := func(r string) {
		if err := s.DB.Projects().AddMember(t.Context(), s.ProjectID, "u-lina", user.Role(r)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DB.Roles().Create(t.Context(), &storage.Role{Slug: "looks", Name: "looks", IsProject: true, CreatedAt: time.Now()}, []string{"projects:read", "hosts:read", "recordings:read"}); err != nil {
		t.Fatal(err)
	}
	role("looks")
	g.until(`"you":"looks"`, `"last":"no_access"`)
	if err := s.DB.Projects().RemoveMember(t.Context(), s.ProjectID, "u-lina"); err != nil {
		t.Fatal(err)
	}
	g.wantClosed(accessEndedCloseCode, "access_ended")
}

// Whose role names a user of the host types only into a shell of that user, and
// no longer once the role names another.
func TestSharedTerminal_HostUser(t *testing.T) {
	s := openShared(t)
	li := s.user(t, "li", s.hostRole(t, "deployer", "deploy"))
	s.owner.send(websocket.MessageText, `{"type":"share"}`)
	s.owner.until(`"shared":true`)
	g, _ := dialPage(t, s.srv, li, s.path("/ws"))
	g.until(`"you":"looks"`, `"barred":true`)
	g.until("the screen")
	// A page of their own asks and types all the same.
	g.send(websocket.MessageText, `{"type":"ask"}`)
	g.send(websocket.MessageBinary, "forbidden")
	_ = g.ws.Close(websocket.StatusNormalClosure, "")
	s.owner.until(`"name":"li"`)
	s.owner.untilWithout(`"asks":true`, `"guests":[]`)
	s.term.send(websocket.MessageBinary, "0uptime")
	s.term.untilWithout("forbidden", "uptime")

	if _, err := s.DB.ExecContext(t.Context(), `UPDATE host_work SET host_user = 'deploy' WHERE id = ?`, s.id); err != nil {
		t.Fatal(err)
	}
	g, _ = dialPage(t, s.srv, li, s.path("/ws"))
	g.send(websocket.MessageText, `{"type":"ask"}`)
	s.owner.until(`"asks":true`)
	s.owner.send(websocket.MessageText, `{"type":"allow","guest":2}`)
	g.until(`"you":"types"`)
	if err := s.DB.Projects().AddMember(t.Context(), s.ProjectID, "u-li", user.Role(s.hostRole(t, "backup", "backup"))); err != nil {
		t.Fatal(err)
	}
	g.until(`"you":"looks"`, `"last":"no_access"`)

	// The page still offers it, as the role changed since; the server says no.
	g.send(websocket.MessageText, `{"type":"ask"}`)
	s.owner.until(`"asks":true`)
	s.owner.send(websocket.MessageText, `{"type":"allow","guest":2}`)
	g.until(`"you":"looks"`, `"last":"no_access"`)
}

// hostRole makes a role that works on hosts as this user.
func (s *shared) hostRole(t *testing.T, slug, hostUser string) string {
	t.Helper()
	r := &storage.Role{Slug: slug, Name: slug, IsProject: true, HostUser: hostUser, CreatedAt: time.Now()}
	if err := s.DB.Roles().Create(t.Context(), r, []string{"projects:read", "hosts:read", "hosts:exec", "recordings:read"}); err != nil {
		t.Fatal(err)
	}
	return slug
}

// otherReplica passes on what replica r1 has.
type otherReplica struct{ addr string }

func (o otherReplica) AddrOf(_ context.Context, id string) (string, bool) { return o.addr, id == "r1" }

func (o otherReplica) ForwardHTTP(w http.ResponseWriter, r *http.Request, addr string) {
	httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: addr}).ServeHTTP(w, r)
}

// Another replica has the terminal: it decides, and the close code arrives.
func TestSharedTerminal_OnAnotherReplica(t *testing.T) {
	s := openShared(t)
	r := gin.New()
	RegisterV1ShareRoutes(r, s.RBAC, share.NewHub(), otherReplica{s.srv.Listener.Addr().String()}, FileArchiveDeps{})
	other := httptest.NewServer(r)
	t.Cleanup(other.Close)
	lina := s.user(t, "lina", "operator")
	if _, resp := dialPage(t, other, lina, s.path("/ws")); resp.StatusCode != http.StatusNotFound {
		t.Errorf("not shared: %d", resp.StatusCode)
	}
	owner, _ := dialPage(t, other, s.Token, s.path(ownerPage))
	owner.until(`"shared":false`)
	owner.send(websocket.MessageText, `{"type":"share"}`)
	owner.until(`"shared":true`)
	g, _ := dialPage(t, other, lina, s.path("/ws"))
	g.until("the screen")
	owner.send(websocket.MessageText, `{"type":"unshare"}`)
	g.wantClosed(shareEndedCloseCode, share.Unshared)

	s.id = "none"
	if _, resp := dialPage(t, other, lina, s.path("/ws")); resp.StatusCode != http.StatusNotFound {
		t.Errorf("no such terminal: %d", resp.StatusCode)
	}
}
