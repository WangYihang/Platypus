package access

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// openScene is something that u-member has open on a host.
type openScene struct {
	*accessServer
	// ended waits until it has ended on every side.
	ended func(t *testing.T)
}

// openStream opens something that has one stream of this type at the agent.
func openStream(t *testing.T, kind v2pb.StreamType, answer func(io.ReadWriteCloser) error, open func(s *agentServer, base, session string)) openScene {
	t.Helper()
	s := newAgentServer(t)
	opened, cut := make(chan struct{}), make(chan struct{})
	go serve(s.connect(t, s.here), func(h *v2pb.StreamHeader, st io.ReadWriteCloser) {
		if h.Type == kind && answer(st) == nil {
			close(opened)
			_, _ = io.Copy(io.Discard, st)
			close(cut)
		}
	})
	must(t, s.db.Projects().AddMember(t.Context(), s.here.id, s.root.ID, "admin")) // a project keeps an admin
	open(s, "/api/v1/projects/"+s.here.id+"/agents/"+s.here.host.AgentID, s.session(t, "member", "viewer", s.here.id, "admin"))
	within(t, "the stream before it was opened", opened)
	return openScene{s.accessServer, func(t *testing.T) { within(t, "the stream at the agent", cut) }}
}

func openTerminal(t *testing.T) openScene {
	return openStream(t, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, func(st io.ReadWriteCloser) error {
		return link.WriteFrame(st, &v2pb.ProcessOpenResponse{})
	}, func(s *agentServer, base, session string) {
		ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(s.srv.URL, "http")+base+"/terminal/ws", &websocket.DialOptions{ //nolint:bodyclose // closed with ws
			Subprotocols: []string{"tty"}, HTTPHeader: http.Header{"Authorization": {"Bearer " + session}},
			HTTPClient: &http.Client{Transport: &http.Transport{}},
		})
		must(t, err)
		t.Cleanup(func() { _ = ws.CloseNow() })
		must(t, ws.Write(t.Context(), websocket.MessageBinary, []byte(`1{"columns":80,"rows":24}`)))
	})
}

// openUpload has sent its first part and never sends the rest.
func openUpload(t *testing.T) openScene {
	return openStream(t, v2pb.StreamType_STREAM_TYPE_FILE_WRITE, func(st io.ReadWriteCloser) error {
		if err := link.WriteFrame(st, &v2pb.FileWriteResponse{}); err != nil {
			return err
		}
		return link.ReadFrame(st, &v2pb.FileChunk{})
	}, func(s *agentServer, base, session string) {
		const part = 1 << 20
		pr, pw := io.Pipe()
		t.Cleanup(func() { _ = pw.Close() })
		go func() { _, _ = pw.Write(bytes.Repeat([]byte("x"), part)) }()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, s.srv.URL+base+"/fs/upload?path=/dst", pr)
		must(t, err)
		req.ContentLength = 2 * part
		req.Header.Set("Authorization", "Bearer "+session)
		go func() {
			if resp, err := http.DefaultClient.Do(req); err == nil {
				_ = resp.Body.Close()
			}
		}()
	})
}

