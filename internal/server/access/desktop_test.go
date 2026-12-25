package access

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// vncHello is what a desktop without a password sends until it is shown, and
// vncAnswers what a browser sends for it.
var (
	vncHello   = "RFB 003.008\n" + "\x01\x01" + "\x00\x00\x00\x00" + "\x00\x40\x00\x40" + strings.Repeat("\x00", 16) + "\x00\x00\x00\x04desk"
	vncAnswers = "RFB 003.008\n" + "\x01" + "\x01"
	vncBell    = "\x02"
	vncCut     = "\x03\x00\x00\x00\x00\x00\x00\x06secret" // the clipboard, from the desktop
)

var desktopScenes atomic.Int32

// desktopScene is a host with a desktop that rings all the time.
type desktopScene struct {
	*agentServer
	agent    *link.Session
	root     string
	member   string
	port     int
	project  string
	listener net.Listener
	cut      chan struct{} // the desktop's end was cut
}

func newDesktopScene(t *testing.T) *desktopScene {
	t.Helper()
	// A name of its own: the end of a desktop of an earlier test may be logged late, here.
	a := newAccessServerWith(t, fmt.Sprintf("desktops%d", desktopScenes.Add(1))).listen(t)
	desktop, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = desktop.Close() })
	s := &desktopScene{agentServer: a, project: "/api/v1/projects/" + a.here.id, port: desktop.Addr().(*net.TCPAddr).Port, cut: make(chan struct{}), listener: desktop}
	go func() {
		conn, err := desktop.Accept()
		if err != nil {
			return
		}
		defer close(s.cut)
		defer func() { _ = conn.Close() }()
		go func() { _, _ = io.Copy(io.Discard, conn) }()
		_, err = io.WriteString(conn, vncHello+vncCut)
		for err == nil {
			_, err = io.WriteString(conn, vncBell)
		}
	}()

	s.agent = a.connect(t, a.here)
	connector := forward.NewConnector()
	go serve(s.agent, func(h *v2pb.StreamHeader, st io.ReadWriteCloser) {
		switch h.Type {
		case v2pb.StreamType_STREAM_TYPE_TCP_CONNECT:
			_ = connector.Serve(context.Background(), st, h.Metadata)
		case v2pb.StreamType_STREAM_TYPE_DROP_PLACE: // the folder is what was asked for
			var on v2pb.DropPlaceRequest
			_ = proto.Unmarshal(h.Metadata, &on)
			d := on.GetDesktop()
			_ = link.WriteFrame(st, &v2pb.DropPlaceReply{Sure: true, Place: &v2pb.DropPlace{User: "anna", Folder: fmt.Sprintf("/%s/%d", d.GetProtocol(), d.GetPort())}})
		}
	})
	features := []string{plugincompat.FeatureTCPConnect, plugincompat.FeatureDropPlace, plugincompat.FeatureRunAsUser}
	must(t, a.db.Hosts().SetAgentSupport(t.Context(), a.here.host.AgentID, &plugincompat.Advertisement{Features: features}))
	s.root = a.sessionOf(t, a.root.ID)
	must(t, a.db.Projects().AddMember(t.Context(), a.here.id, a.root.ID, "admin")) // a project keeps an admin
	a.role(t, "viewer-of-desktops", "projects:read", "hosts:read", "desktops:open")
	s.member = a.session(t, "member", "viewer", a.here.id, "viewer-of-desktops")
	s.set(t, http.MethodPut, "/api/v1/admin/settings/desktops.enabled", `{"value":true}`)
	s.allow(t, true, s.port)
	return s
}

func (s *desktopScene) set(t *testing.T, method, path, body string) {
	t.Helper()
	if w := s.do(method, path, s.root, body); w.Code >= 300 {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
}

func (s *desktopScene) allow(t *testing.T, enabled bool, port int) {
	t.Helper()
	s.set(t, http.MethodPut, s.project+"/desktop_policy", fmt.Sprintf(`{"enabled":%v,"clipboard":false,"ports":["vnc:%d"]}`, enabled, port))
}

// dial opens the desktop at port, and is the status if it is refused.
func (s *desktopScene) dial(t *testing.T, token string, port int) (*websocket.Conn, int, string) {
	t.Helper()
	url := fmt.Sprintf("ws%s%s/agents/%s/desktop/ws?protocol=vnc&port=%d", strings.TrimPrefix(s.srv.URL, "http"), s.project, s.here.host.AgentID, port)
	ws, resp, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{
		Subprotocols: []string{"desktop"}, HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
		HTTPClient: &http.Client{Transport: &http.Transport{}},
	})
	if err == nil {
		t.Cleanup(func() { _ = ws.CloseNow() })
		return ws, http.StatusSwitchingProtocols, ""
	}
	if resp == nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return nil, resp.StatusCode, string(body)
}

