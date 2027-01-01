package access

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// sshScene is a host whose agent answers to ssh. What it says after that is up
// to the test. That real clients work with a real agent is the test of
// internal/agent/sshserve.
type sshScene struct {
	*agentServer
	agent   *link.Session
	root    string
	member  string
	project string
	streams chan io.ReadWriteCloser
	opened  []*websocket.Conn
}

func newSSHScene(t *testing.T, features ...string) *sshScene {
	t.Helper()
	a := newAgentServer(t)
	s := &sshScene{agentServer: a, project: "/api/v1/projects/" + a.here.id, streams: make(chan io.ReadWriteCloser, 4)}
	s.agent = a.connect(t, a.here)
	go serve(s.agent, func(h *v2pb.StreamHeader, st io.ReadWriteCloser) {
		if h.Type == v2pb.StreamType_STREAM_TYPE_SSH {
			_ = link.WriteFrame(st, &v2pb.SshFrame{Payload: &v2pb.SshFrame_Ready{Ready: &v2pb.SshReady{User: "deploy"}}})
			s.streams <- st
			<-t.Context().Done()
			_ = st.Close()
		}
	})
	// What ends later would be written into the log of the next test.
	t.Cleanup(func() {
		for _, ws := range s.opened {
			_ = ws.CloseNow()
		}
		for end := time.Now().Add(20 * time.Second); s.ended(t) < len(s.opened); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Error("the end of an SSH connection was not logged")
				return
			}
		}
	})
	must(t, a.db.Hosts().SetAgentSupport(t.Context(), a.here.host.AgentID, &plugincompat.Advertisement{Features: features}))
	s.root = a.sessionOf(t, a.root.ID)
	must(t, a.db.Projects().AddMember(t.Context(), a.here.id, a.root.ID, "admin")) // a project keeps an admin
	a.role(t, "runner", "projects:read", "hosts:read", "hosts:exec")
	s.member = a.session(t, "member", "viewer", a.here.id, "runner")
	return s
}

func (s *sshScene) set(t *testing.T, method, path, body string) {
	t.Helper()
	if w := s.do(method, path, s.root, body); w.Code >= 300 {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
}

// dial opens SSH as user, and is the answer if it is refused.
func (s *sshScene) dial(t *testing.T, token, user string) (*websocket.Conn, int, string) {
	t.Helper()
	url := "ws" + strings.TrimPrefix(s.srv.URL, "http") + s.project + "/agents/" + s.here.host.AgentID + "/ssh/ws?user=" + user
	for range 100 { // the link needs a moment to register
		ws, resp, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{
			Subprotocols: []string{"ssh"}, HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
			HTTPClient: &http.Client{Transport: &http.Transport{}},
		})
		if err == nil {
			s.opened = append(s.opened, ws)
			return ws, http.StatusSwitchingProtocols, ""
		}
		if resp == nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			return nil, resp.StatusCode, string(body)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the agent never connected")
	return nil, 0, ""
}

// open is an SSH connection, the end of it at the agent, and how it is closed.
func (s *sshScene) open(t *testing.T) (*websocket.Conn, io.ReadWriteCloser, <-chan websocket.CloseError) {
	t.Helper()
	ws, code, body := s.dial(t, s.member, "platypus")
	if ws == nil {
		t.Fatalf("%d %s", code, body)
	}
	agent := within(t, "ssh at the agent", s.streams)
	// Both ways once: it is open.
	must(t, ws.Write(t.Context(), websocket.MessageBinary, []byte("SSH-2.0-client")))
	var f v2pb.SshFrame
	must(t, link.ReadFrame(agent, &f))
	if string(f.GetData()) != "SSH-2.0-client" {
		t.Fatalf("the agent got %v", &f)
	}
	must(t, link.WriteFrame(agent, &v2pb.SshFrame{Payload: &v2pb.SshFrame_Data{Data: []byte("SSH-2.0-agent")}}))
	if _, got, err := ws.Read(t.Context()); err != nil || string(got) != "SSH-2.0-agent" {
		t.Fatalf("the client got %q, %v", got, err)
	}
	closed := make(chan websocket.CloseError, 1)
	go func() {
		_, _, err := ws.Read(context.Background())
		var e websocket.CloseError
		if !errors.As(err, &e) {
			e.Reason = "not closed: " + fmtErr(err)
		}
		closed <- e
	}()
	return ws, agent, closed
}

func fmtErr(err error) string {
	if err == nil {
		return "more data"
	}
	return err.Error()
}

// sshStart has the agent ask, and is the answer.
func sshStart(t *testing.T, agent io.ReadWriter, what *v2pb.SshStart) *v2pb.SshAnswer {
	t.Helper()
	must(t, link.WriteFrame(agent, &v2pb.SshFrame{Payload: &v2pb.SshFrame_Start{Start: what}}))
	var f v2pb.SshFrame
	must(t, link.ReadFrame(agent, &f))
	if f.GetAnswer().GetId() != what.GetId() {
		t.Fatalf("answered %v", &f)
	}
	return f.GetAnswer()
}

func sshTerminal(t *testing.T, agent io.Writer, what *v2pb.SshTerminal) {
	t.Helper()
	must(t, link.WriteFrame(agent, &v2pb.SshFrame{Payload: &v2pb.SshFrame_Terminal{Terminal: what}}))
}

// ended counts the connections that are over.
func (s *sshScene) ended(t *testing.T) int {
	t.Helper()
	rows, _, err := s.db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"ssh.close"}, ActorUser: "u-member", Limit: 50})
	must(t, err)
	return len(rows)
}

