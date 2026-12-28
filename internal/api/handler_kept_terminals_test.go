package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/share"
)

const size80x24 = `1{"columns":80,"rows":24}`

// comeBack attaches a page with this name and query to the terminal of s.
func (s *shared) comeBack(t *testing.T, srv *httptest.Server, token, query string) page {
	t.Helper()
	p, resp := dialPage(t, srv, token, "/api/v1/projects/"+s.ProjectID+"/terminals/"+s.id+"/ws?"+query)
	if p.ws == nil {
		t.Fatalf("%s: %d", query, resp.StatusCode)
	}
	p.send(websocket.MessageBinary, size80x24)
	return p
}

func (s *shared) do(t *testing.T, method, token, path string) (int, string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), method, s.srv.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var b strings.Builder
	_ = resp.Write(&b)
	return resp.StatusCode, b.String()
}

// listed waits until the terminal of s is in the list and is as wanted.
func (s *shared) listed(t *testing.T, ok func(operations.KeptTerminal) bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		_, body := s.do(t, http.MethodGet, s.Token, "/api/v1/terminals")
		var list operations.KeptTerminals
		if err := json.Unmarshal([]byte(body[strings.Index(body, "{"):strings.LastIndex(body, "}")+1]), &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Terminals) == 1 && list.Terminals[0].ID == s.id && ok(list.Terminals[0]) {
			return
		}
	}
	t.Fatal("the list has it not as wanted")
}

// The shell goes on without its page. The same page comes back by itself,
// another one has to take it, and then the first does not get it back.
func TestKeptTerminal_GoesOn(t *testing.T) {
	s := openShared(t)
	s.listed(t, func(k operations.KeptTerminal) bool {
		return k.DetachedAtMs == 0 && k.Shell == "/bin/bash" && k.HostID != ""
	})
	_ = s.term.ws.CloseNow()
	s.listed(t, func(k operations.KeptTerminal) bool { return k.DetachedAtMs > 0 })
	s.owner.wantClosed(shareEndedCloseCode, share.Replaced)

	back := s.comeBack(t, s.srv, s.Token, "page=first")
	back.until("4/bin/bash")
	if screen := back.until("8\x1bc"); !strings.Contains(screen, "the screen") {
		t.Errorf("the screen is %q", screen)
	}
	back.send(websocket.MessageBinary, "9now")
	back.until("9now")

	s.comeBack(t, s.srv, s.Token, "page=second").wantClosed(takenElsewhereCode, takenElsewhereReason)
	phone := s.comeBack(t, s.srv, s.again(t), "page=second&take=true")
	phone.until("8\x1bc", "the screen")
	back.wantClosed(takenElsewhereCode, takenElsewhereReason)
	phone.send(websocket.MessageBinary, "0 goes on")
	phone.until("0 goes on")
	s.comeBack(t, s.srv, s.Token, "page=first").wantClosed(takenElsewhereCode, takenElsewhereReason)
}

// Its user ends it from any device, nobody else does, and a page that comes
// back reads how it ended.
func TestKeptTerminal_Closed(t *testing.T) {
	s := openShared(t)
	path := "/api/v1/projects/" + s.ProjectID + "/terminals/" + s.id
	other := s.user(t, "lina", "admin")
	for method, path := range map[string]string{http.MethodDelete: path, http.MethodGet: path + "/ws"} {
		if code, _ := s.do(t, method, other, path); code != http.StatusNotFound {
			t.Errorf("%s of somebody else: %d", method, code)
		}
	}
	if code, _ := s.do(t, http.MethodDelete, s.again(t), path); code != http.StatusNoContent {
		t.Fatalf("end it: %d", code)
	}
	s.term.wantClosed(websocket.StatusNormalClosure, "closed")
	s.comeBack(t, s.srv, s.Token, "page=first").wantClosed(websocket.StatusNormalClosure, "closed")
	if code, _ := s.do(t, http.MethodGet, other, path+"/ws"); code != http.StatusNotFound {
		t.Errorf("how it ended, for somebody else: %d", code)
	}
}

// An access token of the same user neither sees the terminal nor gets at it,
// open or ended, and opens none that goes on.
func TestKeptTerminal_NotForTokens(t *testing.T) {
	s := openShared(t)
	u, err := s.DB.Users().GetByID(t.Context(), "u-agent-route-admin")
	if err != nil {
		t.Fatal(err)
	}
	token := mintPATForTest(t, s.DB, u, []string{optoken.ScopeHostsExec})
	path := "/api/v1/projects/" + s.ProjectID + "/terminals/" + s.id
	refused := func() {
		t.Helper()
		for method, path := range map[string]string{http.MethodDelete: path, http.MethodGet: path + "/ws?take=true"} {
			if code, body := s.do(t, method, token, path); code != http.StatusNotFound || !strings.Contains(body, "you have no such terminal open") {
				t.Errorf("%s: %d %s", method, code, body)
			}
		}
	}
	refused()
	if code, body := s.do(t, http.MethodGet, token, s.URL("/terminal/ws?keep=true")); code != http.StatusForbidden || !strings.Contains(body, "leave keep out") {
		t.Errorf("open one: %d %s", code, body)
	}
	if code, body := s.do(t, http.MethodGet, token, "/api/v1/terminals"); code != http.StatusOK || !strings.Contains(body, `{"terminals":[]}`) {
		t.Errorf("the list: %d %s", code, body)
	}
	s.listed(t, func(operations.KeptTerminal) bool { return true })
	if code, _ := s.do(t, http.MethodDelete, s.Token, path); code != http.StatusNoContent {
		t.Fatalf("end it: %d", code)
	}
	s.comeBack(t, s.srv, s.Token, "page=first").wantClosed(websocket.StatusNormalClosure, "closed")
	refused()
}