// Whatever a person has open ends at once when they are deleted, not only at
// the next of the regular checks.
func TestDeletedPersonHasNothingOpen(t *testing.T) {
	for name, open := range map[string]func(*testing.T) openScene{
		"terminal": openTerminal,
		"upload":   openUpload,
		"desktop": func(t *testing.T) openScene {
			s := newDesktopScene(t)
			_, closed := s.show(t)
			return openScene{s.accessServer, func(t *testing.T) { within(t, "the desktop", closed); within(t, "its connection to the host", s.cut) }}
		},
		"tunnel": func(t *testing.T) openScene {
			a := newAgentServer(t)
			s := &tunnelScene{agentAt: a, tunnelAt: a, changeAt: a}
			s.open(t, false)
			return openScene{a.accessServer, func(t *testing.T) { within(t, "the tunnel", s.closed); within(t, "its connection to the host", s.cut) }}
		},
		"ssh": func(t *testing.T) openScene {
			s := newSSHScene(t, plugincompat.FeatureSSH)
			_, _, closed := s.open(t)
			return openScene{s.accessServer, func(t *testing.T) { within(t, "ssh", closed) }}
		},
		"display": func(t *testing.T) openScene {
			s := newAccessServer(t)
			must(t, s.db.Projects().AddMember(t.Context(), s.here.id, s.root.ID, "admin"))
			var made struct{ Secret string }
			w := s.do(http.MethodPost, "/api/v1/projects/"+s.here.id+"/displays", s.session(t, "member", "viewer", s.here.id, "admin"), `{"name":"Hall"}`)
			must(t, json.Unmarshal(w.Body.Bytes(), &made))
			d := &displayScene{accessServer: s}
			if w := d.read(made.Secret); w.Code != http.StatusOK {
				t.Fatalf("the display: %d %s", w.Code, w.Body)
			}
			return openScene{s, func(t *testing.T) {
				if got := d.ended(made.Secret); got != "display_ended" {
					t.Errorf("the display: %s", got)
				}
			}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			start := time.Now()
			if w := s.do(http.MethodDelete, "/api/v1/users/u-member", s.sessionOf(t, s.root.ID), ""); w.Code != http.StatusNoContent {
				t.Fatal(w.Code, w.Body)
			}
			s.ended(t)
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("after %s", d)
			}
		})
	}
}

// goneScene is a server where "ada", who had every way to get in, was deleted.
type goneScene struct {
	*linkScene
	root string
	name string // what the history calls ada
	// What ada had.
	session, token, invitation, link string
}

func newGoneScene(t *testing.T) *goneScene {
	t.Helper()
	s := newLinkScene(t)
	confirm := "{" + proof(accountPassword, "") + "}"
	g := &goneScene{linkScene: s, root: s.sessionOf(t, s.root.ID)}
	g.session = s.session(t, "ada", "helpdesk", s.here.id, "admin")
	g.token = s.token(t, "u-ada", "hosts:read")
	g.invitation = s.invite(t, g.session, "viewer")
	g.link = s.made(t, g.root, "/users/u-ada/password-link", confirm)
	s.giveSecondFactor(t, "u-ada")
	if w := s.do(http.MethodDelete, "/api/v1/users/u-ada", g.root, confirm); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	names, err := s.db.Users().Names(t.Context(), []string{"u-ada"})
	must(t, err)
	if g.name = names["u-ada"]; !storage.IsDeletedName(g.name) {
		t.Fatalf("the name is %q", g.name)
	}
	return g
}

func (s *goneScene) signIn(name, password string) int {
	return s.do(http.MethodPost, "/api/v1/auth/login", "", fmt.Sprintf(`{"username":%q,"password":%q}`, name, password)).Code
}

func (s *goneScene) create(name string) int {
	return s.do(http.MethodPost, "/api/v1/users", s.root, fmt.Sprintf(`{"username":%q,"password":"another password","role":"viewer","projects":[]}`, name)).Code
}

// A deleted person gets in by no way that they had.
func TestDeletedPersonGetsNoAccess(t *testing.T) {
	s := newGoneScene(t)
	for _, name := range []string{"ada", s.name} {
		for _, password := range []string{accountPassword, ""} {
			if code := s.signIn(name, password); code != http.StatusUnauthorized && code != http.StatusBadRequest {
				t.Errorf("sign-in of %q with %q: %d", name, password, code)
			}
		}
	}
	for what, token := range map[string]string{"session": s.session, "token": s.token} {
		if w := s.do(http.MethodGet, "/api/v1/projects", token, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("their %s: %d %s", what, w.Code, w.Body)
		}
	}
	if code, msg := s.use("/account", s.invitation, ann); code != http.StatusNotFound {
		t.Errorf("their invitation: %d %s", code, msg)
	}
	if code, msg := s.use("/password", s.link, `,"password":"chosen by ada"`); code != http.StatusNotFound {
		t.Errorf("their password link: %d %s", code, msg)
	}
}

