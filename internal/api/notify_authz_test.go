package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/optoken"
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

func (n *notifyClient) wantProject(pid string) {
	n.t.Helper()
	ev, ok := n.next(5 * time.Second)
	if !ok {
		n.t.Fatalf("%s: no event; want %s for %s", n.name, HostListNotifyEvent, pid)
	}
	data, _ := ev.Data.(map[string]interface{})
	if ev.Type != HostListNotifyEvent || data["project_id"] != pid {
		n.t.Fatalf("%s: got %+v; want %s for %s", n.name, ev, HostListNotifyEvent, pid)
	}
}

func (n *notifyClient) wantNothing() {
	n.t.Helper()
	if ev, ok := n.next(300 * time.Millisecond); ok {
		n.t.Fatalf("%s: got %+v; want no event", n.name, ev)
	}
}

// hosts.changed for a project reaches only /notify connections whose
// user may read that project: members (by ticket or by Bearer) and
// global admins. A user without access to project A gets no event for
// A, and a legacy-secret connection, which names no user, gets none.
func TestNotify_HostsChangedOnlyReachesProjectReaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	alice := seedUserForAPITest(t, db, "alice", user.RoleViewer)
	bob := seedUserForAPITest(t, db, "bob", user.RoleViewer)
	projA := seedProjectForAPITest(t, db, "a", admin)
	projB := seedProjectForAPITest(t, db, "b", admin)
	if err := db.Projects().AddMember(ctx, projA.ID, alice.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().AddMember(ctx, projB.ID, bob.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}

	verifier := NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second))
	rbac := NewRBAC(db, verifier)
	auth := NewAuth()
	auth.SetOpaqueVerifier(verifier)
	r := gin.New()
	RegisterV1Routes(r, auth)
	ws := registerNotifyRoute(r, auth)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/notify"

	dial := func(name, url, bearer string) *notifyClient {
		t.Helper()
		opts := &websocket.DialOptions{}
		if bearer != "" {
			opts.HTTPHeader = http.Header{"Authorization": {"Bearer " + bearer}}
		}
		c, _, err := websocket.Dial(ctx, url, opts)
		if err != nil {
			t.Fatalf("%s: dial: %v", name, err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		return &notifyClient{t: t, name: name, c: c}
	}
	ticketFor := func(bearer string) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/ws/ticket", nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		r.ServeHTTP(w, req)
		var resp struct{ Ticket string }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Ticket == "" {
			t.Fatalf("ticket: %d %s", w.Code, w.Body.String())
		}
		return resp.Ticket
	}

	aliceTok := mintBearerForUserID(t, db, alice.ID, user.RoleViewer)
	clients := map[string]*notifyClient{
		"alice (ticket)": dial("alice (ticket)", wsURL+"?ticket="+ticketFor(aliceTok), ""),
		"bob (bearer)":   dial("bob (bearer)", wsURL, mintBearerForUserID(t, db, bob.ID, user.RoleViewer)),
		"admin (bearer)": dial("admin (bearer)", wsURL, mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)),
		"legacy secret":  dial("legacy secret", wsURL, auth.CreateToken()),
	}
	deadline := time.Now().Add(5 * time.Second)
	for ws.Len() < len(clients) {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d sessions registered", ws.Len(), len(clients))
		}
		time.Sleep(10 * time.Millisecond)
	}

	publishToProjectReaders(ws, rbac.CanReadProject, HostListNotifyEvent, projA.ID)
	publishToProjectReaders(ws, rbac.CanReadProject, HostListNotifyEvent, projB.ID)

	// The admin sees both, in order, so both broadcasts have gone out.
	clients["admin (bearer)"].wantProject(projA.ID)
	clients["admin (bearer)"].wantProject(projB.ID)
	clients["alice (ticket)"].wantProject(projA.ID)
	clients["alice (ticket)"].wantNothing() // nothing for B
	clients["bob (bearer)"].wantProject(projB.ID)
	clients["bob (bearer)"].wantNothing() // nothing for A
	clients["legacy secret"].wantNothing()
}

func TestRBAC_CanReadProject(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	vera := seedUserForAPITest(t, db, "vera", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "a", admin)
	other := seedProjectForAPITest(t, db, "b", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, vera.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	rbac := NewRBAC(db, nil)
	for _, tc := range []struct {
		name string
		p    *Principal
		pid  string
		want bool
	}{
		{"nil principal", nil, proj.ID, false},
		{"member", &Principal{UserID: vera.ID, Role: user.RoleViewer}, proj.ID, true},
		{"non-member", &Principal{UserID: vera.ID, Role: user.RoleViewer}, other.ID, false},
		{"global admin", &Principal{UserID: admin.ID, Role: user.RoleAdmin}, other.ID, true},
		{"token bound elsewhere", &Principal{UserID: admin.ID, Role: user.RoleAdmin, ProjectID: proj.ID}, other.ID, false},
	} {
		if got := rbac.CanReadProject(ctx, tc.p, tc.pid); got != tc.want {
			t.Errorf("%s: CanReadProject = %v; want %v", tc.name, got, tc.want)
		}
	}
}