// Nobody is there: the access is checked as before, for the sign-in that had
// the terminal last.
func TestKeptTerminal_AccessEnds(t *testing.T) {
	s := openShared(t)
	signOut := func(token string) {
		id, _, err := optoken.Parse(token, optoken.UserSessionPrefix)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.DB.AuthTokens().Revoke(t.Context(), id, "u-agent-route-admin", "test", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	phone, first := s.again(t), s.Token
	p := s.comeBack(t, s.srv, phone, "page=second&take=true")
	p.until("8\x1bc")
	signOut(first)
	p.send(websocket.MessageBinary, "0still here")
	p.until("still here")
	s.Token = phone
	_ = p.ws.CloseNow()
	s.listed(t, func(k operations.KeptTerminal) bool { return k.DetachedAtMs > 0 })
	third := s.again(t)
	signOut(phone)
	s.gone(t)
	s.comeBack(t, s.srv, third, "page=third").wantClosed(accessEndedCloseCode, "access_ended")
}

func (s *shared) gone(t *testing.T) {
	t.Helper()
	for open := 1; open > 0; time.Sleep(5 * time.Millisecond) {
		if err := s.DB.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM host_work`).Scan(&open); err != nil {
			t.Fatal(err)
		}
	}
}

func TestKeptTerminal_EndsUnattended(t *testing.T) {
	defer func(was time.Duration) { keptUnattended = was }(keptUnattended)
	keptUnattended = time.Millisecond
	s := openShared(t)
	_ = s.term.ws.CloseNow()
	s.gone(t)
	s.comeBack(t, s.srv, s.Token, "page=first").wantClosed(accessEndedCloseCode, "unattended")
}

func TestKeptTerminal_AtMost(t *testing.T) {
	s := openShared(t)
	for i := range 15 {
		if _, err := s.DB.ExecContext(t.Context(), `INSERT INTO host_work (id, project_id, host_id, user_id, kind, started_at, kept)
			SELECT ?, project_id, host_id, user_id, kind, 0, 1 FROM host_work WHERE id = ?`, fmt.Sprint(i), s.id); err != nil {
			t.Fatal(err)
		}
	}
	if code, body := s.do(t, http.MethodGet, s.Token, s.URL("/terminal/ws?keep=true")); code != http.StatusConflict || !strings.Contains(body, "end some with the x on their tab") {
		t.Errorf("a 17th: %d %s", code, body)
	}
}

// A replica that does not have the terminal passes its owner on to the one that
// does.
func TestKeptTerminal_OnAnotherReplica(t *testing.T) {
	s := openShared(t)
	r := gin.New()
	RegisterV1ShareRoutes(r, s.RBAC, share.NewHub(), otherReplica{s.srv.Listener.Addr().String()}, FileArchiveDeps{})
	other := httptest.NewServer(r)
	t.Cleanup(other.Close)
	p := s.comeBack(t, other, s.Token, "page=second&take=true")
	p.until("8\x1bc", "the screen")
	p.send(websocket.MessageBinary, "0there")
	p.until("0there")
}

// While nobody is there the output slows down after some time, until somebody
// comes, and the server answers programs that ask the terminal.
func TestKeptTerminal_Unattended(t *testing.T) {
	defer func(was []paceStep) { unattendedRates = was }(unattendedRates)
	unattendedRates = []paceStep{{after: 10, rate: 4}, {after: 20, rate: 1}}
	for printed, want := range map[int64]time.Duration{10: 0, 11: 2 * time.Second, 20: 2 * time.Second, 21: 8 * time.Second} {
		if got := unattendedPause(printed, 8); got != want {
			t.Errorf("8 bytes, %d in all: a pause of %v, want %v", printed, got, want)
		}
	}
	s := &hostShell{kept: true, terminalBridge: &terminalBridge{ctx: t.Context()}, toAnswer: make(chan []byte, 1)}
	s.seen.back = make(chan struct{})
	s.pace(10)
	paced := make(chan struct{})
	go func() { s.pace(3600); close(paced) }()
	select {
	case <-paced:
		t.Error("the output goes on at full speed")
	case <-time.After(20 * time.Millisecond):
	}
	close(s.seen.back)
	<-paced

	s.answer([]byte("a"))
	s.answer([]byte("more than there is room for"))
	s.seen.browser = &termBrowser{}
	<-s.toAnswer
	s.answer([]byte("b"))
	if len(s.toAnswer) > 0 {
		t.Error("it answers beside the browser")
	}
}

// A server that stops ends the shells, and says so.
func TestKeptTerminal_ServerStops(t *testing.T) {
	dr := drain.New()
	s := openSharedOn(t, dr)
	dr.Begin()
	s.term.wantClosed(drain.CloseCode, drain.CloseReason)
	s.gone(t)
}

// deletedLink is of a host whose project was deleted, which cuts the link and
// ends the access at the same moment.
type deletedLink struct{}

func (deletedLink) Moving() bool    { return false }
func (deletedLink) Displaced() bool { return false }
func (deletedLink) EndReason(ctx context.Context) string {
	if ctx.Err() != nil {
		return ""
	}
	return "ended"
}

func TestLinkLostEnd_AccessEndsMeanwhile(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, want := linkLostEnd(ctx, deletedLink{}), (terminalEnd{accessEndedCloseCode, "ended"}); got != want {
		t.Errorf("%v, want %v", got, want)
	}
}