// show opens the desktop and waits until it rings. The rest is read until the
// server closes it, and that is sent to the channel.
func (s *desktopScene) show(t *testing.T) (*websocket.Conn, <-chan websocket.CloseError) {
	t.Helper()
	ws, code, body := s.dial(t, s.member, s.port)
	if ws == nil {
		t.Fatalf("%d %s", code, body)
	}
	must(t, ws.Write(t.Context(), websocket.MessageBinary, []byte(vncAnswers)))
	var got bytes.Buffer
	for !strings.HasSuffix(got.String(), vncBell) || !strings.Contains(got.String(), "desk") {
		_, p, err := ws.Read(t.Context())
		must(t, err)
		got.Write(p)
	}
	if strings.Contains(got.String(), "secret") {
		t.Error("the clipboard came through although it is off")
	}
	closed := make(chan websocket.CloseError, 1)
	go func() {
		for {
			if _, _, err := ws.Read(context.Background()); err != nil {
				var e websocket.CloseError
				if !errors.As(err, &e) {
					e.Reason = err.Error()
				}
				closed <- e
				return
			}
		}
	}()
	return ws, closed
}

// Each way to lose a desktop that never pauses: both ends are cut at once,
// without waiting for the periodic check.
func TestDesktopEndsAtOnce(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, s *desktopScene)
		code   websocket.StatusCode
		reason string
	}{
		"signed out": {func(t *testing.T, s *desktopScene) {
			if w := s.do(http.MethodPost, "/api/v1/auth/logout", s.member, ""); w.Code >= 300 {
				t.Fatal(w.Code, w.Body)
			}
		}, 4004, "access_ended"},
		"role without the permission": {func(t *testing.T, s *desktopScene) {
			s.set(t, http.MethodPatch, "/api/v1/admin/roles/viewer-of-desktops", `{"permissions":["projects:read","hosts:read"]}`)
		}, 4004, "access_ended"},
		"removed from the project": {func(t *testing.T, s *desktopScene) {
			s.set(t, http.MethodDelete, s.project+"/members/u-member", "")
		}, 4004, "access_ended"},
		"turned off on the server": {func(t *testing.T, s *desktopScene) {
			s.set(t, http.MethodPut, "/api/v1/admin/settings/desktops.enabled", `{"value":false}`)
		}, 4004, "turned_off"},
		"turned off in the project": {func(t *testing.T, s *desktopScene) { s.allow(t, false, s.port) }, 4004, "turned_off"},
		"port not allowed any more": {func(t *testing.T, s *desktopScene) { s.allow(t, true, s.port%65535+1) }, 4004, "turned_off"},
		"link lost":                 {func(_ *testing.T, s *desktopScene) { _ = s.agent.Close() }, 4003, "link_lost"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newDesktopScene(t)
			_, closed := s.show(t)
			start := time.Now()
			c.change(t, s)
			end := within(t, "the desktop", closed)
			within(t, "the connection to the host", s.cut)
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("after %s", d)
			}
			if end.Code != c.code || end.Reason != c.reason {
				t.Errorf("closed with %d %q, want %d %q", end.Code, end.Reason, c.code, c.reason)
			}
			s.logged(t)
		})
	}
}

// Who may not open a desktop, or not this one, and what the activity log has.
func TestDesktopRefused(t *testing.T) {
	s := newDesktopScene(t)
	other := s.session(t, "other", "viewer", s.here.id, "operator")
	unnamed := s.token(t, s.agentServer.root.ID, "hosts:exec")
	for _, c := range []struct {
		name, token string
		port, code  int
	}{
		{"operator", other, s.port, http.StatusForbidden},
		{"token without the scope", unnamed, s.port, http.StatusForbidden},
		{"another port of the host", s.member, s.port%65535 + 1, http.StatusConflict},
		{"no port", s.member, 0, http.StatusBadRequest},
	} {
		if _, code, body := s.dial(t, c.token, c.port); code != c.code {
			t.Errorf("%s: %d %s, want %d", c.name, code, body, c.code)
		}
	}
	ws, closed := s.show(t)
	go func() { _ = ws.Close(websocket.StatusNormalClosure, "") }()
	within(t, "the desktop", closed)
	within(t, "the connection to the host", s.cut)

	want := "desktop.close success, desktop.open success, desktop.open error, desktop.open denied, desktop.open denied, desktop.open denied"
	if got := s.logged(t); got != want {
		t.Errorf("logged %s", got)
	}
}

