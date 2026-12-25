package access

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// lockedBuffer takes log lines from any goroutine.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Every kind of secret the server is given or makes goes through it once.
// Afterwards none is in a log line, a span, the activity log, an answer to
// somebody else or, readable, in the database.
func TestSecretsStayWhereTheyBelong(t *testing.T) {
	knowServerKey(t)
	var logged lockedBuffer
	log.SetLevel("debug")
	log.SetHandler(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { log.SetLevel("info"); must(t, log.Init(log.FileConfig{})) })
	spans := tracetest.NewInMemoryExporter()
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(before) })

	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	secrets := map[string]string{
		"password": "canary-password-1", "new password": "canary-password-2", "wrong password": "canary-password-3",
		"bootstrap secret": "canary-bootstrap", "bad token": "canary-bad-token", "project secret": "canary-project-secret",
		"channel address": "canary-channel-url", "channel signing key": "canary-signing-key",
	}
	call := func(method, path, token string, body any) map[string]any {
		t.Helper()
		b, err := json.Marshal(body)
		must(t, err)
		w := s.do(method, path, token, string(b))
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		out["status"] = w.Code
		return out
	}
	// keep remembers a secret that the server made. An id.secret token
	// shows its id; the rest is the secret.
	keep := func(name, field string, answer map[string]any) string {
		t.Helper()
		full, _ := answer[field].(string)
		if full == "" {
			t.Fatalf("no %s: %v", name, answer)
		}
		_, secret, found := strings.Cut(full, ".")
		if !found {
			secret = full
		}
		secrets[name] = secret
		return full
	}
	project := "/api/v1/projects/" + s.here.id

	login := func(password string) map[string]any {
		return call(http.MethodPost, "/api/v1/auth/login", "", map[string]any{"username": "canary-user", "password": password})
	}
	call(http.MethodPost, "/api/v1/users", root, map[string]any{"username": "canary-user", "password": secrets["password"], "projects": []any{}, "role": "viewer"})
	login(secrets["wrong password"])
	session := keep("session token", "session_token", login(secrets["password"]))
	call(http.MethodPatch, "/api/v1/auth/password", session, map[string]any{"old_password": secrets["password"], "new_password": secrets["new password"]})
	keep("second session token", "session_token", login(secrets["new password"]))
	s.plantSecondFactor(t, keep("third session token", "session_token", login(secrets["new password"])), secrets)
	call(http.MethodPost, "/api/v1/auth/bootstrap", "", map[string]any{"secret": secrets["bootstrap secret"], "username": "x", "password": secrets["wrong password"]})
	call(http.MethodGet, "/api/v1/info", secrets["bad token"], nil)
	call(http.MethodGet, "/notify?ticket="+secrets["bad token"], "", nil)
	keep("access token", "token", call(http.MethodPost, "/api/v1/account/pat", root, map[string]any{"name": "ci", "scopes": []string{"hosts:read"}, "ttl_seconds": 3600}))
	keep("new secret of a token", "token", call(http.MethodPost, "/api/v1/account/pat/"+tokenIDOf(t, s.token(t, s.root.ID, "hosts:read"))+"/secret", root, map[string]any{}))
	ticket := keep("ticket", "ticket", call(http.MethodPost, "/api/v1/ws/ticket", root, nil))
	call(http.MethodGet, "/notify?ticket="+ticket, "", nil)
	s.givesPluginSecret(t, root, call(http.MethodPost, project+"/secrets", root, map[string]any{"name": "db", "value": secrets["project secret"]}), secrets["project secret"])
	channel := call(http.MethodPost, project+"/alert_channels", root, map[string]any{"name": "hook", "kind": "json", "settings": map[string]string{
		"url": "https://1.1.1.1/" + secrets["channel address"], "signing_key": secrets["channel signing key"], // nothing is sent there
	}})
	if channel["status"] != http.StatusCreated {
		t.Fatalf("no channel: %v", channel)
	}
	keep("enrollment token", "token", call(http.MethodPost, project+"/pat-tokens", root, map[string]any{"description": "d"}))
	joinKey, err := joinkey.Parse(keep("join key", "text", call(http.MethodPost, project+"/join-keys", root, map[string]any{"server_endpoint": "localhost:443", "include_server": true})))
	must(t, err)
	_, secrets["token in the join key"], _ = strings.Cut(joinKey.Token, ".")
	install := keep("install link", "download_token", call(http.MethodPost, project+"/install-artifacts", root, map[string]any{"server_endpoint": "localhost:443"}))
	call(http.MethodGet, "/api/v1/install/"+install, "", nil)
	invitation := keep("invitation", "secret", call(http.MethodPost, "/api/v1/account-links", root, map[string]any{"recipient": "Ann", "role": "viewer"}))
	call(http.MethodPost, "/api/v1/auth/link", "", map[string]any{"secret": invitation})
	call(http.MethodPost, "/api/v1/auth/link/account", "", map[string]any{"secret": invitation, "username": "ann", "password": secrets["password"]})
	canary, err := s.db.Users().GetByUsername(t.Context(), "canary-user")
	must(t, err)
	password := keep("password link", "secret", call(http.MethodPost, "/api/v1/users/"+canary.ID+"/password-link", root, nil))
	call(http.MethodPost, "/api/v1/auth/link", "", map[string]any{"secret": password})
	preview := keep("preview link", "token", call(http.MethodPost, project+"/agents/"+s.here.host.AgentID+"/fs/preview-token", root, map[string]any{"path": "/a.mp4"}))
	call(http.MethodGet, project+"/agents/"+s.here.host.AgentID+"/fs/read?path=/a.mp4&exp=1&preview_token="+preview, "", nil)

	places := map[string]string{"log": logged.String(), "database": s.dump(t)}
	var traced strings.Builder
	for _, sp := range spans.GetSpans() {
		fmt.Fprintf(&traced, "%s %v %v %v\n", sp.Name, sp.Attributes, sp.Events, sp.Status)
	}
	places["traces"] = traced.String()
	for _, path := range []string{"/api/v1/activities?limit=200", "/api/v1/users", "/api/v1/account-links", "/api/v1/account/pat", "/api/v1/auth/sessions", "/api/v1/admin/settings", project + "/secrets", project + "/alert_channels", project + "/pat-tokens", project + "/join-keys", project + "/install-artifacts"} {
		w := s.do(http.MethodGet, path, root, "")
		if w.Code != http.StatusOK {
			t.Errorf("%s: %d", path, w.Code)
		}
		places[path] = w.Body.String()
	}
	for place, text := range places {
		for name, secret := range secrets {
			if strings.Contains(text, secret) {
				i := strings.Index(text, secret)
				t.Errorf("%s has the %s: ...%s", place, name, text[max(0, i-120):i+len(secret)])
			}
		}
	}
	// The places are the right ones: what is no secret is there.
	for place, want := range map[string]string{"log": "msg", "traces": "/api/v1/auth/login", "database": "canary-user", "/api/v1/users": "canary-user"} {
		if !strings.Contains(places[place], want) {
			t.Errorf("%s has no %q", place, want)
		}
	}
}

