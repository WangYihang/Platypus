package api

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// notifyClient is one /notify connection in a test.
type notifyClient struct {
	t    *testing.T
	name string
	c    *websocket.Conn
}

// next reads the next event within wait; ok=false when none arrived.
// A read that times out closes the connection (coder/websocket), so
// call it with a short wait only as the client's last read.
func (n *notifyClient) next(wait time.Duration) (ev Event, ok bool) {
	n.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	_, msg, err := n.c.Read(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return Event{}, false
		}
		n.t.Fatalf("%s: read: %v", n.name, err)
	}
	if err := json.Unmarshal(msg, &ev); err != nil {
		n.t.Fatalf("%s: %v", n.name, err)
	}
	return ev, true
}

// want reads the next event and checks its type and project.
func (n *notifyClient) want(typ, pid string) {
	n.t.Helper()
	ev, ok := n.next(5 * time.Second)
	if !ok {
		n.t.Fatalf("%s: no event; want %s for %s", n.name, typ, pid)
	}
	data, _ := ev.Data.(map[string]any)
	if ev.Type != typ || data["project_id"] != pid {
		n.t.Fatalf("%s: got %+v; want %s for %s", n.name, ev, typ, pid)
	}
}

func (n *notifyClient) wantNothing() {
	n.t.Helper()
	if ev, ok := n.next(300 * time.Millisecond); ok {
		n.t.Fatalf("%s: got %+v; want no event", n.name, ev)
	}
}

// wantClosed checks that the server closed the connection without
// sending another event first.
func (n *notifyClient) wantClosed() {
	n.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, msg, err := n.c.Read(ctx)
	switch {
	case err == nil:
		n.t.Fatalf("%s: got %s; want the socket closed", n.name, msg)
	case ctx.Err() != nil:
		n.t.Fatalf("%s: socket still open; want it closed", n.name)
	}
}

// notifyEnv is a /notify server with an admin, alice (viewer of
// project A) and bob (viewer of project B), plus the routes that
// revoke sessions and change users.
type notifyEnv struct {
	t        *testing.T
	db       *storage.DB
	r        *gin.Engine
	auth     *Auth
	hub      *NotifyHub
	verifier *TokenVerifier
	wsURL    string
	admin    *user.User
	alice    *user.User
	bob      *user.User
	projA    *storage.Project
	projB    *storage.Project
	clockMu  sync.Mutex
	clockNow time.Time
	// require asks everybody for a second factor.
	require atomic.Bool
}

func newNotifyEnv(t *testing.T) *notifyEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	_, db := hostsTestSetup(t)
	e := &notifyEnv{t: t, db: db, clockNow: time.Now()}
	e.admin = seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	e.alice = seedUserForAPITest(t, db, "alice", user.RoleViewer)
	e.bob = seedUserForAPITest(t, db, "bob", user.RoleViewer)
	e.projA = seedProjectForAPITest(t, db, "a", e.admin)
	e.projB = seedProjectForAPITest(t, db, "b", e.admin)
	e.addMember(e.projA, e.alice)
	e.addMember(e.projB, e.bob)

	verifier := NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second))
	verifier.RequireSecondFactor(func(context.Context) (string, error) {
		if e.require.Load() {
			return secondfactor.RequireEverybody, nil
		}
		return secondfactor.RequireNobody, nil
	})
	rbac := NewRBAC(db, verifier)
	e.auth = NewAuth()
	e.auth.SetOpaqueVerifier(verifier)
	e.hub = NewNotifyHub(NotifyVisibility(db), verifier.Refresh)
	e.hub.now = e.now
	e.verifier = verifier
	verifier.OnInvalidate(e.hub.ForgetToken)
	users := NewUsersHandler(db).WithUserChangeHook(e.hub.ForgetUser)
	authH := NewAuthHandler(db, verifier, e.auth.GetSecret())

	e.r = gin.New()
	RegisterV1Routes(e.r, e.auth)
	RegisterWebSocketRoutes(e.r, e.auth, e.hub)
	e.r.POST("/logout", rbac.RequireAuth(), authH.Logout)
	// The user routes authorize in their operations: the
	// caller is a global admin.
	e.r.PATCH("/users/:id", rbac.RequireAuth(), users.Update)
	e.r.DELETE("/users/:id", rbac.RequireAuth(), users.Delete)
	srv := httptest.NewServer(e.r)
	t.Cleanup(srv.Close)
	e.wsURL = "ws" + strings.TrimPrefix(srv.URL, "http") + "/notify"
	return e
}

func (e *notifyEnv) now() time.Time {
	e.clockMu.Lock()
	defer e.clockMu.Unlock()
	return e.clockNow
}