// No list of users has them, and nobody can give them something.
func TestDeletedPersonIsInNoList(t *testing.T) {
	s := newGoneScene(t)
	members := "/api/v1/projects/" + s.here.id + "/members"
	for _, path := range []string{"/api/v1/users", members, "/api/v1/account-links"} {
		if w := s.do(http.MethodGet, path, s.root, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "ada") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	for _, c := range [][3]string{
		{http.MethodGet, "/api/v1/users/u-ada"},
		{http.MethodPatch, "/api/v1/users/u-ada", `{"role":"viewer"}`},
		{http.MethodPatch, "/api/v1/users/u-ada", `{"password":"another password"}`},
		{http.MethodDelete, "/api/v1/users/u-ada"},
		{http.MethodPost, "/api/v1/users/u-ada/password-link"},
		{http.MethodPost, members, `{"user_id":"u-ada","role":"viewer"}`},
		{http.MethodPost, members, `{"username":"` + s.name + `","role":"viewer"}`},
	} {
		if w := s.do(c[0], c[1], s.root, c[2]); w.Code != http.StatusNotFound && w.Code != http.StatusBadRequest {
			t.Errorf("%v: %d %s", c, w.Code, w.Body)
		}
	}
}

// Somebody new with the name has nothing of the one before.
func TestNewPersonInheritsNothing(t *testing.T) {
	s := newGoneScene(t)
	if code := s.create("ada"); code != http.StatusCreated {
		t.Fatal(code)
	}
	w := s.do(http.MethodPost, "/api/v1/auth/login", "", `{"username":"ada","password":"another password"}`)
	var in struct {
		Token string `json:"session_token"`
	}
	must(t, json.Unmarshal(w.Body.Bytes(), &in))
	if w.Code != http.StatusOK || in.Token == "" {
		t.Fatalf("sign-in, without a second factor: %d %s", w.Code, w.Body)
	}
	if code := s.signIn("ada", accountPassword); code != http.StatusUnauthorized {
		t.Errorf("sign-in with the old password: %d", code)
	}
	if w := s.do(http.MethodGet, "/api/v1/projects", in.Token, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), s.here.id) {
		t.Errorf("their projects: %d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodGet, "/api/v1/account/pat", in.Token, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "hosts:read") {
		t.Errorf("their tokens: %d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodGet, "/api/v1/users", in.Token, ""); w.Code != http.StatusForbidden {
		t.Errorf("the users with their role: %d %s", w.Code, w.Body)
	}
}

// The activity log keeps their name, with the mark, and finds them by it. What
// somebody new with the old name does is apart.
func TestHistoryNamesDeletedPerson(t *testing.T) {
	s := newGoneScene(t)
	activity.GetRecorder().Close() // writes what is waiting
	actors := func(name string) (found []string) {
		var page struct {
			Items []struct {
				Action    string
				ActorName string `json:"actor_name"`
			}
		}
		s.get(t, "/api/v1/activities?actor="+url.QueryEscape(name), s.root, &page)
		for _, a := range page.Items {
			found = append(found, a.Action+" "+a.ActorName)
		}
		return found
	}
	if got := actors(s.name); !slices.Contains(got, "user.invite "+s.name) {
		t.Errorf("what they did: %v", got)
	}
	if got := actors("ada"); len(got) > 0 {
		t.Errorf("what somebody else called ada did: %v", got)
	}
}

// Nobody new gets a name that looks like that of a deleted person. Who has had
// one since before signs in as ever.
func TestNameLikeThatOfDeletedPerson(t *testing.T) {
	s := newGoneScene(t)
	const name = "eve (deleted 0123abcd)"
	for _, n := range []string{name, s.name, "eve (Deleted 0123ABCD)"} {
		if code := s.create(n); code != http.StatusBadRequest {
			t.Errorf("a new user %q: %d", n, code)
		}
	}
	if code := s.create("eve (deleted)"); code != http.StatusCreated {
		t.Errorf("another name: %d", code)
	}
	s.accessServer.session(t, name, "viewer", "", "")
	if code := s.signIn(name, accountPassword); code != http.StatusOK {
		t.Errorf("sign-in with a name from before: %d", code)
	}
}
