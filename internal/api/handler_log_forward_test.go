package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// logForwardSetup wires the projects and host-logs routes over one DB
// and one hub, recording the level pushes the projects handler makes.
func logForwardSetup(t *testing.T) (*gin.Engine, *storage.DB, *logingest.Hub, *[]logfwd.Level) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	rbac := NewRBAC(db, NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second)))
	hub := logingest.New(logingest.Options{}, func(context.Context, logingest.Labels, *v2pb.LogRecord) {})
	var pushed []logfwd.Level
	projects := NewProjectsHandler(db).WithLogForwardNotifier(func(_ string, l logfwd.Level) { pushed = append(pushed, l) })
	r := gin.New()
	RegisterV1ProjectsRoutes(r, projects, rbac)
	RegisterV1HostLogsRoutes(r, NewHostLogsHandler(db, hub), rbac)
	return r, db, hub, &pushed
}

func TestProjects_LogForwardLevel(t *testing.T) {
	r, db, _, pushed := logForwardSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)

	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID, tok, nil)
	var got projectResponse
	_ = json.NewDecoder(w.Body).Decode(&got)
	if got.LogForwardLevel != "warn" {
		t.Fatalf("default level %q, want warn", got.LogForwardLevel)
	}

	w = probeReqWithPath(r, "PATCH", "/api/v1/projects/"+proj.ID, tok, map[string]any{"log_forward_level": "debug"})
	if w.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	_ = json.NewDecoder(w.Body).Decode(&got)
	if got.LogForwardLevel != "debug" || len(*pushed) != 1 || (*pushed)[0] != logfwd.LevelDebug {
		t.Fatalf("level %q, pushed %v", got.LogForwardLevel, *pushed)
	}
	// The AI-summary opt-in is untouched by a level-only PATCH.
	if got.AISummariesEnabled {
		t.Error("ai_summaries_enabled flipped")
	}

	w = probeReqWithPath(r, "PATCH", "/api/v1/projects/"+proj.ID, tok, map[string]any{"log_forward_level": "trace"})
	if w.Code != http.StatusBadRequest || len(*pushed) != 1 {
		t.Fatalf("invalid level: %d, pushed %v", w.Code, *pushed)
	}
	w = probeReqWithPath(r, "PATCH", "/api/v1/projects/missing", tok, map[string]any{"log_forward_level": "off"})
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing project: %d", w.Code)
	}
}

func TestHostLogs_RecentWindow(t *testing.T) {
	r, db, hub, _ := logForwardSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	other := seedProjectForAPITest(t, db, "other", admin)
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	ctx := context.Background()
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m-1", Fingerprint: "fp-1", Hostname: "alpha", OS: "linux",
		SeenAt: time.Now().UTC(), AgentID: "agent-1", BuildVersion: "1.0.0",
	})
	if err != nil {
		t.Fatal(err)
	}

	// An agent without the capability: an empty window, supported=false,
	// and nothing breaks.
	body := getHostLogs(t, r, tok, "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/logs")
	if body.Forwarding.Supported || body.Forwarding.Streaming || len(body.Entries) != 0 || body.Forwarding.Level != "warn" {
		t.Fatalf("legacy agent: %+v", body)
	}

	if err := db.Hosts().SetAgentSupport(ctx, "agent-1", &plugincompat.Advertisement{Features: []string{plugincompat.FeatureLogForward}}); err != nil {
		t.Fatal(err)
	}
	agent, srv := net.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- hub.Serve(ctx, srv, logingest.Labels{ProjectID: proj.ID, AgentID: "agent-1"}, logfwd.LevelWarn)
	}()
	var ctl v2pb.LogForwardControl
	if err := link.ReadFrame(agent, &ctl); err != nil {
		t.Fatal(err)
	}
	if err := link.WriteFrame(agent, &v2pb.LogBatch{Records: []*v2pb.LogRecord{
		{Message: "agent warning", Level: v2pb.LogLevel_LOG_LEVEL_WARN},
		{Message: "plugin error", Level: v2pb.LogLevel_LOG_LEVEL_ERROR, Source: v2pb.LogSource_LOG_SOURCE_PLUGIN, PluginId: "com.example.p"},
	}}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(hub.Recent("agent-1", logingest.Query{})) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	body = getHostLogs(t, r, tok, "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/logs?plugin=com.example.p")
	if !body.Forwarding.Supported || !body.Forwarding.Streaming || len(body.Entries) != 1 || body.Entries[0].Message != "plugin error" {
		t.Fatalf("plugin filter: %+v", body)
	}
	body = getHostLogs(t, r, tok, "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/logs?limit=1")
	if len(body.Entries) != 1 || body.Entries[0].Message != "plugin error" {
		t.Fatalf("limit keeps the newest: %+v", body.Entries)
	}

	// Another project's URL cannot read this host.
	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+other.ID+"/hosts/"+host.ID+"/logs", tok, nil)
	if w.Code != http.StatusNotFound {
		t.Errorf("cross-project read: %d", w.Code)
	}
	_ = agent.Close()
	<-done
}