// logged waits for n rows of ssh in the activity log, the oldest first.
func (s *sshScene) logged(t *testing.T, n int) (rows []*storage.Activity) {
	t.Helper()
	for range 250 {
		found, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{
			Actions: []string{"ssh.open", "ssh.close", "ssh.shell", "ssh.command", "ssh.files", "ssh.connect", "shell.unrecorded"}, ActorUser: "u-member", FullCommands: true, Limit: 50,
		})
		must(t, err)
		// dial tries again until the agent is there.
		rows = slices.DeleteFunc(found, func(r *storage.Activity) bool {
			return r.Action == "ssh.open" && r.Outcome == storage.OutcomeError
		})
		if len(rows) >= n {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(rows) != n {
		var got []string
		for _, r := range rows {
			got = append(got, r.Action+" "+r.Outcome)
		}
		t.Fatalf("logged %v, want %d", got, n)
	}
	return rows
}

func activityRow(t *testing.T, rows []*storage.Activity, action string) *storage.Activity {
	t.Helper()
	for _, r := range rows {
		if r.Action == action {
			return r
		}
	}
	t.Fatalf("no row %s", action)
	return nil
}

// What a person does is in the activity log before it starts, and what is on a
// terminal is recorded.
func TestSSHIsLoggedAndRecorded(t *testing.T) {
	s := newSSHScene(t, plugincompat.FeatureSSH)
	ws, agent, closed := s.open(t)
	if a := sshStart(t, agent, &v2pb.SshStart{Id: 1, Kind: v2pb.SshStart_KIND_SHELL, Text: "/bin/bash", Terminal: true, Cols: 90, Rows: 30}); !a.GetRecord() || a.GetRefused() != "" {
		t.Fatalf("a shell: %v", a)
	}
	sshTerminal(t, agent, &v2pb.SshTerminal{Id: 1, What: &v2pb.SshTerminal_Output{Output: []byte("deploy@web-01$ ")}})
	sshTerminal(t, agent, &v2pb.SshTerminal{Id: 1, What: &v2pb.SshTerminal_Input{Input: []byte("typed-in")}})
	long := "backup --password=" + strings.Repeat("x", 300) + " --end"
	for _, c := range []*v2pb.SshStart{
		{Id: 2, Kind: v2pb.SshStart_KIND_COMMAND, Text: long},
		{Id: 3, Kind: v2pb.SshStart_KIND_SFTP},
		{Id: 4, Kind: v2pb.SshStart_KIND_CONNECT, Text: "localhost:5432"},
	} {
		if a := sshStart(t, agent, c); a.GetRecord() || a.GetRefused() != "" {
			t.Fatalf("%v: %v", c, a)
		}
	}
	if a := sshStart(t, agent, &v2pb.SshStart{Id: 5}); a.GetRefused() == "" {
		t.Error("a kind that the server does not know was allowed")
	}
	must(t, link.WriteFrame(agent, &v2pb.SshFrame{Payload: &v2pb.SshFrame_End{End: &v2pb.SshEnd{Id: 1}}}))
	go func() { _ = ws.Close(websocket.StatusNormalClosure, "") }()
	within(t, "ssh", closed)
	_, _ = io.Copy(io.Discard, agent) // until the server ends it
	_ = agent.Close()

	rows := s.logged(t, 6)
	for _, r := range rows {
		if r.ActorUser != "u-member" || r.TargetID != s.here.host.AgentID || r.Outcome != storage.OutcomeSuccess {
			t.Errorf("%+v", r)
		}
		if r.Action != "ssh.open" && !strings.Contains(r.Meta, `"host_user":"deploy"`) {
			t.Errorf("%s does not say as whom: %s", r.Action, r.Meta)
		}
	}
	command := activityRow(t, rows, "ssh.command")
	if command.FullCommand != long || strings.Contains(command.Meta, "--end") {
		t.Errorf("the command: %q, %s", command.FullCommand, command.Meta)
	}
	if meta := activityRow(t, rows, "ssh.connect").Meta; !strings.Contains(meta, "localhost:5432") {
		t.Errorf("the port: %s", meta)
	}

	var recs []*storage.TerminalRecording
	for range 250 { // it is stored after its end
		var err error
		recs, _, err = s.db.TerminalRecordings().List(t.Context(), storage.AllHosts(), storage.RecordingFilter{ProjectID: s.here.id})
		must(t, err)
		recs = slices.DeleteFunc(recs, func(r *storage.TerminalRecording) bool { return r.UserID != "u-member" }) // the fixture has one
		if len(recs) > 0 && recs[0].Status == storage.RecordingStatusCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(recs) != 1 || recs[0].Status != storage.RecordingStatusCompleted || recs[0].Cols != 90 {
		t.Fatalf("recordings %+v", recs)
	}
	if meta := activityRow(t, rows, "ssh.shell").Meta; !strings.Contains(meta, recs[0].ID) {
		t.Errorf("the shell does not name its recording: %s", meta)
	}
	for path, want := range map[string]bool{"cast": false, "cast_with_input": true} {
		w := s.do(http.MethodGet, s.project+"/recordings/"+recs[0].ID+"/"+path, s.root, "")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "deploy@web-01") || strings.Contains(w.Body.String(), "typed-in") != want {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}

// A shell also starts when its recording cannot begin, as a terminal does, and
// the activity log says so.
func TestSSHStartsUnrecorded(t *testing.T) {
	s := newSSHScene(t, plugincompat.FeatureSSH)
	spool := filepath.Join(s.dir, "spool", "recordings")
	must(t, os.RemoveAll(spool))
	must(t, os.MkdirAll(filepath.Dir(spool), 0o700))
	must(t, os.WriteFile(spool, nil, 0o600)) // a folder that cannot be made
	_, agent, _ := s.open(t)
	shell := func(id uint32) *v2pb.SshAnswer {
		return sshStart(t, agent, &v2pb.SshStart{Id: id, Kind: v2pb.SshStart_KIND_SHELL, Terminal: true})
	}
	if a := shell(1); a.GetRefused() != "" || a.GetRecord() || !strings.Contains(a.GetNotice(), "not recorded") {
		t.Errorf("a shell: %v", a)
	}
	rows := s.logged(t, 3)
	if r := activityRow(t, rows, "ssh.shell"); r.Outcome != storage.OutcomeSuccess || !strings.Contains(r.Meta, `"recorded":false`) {
		t.Errorf("logged %+v", r)
	}
	if r := activityRow(t, rows, "shell.unrecorded"); r.Outcome != storage.OutcomeError || r.Error == "" {
		t.Errorf("logged %+v", r)
	}
	if a := sshStart(t, agent, &v2pb.SshStart{Id: 2, Kind: v2pb.SshStart_KIND_COMMAND, Text: "true"}); a.GetRefused() != "" {
		t.Errorf("a command without a terminal: %v", a)
	}
	s.set(t, http.MethodPut, "/api/v1/admin/settings/recordings.enabled", `{"value":false}`)
	if a := shell(3); a.GetRefused() != "" || a.GetRecord() || a.GetNotice() != "" {
		t.Errorf("a shell that nobody wants recorded: %v", a)
	}
	if got := s.do(http.MethodGet, s.project+"/ssh_policy", s.member, "").Body.String(); !strings.Contains(got, `"enabled":true,"recorded":false`) {
		t.Errorf("the page is told %s", got)
	}
}

// Each way to lose the access cuts both ends at once.
func TestSSHEndsAtOnce(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, s *sshScene)
		code   websocket.StatusCode
		reason string
	}{
		"turned off in the project": {func(t *testing.T, s *sshScene) {
			s.set(t, http.MethodPut, s.project+"/ssh_policy", `{"enabled":false}`)
		}, 4004, "turned_off"},
		"removed from the project": {func(t *testing.T, s *sshScene) {
			s.set(t, http.MethodDelete, s.project+"/members/u-member", "")
		}, 4004, "access_ended"},
		"role without the permission": {func(t *testing.T, s *sshScene) {
			s.set(t, http.MethodPatch, "/api/v1/admin/roles/runner", `{"permissions":["projects:read","hosts:read"]}`)
		}, 4004, "access_ended"},
		"link lost": {func(_ *testing.T, s *sshScene) { _ = s.agent.Close() }, 4003, "link_lost"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSSHScene(t, plugincompat.FeatureSSH)
			_, agent, closed := s.open(t)
			sshStart(t, agent, &v2pb.SshStart{Id: 1, Kind: v2pb.SshStart_KIND_SHELL, Terminal: true})
			gone := make(chan struct{})
			go func() { _, _ = io.Copy(io.Discard, agent); close(gone) }()
			from := time.Now()
			c.change(t, s)
			end := within(t, "ssh", closed)
			within(t, "ssh at the agent", gone)
			if d := time.Since(from); d > 5*time.Second {
				t.Errorf("after %s", d)
			}
			if end.Code != c.code || end.Reason != c.reason {
				t.Errorf("closed with %d %q, want %d %q", end.Code, end.Reason, c.code, c.reason)
			}
			s.logged(t, 3)
		})
	}
}