// What is done at a desktop is in its recording, which the routes of terminals
// do not give out.
func TestDesktopIsRecorded(t *testing.T) {
	s := newDesktopScene(t)
	ws, closed := s.show(t)
	must(t, ws.Write(t.Context(), websocket.MessageBinary, []byte("\x04\x01\x00\x00\x00\x00\x00x"+"\x05\x01\x00\x05\x00\x06")))
	go func() { _ = ws.Close(websocket.StatusNormalClosure, "") }()
	within(t, "the desktop", closed)
	s.logged(t)

	list := func() string {
		return s.do(http.MethodGet, s.project+"/recordings?kind=desktop", s.root, "").Body.String()
	}
	for i := 0; strings.Contains(list(), `"status":"recording"`) && i < 100; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	rows, _, err := s.db.TerminalRecordings().List(t.Context(), storage.AllHosts(), storage.RecordingFilter{ProjectID: s.here.id, Kind: storage.RecordingOfDesktop})
	must(t, err)
	if len(rows) != 1 || rows[0].Status != storage.RecordingStatusCompleted || rows[0].Cols != 64 || rows[0].UserID != "u-member" {
		t.Fatalf("%+v\n%s", rows, list())
	}
	for path, want := range map[string]struct {
		code int
		body string
	}{
		"desktop":         {http.StatusOK, `"protocol":"rfb","width":64`},
		"desktop_input":   {http.StatusOK, `"down",120,"x"]`},
		"desktop_pointer": {http.StatusOK, `"buttons",5,6,1]`},
		"cast":            {http.StatusNotFound, "this is the recording of a desktop"},
		"cast_with_input": {http.StatusNotFound, "this is the recording of a desktop"},
		"download_url":    {http.StatusNotFound, "this is the recording of a desktop"},
	} {
		if w := s.do(http.MethodGet, s.project+"/recordings/"+rows[0].ID+"/"+path, s.root, ""); w.Code != want.code || !strings.Contains(w.Body.String(), want.body) {
			t.Errorf("%s: %d %q", path, w.Code, w.Body)
		}
	}
}

// If recording is turned off for the server, that is a decision: the desktop
// opens, and the page and the activity log say that nothing is recorded.
func TestDesktopWithoutRecording(t *testing.T) {
	s := newDesktopScene(t)
	policy := func() string {
		return s.do(http.MethodGet, s.project+"/desktop_policy", s.root, "").Body.String()
	}
	if got := policy(); !strings.Contains(got, `"recorded":true`) {
		t.Errorf("the page is told %s", got)
	}
	s.set(t, http.MethodPut, "/api/v1/admin/settings/recordings.enabled", `{"value":false}`)
	if got := policy(); !strings.Contains(got, `"recorded":false`) {
		t.Errorf("the page is told %s", got)
	}
	url := fmt.Sprintf("%s%s/agents/%s/desktop/ws?protocol=vnc&recorded=true&port=%d", strings.Replace(s.srv.URL, "http", "ws", 1), s.project, s.here.host.AgentID, s.port)
	ws, closed := s.show(t)
	told, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{Subprotocols: []string{"desktop"}, HTTPHeader: http.Header{"Authorization": {"Bearer " + s.member}}})
	must(t, err)
	if _, _, err := told.Read(t.Context()); websocket.CloseStatus(err) != 4001 || !strings.Contains(err.Error(), "recording_changed") {
		t.Errorf("a page that said that it is recorded: %v", err)
	}
	go func() { _ = ws.Close(websocket.StatusNormalClosure, "") }()
	within(t, "the desktop", closed)
	s.ended(t, 2)
	for _, row := range s.rows(t, "desktop.open", "desktop.close") {
		if !strings.Contains(row.Meta, `"recorded":false`) {
			t.Errorf("%s says %s", row.Action, row.Meta)
		}
	}
	rows, _, err := s.db.TerminalRecordings().List(t.Context(), storage.AllHosts(), storage.RecordingFilter{ProjectID: s.here.id, Kind: storage.RecordingOfDesktop})
	must(t, err)
	if len(rows) != 0 {
		t.Errorf("%d recordings", len(rows))
	}
}

// rows are those of the scene's own project, the newest first.
func (s *desktopScene) rows(t *testing.T, actions ...string) []*storage.Activity {
	t.Helper()
	rows, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{ProjectID: &s.here.id, Actions: actions, Limit: 50})
	must(t, err)
	return rows
}

// ended waits until the ends of n desktops are logged.
func (s *desktopScene) ended(t *testing.T, n int) {
	t.Helper()
	got := 0
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got = len(s.rows(t, "desktop.close")); got >= n {
			return
		}
	}
	t.Fatalf("the ends of %d desktops were logged, want %d", got, n)
}

// logged waits for the row of the end, which is written after it, and is all
// that the activity log has of desktops, the newest first.
func (s *desktopScene) logged(t *testing.T) string {
	t.Helper()
	for end := time.Now().Add(patience); time.Now().Before(end); {
		rows := s.rows(t, "desktop.open", "desktop.close")
		if len(rows) > 0 && rows[0].Action == "desktop.close" {
			var got []string
			for _, r := range rows {
				got = append(got, r.Action+" "+r.Outcome)
			}
			return strings.Join(got, ", ")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the end of the desktop was not logged")
	return ""
}