func TestHostLogs_ViewerForbidden(t *testing.T) {
	r, db, _, _ := logForwardSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	viewer := seedUserForAPITest(t, db, "vera", user.RoleViewer)
	if err := db.Projects().AddMember(context.Background(), proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	tok := mintBearerForUserID(t, db, viewer.ID, user.RoleViewer)
	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts/h/logs", tok, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer: %d", w.Code)
	}
}

func getHostLogs(t *testing.T, r http.Handler, tok, path string) hostLogsResponse {
	t.Helper()
	w := probeReqWithPath(r, "GET", path, tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, w.Code, w.Body.String())
	}
	var body hostLogsResponse
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

// The agent link serves STREAM_TYPE_LOG_FORWARD into the hub with the
// project's level; without a hub it refuses the stream in the shape
// agents read as "stop forwarding".
func TestAgentLink_LogForwardStream(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().SetLogForwardLevel(context.Background(), proj.ID, "info"); err != nil {
		t.Fatal(err)
	}
	id := linkIdentity{agentID: "agent-1", projectID: proj.ID}
	hdr := &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_LOG_FORWARD}

	t.Run("no hub refuses", func(t *testing.T) {
		agent, srv := net.Pipe()
		go (&AgentLinkHandler{}).dispatchStream(context.Background(), id, hdr, srv)
		var ctl v2pb.LogForwardControl
		if err := link.ReadFrame(agent, &ctl); err != nil || ctl.GetRejectCode() != "unsupported_type" {
			t.Fatalf("control = %v, %v", &ctl, err)
		}
	})

	t.Run("hub serves at the project level", func(t *testing.T) {
		hub := logingest.New(logingest.Options{}, func(context.Context, logingest.Labels, *v2pb.LogRecord) {})
		h := (&AgentLinkHandler{}).WithDB(db).WithLogHub(hub)
		agent, srv := net.Pipe()
		go h.dispatchStream(context.Background(), id, hdr, srv)
		var ctl v2pb.LogForwardControl
		if err := link.ReadFrame(agent, &ctl); err != nil {
			t.Fatal(err)
		}
		if got := logfwd.LevelFromConfig(ctl.GetConfig()); got != logfwd.LevelInfo {
			t.Fatalf("level %q, want the project's info", got)
		}
		_ = agent.Close()
	})

	t.Run("other agent streams still refused", func(t *testing.T) {
		agent, srv := net.Pipe()
		go (&AgentLinkHandler{}).dispatchStream(context.Background(), id, &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_EVENT}, srv)
		var rej v2pb.StreamReject
		if err := link.ReadFrame(agent, &rej); err != nil || rej.GetCode() != "unsupported_type" {
			t.Fatalf("reject = %v, %v", &rej, err)
		}
	})
}