// Who gets no connection is told why, before SSH begins.
func TestSSHRefused(t *testing.T) {
	refused := func(t *testing.T, s *sshScene, token, user string, code int, why, logged string) {
		t.Helper()
		ws, got, body := s.dial(t, token, user)
		if ws != nil || got != code || !strings.Contains(body, why) {
			t.Errorf("%d %s, want %d %s", got, body, code, why)
		}
		// The row is written beside the answer. None says that it was connected.
		var last *storage.Activity
		for range 250 {
			rows, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"ssh.open", "ssh.close"}, Limit: 1})
			must(t, err)
			if len(rows) == 1 {
				last = rows[0]
				if strings.Contains(last.Error, why) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		if last == nil || last.Action != "ssh.open" || last.Outcome == storage.OutcomeSuccess || !strings.Contains(last.Meta, logged) {
			t.Errorf("logged %+v, want %s", last, logged)
		}
	}
	t.Run("rights, user and switch", func(t *testing.T) {
		s := newSSHScene(t, plugincompat.FeatureSSH)
		refused(t, s, s.session(t, "other", "viewer", s.here.id, "viewer"), "", http.StatusForbidden, "hosts:exec", "")
		refused(t, s, s.member, "root", http.StatusBadRequest, "on this host you are deploy, as your role decides, and not root", `"refused":"invalid_argument"`)
		if ws, _, body := s.dial(t, s.member, "deploy"); ws == nil {
			t.Errorf("as the user of the role: %s", body)
		}
		if w := s.do(http.MethodPut, s.project+"/ssh_policy", s.member, `{"enabled":false}`); w.Code != http.StatusForbidden {
			t.Errorf("a member may turn it off: %d", w.Code)
		}
		s.set(t, http.MethodPut, s.project+"/ssh_policy", `{"enabled":false}`)
		refused(t, s, s.member, "", http.StatusConflict, "ssh is turned off in this project", `"refused":"conflict"`)
	})
	t.Run("old agent", func(t *testing.T) {
		s := newSSHScene(t)
		refused(t, s, s.member, "", http.StatusConflict, "upgrade the agent", `"refused":"needs_agent_upgrade"`)
	})
}