// givesPluginSecret chooses the secret for a plugin on a host, which gets its
// value; the answers do not have it.
func (s *accessServer) givesPluginSecret(t *testing.T, root string, created map[string]any, value string) {
	t.Helper()
	const id, field = "com.example.canary", "/password"
	// Not through the server, which would go on preparing the host, and logging,
	// after the test has put back the log.
	near, far := net.Pipe()
	ready := make(chan *link.Session, 1)
	go func() {
		srv, err := link.NewServerSession(near)
		if err != nil {
			t.Error(err)
		}
		ready <- srv
	}()
	sess, err := link.NewClientSession(far)
	must(t, err)
	srv := <-ready
	t.Cleanup(func() { _, _ = sess.Close(), srv.Close() })
	s.links.Register(s.here.host.AgentID, srv)
	must(t, s.db.Hosts().Approve(t.Context(), s.here.host.ID, s.root.ID, "", time.Now()))
	must(t, s.db.Hosts().SetAgentSupport(t.Context(), s.here.host.AgentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeaturePluginSettings}}))
	given := make(chan string, 8)
	go serve(sess, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		var req v2pb.PluginMgmtRequest
		if hdr.GetType() != v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT || proto.Unmarshal(hdr.GetMetadata(), &req) != nil {
			return
		}
		answer := &v2pb.PluginMgmtResponse{}
		switch {
		case req.GetList() != nil:
			answer.Result = &v2pb.PluginMgmtResponse_List{List: &v2pb.PluginListResponse{Plugins: []*v2pb.PluginInfo{{
				Id: id, Version: "1.0.0", Enabled: true, ConfigSchemaJson: []byte(`{"type":"object"}`), ConfigSecretFields: []string{field},
			}}}}
		case req.GetConfigure() != nil:
			given <- string(req.GetConfigure().GetConfigJson())
			answer.Result = &v2pb.PluginMgmtResponse_Configure{Configure: &v2pb.PluginConfigureResponse{}}
		default:
			return
		}
		_ = link.WriteFrame(stream, answer)
	})
	path := "/api/v1/projects/" + s.here.id + "/agents/" + s.here.host.AgentID + "/plugins/" + id + "/settings"
	var shown struct{ Digest string }
	must(t, json.Unmarshal(s.do(http.MethodGet, path, root, "").Body.Bytes(), &shown))
	body, err := json.Marshal(map[string]any{"digest": shown.Digest, "settings": map[string]any{"password": map[string]any{"$secret": created["secret_id"]}}})
	must(t, err)
	for _, method := range []string{http.MethodPut, http.MethodGet} {
		w := s.do(method, path, root, string(body))
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), value) || strings.Contains(w.Body.String(), "not_sent") {
			t.Fatalf("%s the settings of a plugin: %d %s", method, w.Code, w.Body)
		}
	}
	select {
	case got := <-given:
		if want := `{"password":"` + value + `"}`; got != want {
			t.Errorf("the host got %s; want %s", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Error("the host got no settings")
	}
}

// dump is every value in the database.
func (s *accessServer) dump(t *testing.T) string {
	t.Helper()
	tables := `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE '%_fts%'`
	if s.db.Dialect.Name() == "postgres" {
		tables = `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema()`
	}
	var b strings.Builder
	for _, table := range s.column(t, tables) {
		rows, err := s.db.QueryContext(t.Context(), `SELECT * FROM "`+table+`"`)
		must(t, err)
		cols, err := rows.Columns()
		must(t, err)
		for rows.Next() {
			vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			must(t, rows.Scan(ptrs...))
			for i, v := range vals {
				fmt.Fprintf(&b, "%s.%s=%s\n", table, cols[i], v)
			}
		}
		must(t, rows.Err())
		must(t, rows.Close())
	}
	return b.String()
}

func (s *accessServer) column(t *testing.T, query string) []string {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), query)
	must(t, err)
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		must(t, rows.Scan(&v))
		out = append(out, v)
	}
	must(t, rows.Err())
	return out
}
