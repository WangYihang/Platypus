package access

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Somebody who loses the access keeps no open terminal: it ends within
// about a minute. Who keeps the access keeps the terminal.
func TestTerminalEndsWithTheAccess(t *testing.T) {
	t.Parallel()
	losses := map[string]func(project, member, token string) string{
		"removed from the project": func(project, member, _ string) string {
			return "/api/v1/projects/" + project + "/members/" + member
		},
		"deleted": func(_, member, _ string) string { return "/api/v1/users/" + member },
		"old secret ended": func(_, _, token string) string {
			return "/api/v1/account/pat/" + token + "/old_secret"
		},
		"signed out": func(_, _, _ string) string { return "" },
		"keeps it":   nil,
	}
	for name, loss := range losses {
		t.Run(name, func(t *testing.T) {
			s := newAgentServer(t) // before Parallel: it writes package variables
			t.Parallel()
			go serve(s.connect(t, s.here), func(h *v2pb.StreamHeader, st io.ReadWriteCloser) {
				if h.Type == v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN {
					_ = link.WriteFrame(st, &v2pb.ProcessOpenResponse{})
					_, _ = io.Copy(io.Discard, st)
				}
			})
			root, session := s.sessionOf(t, s.root.ID), s.session(t, "member", "viewer", s.here.id, "admin")
			must(t, s.db.Projects().AddMember(t.Context(), s.here.id, s.root.ID, "admin")) // a project keeps an admin
			var pat newSecret
			if name == "old secret ended" { // the terminal is root's
				must(t, json.Unmarshal(s.do(http.MethodPost, "/api/v1/account/pat", root, `{"name":"n","scopes":["hosts:exec"]}`).Body.Bytes(), &pat))
				session = pat.Token
			}
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			url := "ws" + strings.TrimPrefix(s.srv.URL, "http") + "/api/v1/projects/" + s.here.id + "/agents/" + s.here.host.AgentID + "/terminal/ws"
			var ws *websocket.Conn
			var err error
			for range 50 { // the link needs a moment to register
				ws, _, err = websocket.Dial(ctx, url, &websocket.DialOptions{ //nolint:bodyclose // closed with ws
					Subprotocols: []string{"tty"}, HTTPHeader: http.Header{"Authorization": {"Bearer " + session}},
					HTTPClient: &http.Client{Transport: &http.Transport{}},
				})
				if err == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			must(t, err)
			defer func() { _ = ws.CloseNow() }()
			must(t, ws.Write(ctx, websocket.MessageBinary, []byte(`1{"columns":80,"rows":24}`)))
			if _, _, err := ws.Read(ctx); err != nil {
				t.Fatalf("the terminal did not open: %v", err)
			}
			if loss == nil {
				members, err := s.db.AuthTokens().ListSessionsForUser(ctx, "u-member")
				must(t, err)
				soon := time.Now().Add(time.Hour)
				must(t, s.db.AuthTokens().TouchLastUsed(ctx, members[0].TokenID, "", "", &soon, time.Now()))
				short, cancel := context.WithTimeout(ctx, 40*time.Second) // two checks at least
				defer cancel()
				for err == nil {
					_, _, err = ws.Read(short)
				}
				if short.Err() == nil {
					t.Fatalf("closed although the access is still there: %v", err)
				}
				if members, err = s.db.AuthTokens().ListSessionsForUser(ctx, "u-member"); err != nil || time.Until(members[0].IdleExpiresAt) < 23*time.Hour {
					t.Errorf("the open terminal did not count as a use of the sign-in: %+v, %v", members[0], err)
				}
				return
			}
			if pat.TokenID != "" {
				s.do(http.MethodPost, "/api/v1/account/pat/"+pat.TokenID+"/secret", root, "")
			}
			if name == "signed out" {
				if w := s.do(http.MethodPost, "/api/v1/auth/logout", session, ""); w.Code >= 300 {
					t.Fatal(w.Code, w.Body)
				}
			} else if w := s.do(http.MethodDelete, loss(s.here.id, "u-member", pat.TokenID), root, ""); w.Code != http.StatusNoContent {
				t.Fatal(w.Code, w.Body)
			}
			for err == nil {
				_, _, err = ws.Read(ctx)
			}
			if ctx.Err() != nil {
				t.Fatal("still open 90 s after the access was lost")
			}
		})
	}
}