// The person gave ssh another user than platypus, and only the agent hears
// which one.
func TestSSHNamedUser(t *testing.T) {
	s := newSSHScene(t, plugincompat.FeatureSSH)
	ws, _, body := s.dial(t, s.member, "another%20user")
	if ws == nil {
		t.Fatal(body)
	}
	agent := within(t, "ssh at the agent", s.streams)
	named := func(name string) *string { return &name }
	const not = "on this host you are deploy, as your role decides, and not "
	for i, c := range []struct {
		user *string
		why  string
	}{
		{named("deploy"), ""},
		{named("platypus"), ""},
		{named("root"), not + "root: leave out the user"},
		{named(""), not + ": leave out the user"},
		{named("a\x1b[2J\nb"), not + "a\uFFFD[2J\uFFFDb: leave out the user"},
		{named(strings.Repeat("x", 5000)), not + strings.Repeat("x", 64) + "…: leave out the user"},
		{nil, "the agent of this host is too old to check the user that you gave: leave out the user, or upgrade the agent"},
	} {
		start := &v2pb.SshStart{Id: uint32(i + 1), Kind: v2pb.SshStart_KIND_SHELL, Text: "/bin/sh", Terminal: true, User: c.user}
		answer := sshStart(t, agent, start)
		if answer.GetRefused() != c.why || c.why != "" && answer.GetRecord() {
			t.Errorf("%q: %v", start.GetUser(), answer)
		}
	}
	denied := 0
	for _, r := range s.logged(t, 8) { // with ssh.open
		if r.Action == "ssh.shell" && r.Outcome == storage.OutcomeError && strings.Contains(r.Error, "leave out the user") {
			denied++
		}
	}
	if denied != 5 {
		t.Errorf("%d rows say why it did not start", denied)
	}
}