// advance moves the hub's clock past its session-check cache.
func (e *notifyEnv) advance() {
	e.clockMu.Lock()
	e.clockNow = e.clockNow.Add(notifySessionCacheTTL + time.Second)
	e.clockMu.Unlock()
}

func (e *notifyEnv) addMember(p *storage.Project, u *user.User) {
	e.t.Helper()
	if err := e.db.Projects().AddMember(context.Background(), p.ID, u.ID, user.RoleOperator); err != nil {
		e.t.Fatal(err)
	}
}

func (e *notifyEnv) session(u *user.User) string {
	e.t.Helper()
	return mintSessionForTest(e.t, e.db, u)
}

// dial opens /notify with a Bearer header, or with a ticket bought
// with bearer when viaTicket.
func (e *notifyEnv) dial(name, bearer string, viaTicket bool) *notifyClient {
	e.t.Helper()
	return e.dialFrom("", name, bearer, viaTicket)
}

// dialFrom is dial from the address client, by the header of a proxy.
func (e *notifyEnv) dialFrom(client, name, bearer string, viaTicket bool) *notifyClient {
	e.t.Helper()
	before := e.hub.Len()
	url, opts := e.wsURL, &websocket.DialOptions{HTTPHeader: http.Header{"X-Forwarded-For": {client}}}
	if viaTicket {
		url += "?ticket=" + e.ticketFor(bearer)
	} else {
		opts.HTTPHeader.Set("Authorization", "Bearer "+bearer)
	}
	c, _, err := websocket.Dial(context.Background(), url, opts)
	if err != nil {
		e.t.Fatalf("%s: dial: %v", name, err)
	}
	e.t.Cleanup(func() { _ = c.CloseNow() })
	deadline := time.Now().Add(5 * time.Second)
	for e.hub.Len() <= before {
		if time.Now().After(deadline) {
			e.t.Fatalf("%s: session never registered", name)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return &notifyClient{t: e.t, name: name, c: c}
}

func (e *notifyEnv) ticketFor(bearer string) string {
	e.t.Helper()
	w := e.do("POST", "/api/v1/ws/ticket", bearer, "")
	var resp struct{ Ticket string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Ticket == "" {
		e.t.Fatalf("ticket: %d %s", w.Code, w.Body.String())
	}
	return resp.Ticket
}

func (e *notifyEnv) do(method, path, bearer, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	e.r.ServeHTTP(w, req)
	return w
}

// Once a second factor is required, the sockets of a session without one end,
// and a ticket from before opens none. A user with one keeps theirs.
func TestNotify_RequiredSecondFactorEndsSockets(t *testing.T) {
	e := newNotifyEnv(t)
	err := e.db.SecondFactors().Change(t.Context(), e.bob.ID, func(f *storage.SecondFactorTx) error {
		return f.Set(secondfactor.NewSecret(), 0, nil, time.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	session := e.session(e.alice)
	alice, bob := e.dial("alice", session, true), e.dial("bob", e.session(e.bob), true)
	ticket := e.ticketFor(session)
	e.require.Store(true)
	e.advance()
	e.hub.sweep(t.Context())
	alice.wantClosed()
	c, resp, err := websocket.Dial(t.Context(), e.wsURL+"?ticket="+ticket, nil)
	if err == nil {
		_ = c.CloseNow()
		t.Error("a ticket from before opened a socket")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a ticket from before: %v", err)
	}
	notifyProducers(e.db, e.hub)[AlertsNotifyEvent](e.projB.ID)
	bob.want(AlertsNotifyEvent, e.projB.ID)
}

// A page that is reloaded can leave while its socket is still being checked.
// That says nothing about the session: the socket of the next page opens.
func TestNotify_SocketAfterOneThatLeft(t *testing.T) {
	e := newNotifyEnv(t)
	session := e.session(e.alice)
	gone, leave := context.WithCancel(t.Context())
	leave()
	e.r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/notify?ticket="+e.ticketFor(session), nil).WithContext(gone))
	e.dial("alice", session, true)
}

// tokenID returns the id part of a raw session token.
func tokenID(t *testing.T, raw string) string {
	t.Helper()
	_, prefix, ok := optoken.DetectKind(raw)
	if !ok {
		t.Fatalf("not an opaque token: %q", raw)
	}
	id, _, err := optoken.Parse(raw, prefix)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// notifyProducers sends each event type for a project the way its
// production code does. TestNotify_EveryEventTypeIsScoped fails for a
// declared event type missing here.
func notifyProducers(db *storage.DB, hub *NotifyHub) map[string]func(pid string) {
	return map[string]func(pid string){
		HostListNotifyEvent: NewHostListNotifier(db, hub).publish,
		HostOnlineNotifyEvent: func(pid string) {
			publishHostOnline(hub, pid, &storage.Host{
				ID:             "h-" + pid,
				ProjectID:      pid,
				Hostname:       "host-" + pid,
				ApprovalStatus: storage.HostApprovalApproved,
			}, time.Now())
		},
		EventTypeFileTransferUpdated: func(pid string) {
			broadcastTransfer(FileArchiveDeps{Broadcaster: hub}, &storage.FileTransfer{
				ID: "ft-" + pid, ProjectID: pid, HostID: "h-" + pid, UserID: "someone",
				Direction: "download", Kind: "file", Status: "running", StartedAt: time.Now(),
			}, []string{"/etc/secret-" + pid})
		},
		BulkTaskNotifyEvent:    func(pid string) { BulkTaskNotifier(hub)(pid, "bt-"+pid, "exec") },
		AlertsNotifyEvent:      func(pid string) { AlertsNotifier(hub)(pid) },
		InspectionsNotifyEvent: func(pid string) { InspectionsNotifier(hub)(pid) },
		HostActNotifyEvent:     func(pid string) { HostActNotifier(hub)(operations.HostAct{ProjectID: pid, HostID: "h-" + pid}) },
		HostActEndedNotifyEvent: func(pid string) {
			HostActNotifier(hub)(operations.HostAct{ProjectID: pid, HostID: "h-" + pid, End: operations.ActDone})
		},
	}
}

// Every /notify event type reaches only connections allowed to see
// its project: project members (ticket or Bearer) and global admins.
// A user without access to project A gets no event about A, and a
// legacy server-secret connection, which names no user, gets none.
func TestNotify_EveryEventTypeIsScoped(t *testing.T) {
	e := newNotifyEnv(t)
	admin := e.dial("admin (bearer)", e.session(e.admin), false)
	alice := e.dial("alice (ticket)", e.session(e.alice), true)
	bob := e.dial("bob (bearer)", e.session(e.bob), false)
	legacy := e.dial("legacy secret", e.auth.CreateToken(), false)

	producers := notifyProducers(e.db, e.hub)
	for typ, need := range notifyEvents {
		if need == "" {
			continue
		}
		produce, ok := producers[typ]
		if !ok {
			t.Fatalf("event type %q has no producer in notifyProducers", typ)
		}
		produce(e.projA.ID)
		produce(e.projB.ID)
		// Each client's next event must be the one it may see: alice's
		// is A (never B), bob's is B (never A).
		admin.want(typ, e.projA.ID)
		admin.want(typ, e.projB.ID)
		alice.want(typ, e.projA.ID)
		bob.want(typ, e.projB.ID)
	}
	alice.wantNothing()
	bob.wantNothing()
	legacy.wantNothing()
}

// Publish drops an event that is not in notifyEvents, and only the log says so:
// the page that waits for it would never refresh.
func TestNotify_EveryEventOfThePagesIsDeclared(t *testing.T) {
	src, err := os.ReadFile("../../desktop/frontend/src/lib/notify.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(src), "NotifyEvent = {")
	list, _, _ = strings.Cut(list, "} as const")
	names := regexp.MustCompile(`: "([^"]+)",`).FindAllStringSubmatch(list, -1)
	if len(names) != len(notifyEvents) {
		t.Errorf("the pages know %d events, the server %d", len(names), len(notifyEvents))
	}
	for _, name := range names {
		if _, ok := notifyEvents[name[1]]; !ok {
			t.Errorf("%s is not in notifyEvents", name[1])
		}
	}
}

// Publish refuses events whose scope is missing or does not match
// their declared kind, and project data in an unscoped event.
func TestNotifyHub_RefusesUnscopedProjectData(t *testing.T) {
	h := NewNotifyHub(nil, nil)
	notifyEvents["test.global"] = ""
	t.Cleanup(func() { delete(notifyEvents, "test.global") })
	pid := map[string]string{"project_id": "p"}
	for _, tc := range []struct {
		name  string
		scope NotifyScope
		typ   string
		data  any
		ok    bool
	}{
		{"zero scope", NotifyScope{}, HostListNotifyEvent, pid, false},
		{"empty project", ProjectScope(""), HostListNotifyEvent, pid, false},
		{"project event unscoped", NoProjectDataScope(), HostListNotifyEvent, pid, false},
		{"undeclared type", ProjectScope("p"), "test.undeclared", pid, false},
		{"global event with project data", NoProjectDataScope(), "test.global", pid, false},
		{"global event scoped to a project", ProjectScope("p"), "test.global", nil, false},
		{"project event", ProjectScope("p"), HostListNotifyEvent, pid, true},
		{"global event", NoProjectDataScope(), "test.global", map[string]string{"version": "1"}, true},
	} {
		if _, ok := h.encode(tc.scope, tc.typ, tc.data); ok != tc.ok {
			t.Errorf("%s: encode ok = %v; want %v", tc.name, ok, tc.ok)
		}
	}
}

// Only notify_hub.go touches the melody socket, so no event can be
// broadcast around Publish's filtering.
func TestNotify_OnlyHubUsesMelody(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if strings.Contains(p, "olahol/melody") && filepath.Base(path) != "notify_hub.go" {
					t.Errorf("%s imports %s; send /notify events through NotifyHub.Publish", path, p)
				}
			}
			return nil
		})
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
}

// A socket is closed when its session ends: at once on logout or
// user deletion, and otherwise (a revocation this hub was not told
// about) on the next event or sweep after the cached check expires.
// It receives nothing about the project meanwhile.
func TestNotify_RevokedSessionSocketIsClosed(t *testing.T) {
	e := newNotifyEnv(t)
	carol := seedUserForAPITest(t, e.db, "carol", user.RoleViewer)
	dave := seedUserForAPITest(t, e.db, "dave", user.RoleViewer)
	for _, u := range []*user.User{carol, dave} {
		e.addMember(e.projA, u)
	}
	aliceTok, bobTok, carolTok, daveTok := e.session(e.alice), e.session(e.bob), e.session(carol), e.session(dave)
	alice := e.dial("alice (ticket)", aliceTok, true)
	bob := e.dial("bob", bobTok, false)
	carol1 := e.dial("carol", carolTok, false)
	dave1 := e.dial("dave", daveTok, false)
	admin := e.dial("admin", e.session(e.admin), false)
	publish := notifyProducers(e.db, e.hub)[HostListNotifyEvent]

	// Logout closes the socket bought with that session.
	if w := e.do("POST", "/logout", aliceTok, ""); w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", w.Code, w.Body.String())
	}
	alice.wantClosed()

	// Deleting a user closes their sockets.
	if w := e.do("DELETE", "/users/"+e.bob.ID, e.session(e.admin), ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete user: %d %s", w.Code, w.Body.String())
	}
	bob.wantClosed()

	// Revoked behind the hub's back: the next event after the cached
	// check expires closes the socket and does not reach it.
	publish(e.projA.ID)
	carol1.want(HostListNotifyEvent, e.projA.ID)
	dave1.want(HostListNotifyEvent, e.projA.ID)
	admin.want(HostListNotifyEvent, e.projA.ID)
	ctx := context.Background()
	if err := e.db.AuthTokens().Revoke(ctx, tokenID(t, carolTok), carol.ID, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.db.AuthTokens().Revoke(ctx, tokenID(t, daveTok), dave.ID, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	e.advance()
	publish(e.projA.ID)
	carol1.wantClosed()
	admin.want(HostListNotifyEvent, e.projA.ID)

	// ... and so does the periodic sweep, with no event flowing.
	e.hub.sweep(ctx)
	dave1.wantClosed()
	admin.wantNothing()
}

// A role change applies to an open socket: a demoted global admin
// stops receiving other projects' events at once, keeps those of
// projects they are a member of, and the socket stays open.
func TestNotify_RoleChangeAppliesToOpenSocket(t *testing.T) {
	e := newNotifyEnv(t)
	erin := seedUserForAPITest(t, e.db, "erin", user.RoleAdmin)
	e.addMember(e.projA, erin)
	erinC := e.dial("erin", e.session(erin), true)
	publish := notifyProducers(e.db, e.hub)[EventTypeFileTransferUpdated]

	publish(e.projB.ID)
	erinC.want(EventTypeFileTransferUpdated, e.projB.ID) // admin: sees B

	if w := e.do("PATCH", "/users/"+erin.ID, e.session(e.admin), `{"role":"viewer","account_password":"`+storagetest.Password+`"}`); w.Code != http.StatusOK {
		t.Fatalf("demote: %d %s", w.Code, w.Body.String())
	}
	publish(e.projB.ID)
	publish(e.projA.ID)
	erinC.want(EventTypeFileTransferUpdated, e.projA.ID) // B skipped, A still delivered

	// A role change made without the hook is picked up once the cached
	// check expires.
	if err := e.db.Users().UpdateRole(context.Background(), erin.ID, user.RoleAdmin, nil); err != nil {
		t.Fatal(err)
	}
	e.advance()
	publish(e.projB.ID)
	erinC.want(EventTypeFileTransferUpdated, e.projB.ID)
	erinC.wantNothing()
}
