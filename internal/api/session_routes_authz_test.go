package api

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
)

// These routes only authenticate; their operations decide. The decisions and
// the refusals of the builtin roles must stay those of the role checks that
// the routes had before.

// setupSessionAuthzEnv is setupHostAuthzEnv's project, members and
// second project with the batch-6 routes mounted, a finished and a
// running recording in the project and a finished one in the other
// project. No agent is connected and no recording store is set up.
func setupSessionAuthzEnv(t *testing.T) (e *hostAuthzEnv, done, running, other string) {
	t.Helper()
	e = setupHostAuthzEnv(t)
	db := e.fixture.DB
	ctx := context.Background()
	svc := core.NewAgentLinkService()
	r := gin.New()
	RegisterV1ProjectSessionsRoutes(r, NewSessionsV2Handler(svc), e.fixture.RBAC)
	RegisterV1RecordingRoutes(r, NewRecordingsHandler(nil), e.fixture.RBAC)
	RegisterV2TerminalRoute(r, svc, e.fixture.RBAC, nil, share.NewHub())
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)

	for _, rec := range []*storage.TerminalRecording{
		{ID: "rec-done", ProjectID: e.fixture.ProjectID, HostID: e.hostID, Status: storage.RecordingStatusCompleted},
		{ID: "rec-running", ProjectID: e.fixture.ProjectID, HostID: e.hostID, Status: storage.RecordingStatusRecording},
		{ID: "rec-other", ProjectID: e.otherPID, HostID: e.otherHost, Status: storage.RecordingStatusCompleted},
	} {
		rec.Cols, rec.Rows, rec.FilePath, rec.StartedAt = 80, 24, rec.ID+".cast", time.Now().UTC()
		if err := db.TerminalRecordings().Create(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	return e, "rec-done", "rec-running", "rec-other"
}

func TestSessionTerminalRecordingRoutes_DenialsMatchMiddleware(t *testing.T) {
	e, done, running, other := setupSessionAuthzEnv(t)
	pid := e.fixture.ProjectID
	proj := "/api/v1/projects/" + pid
	recs := proj + "/recordings"
	notFound := `{"error":"recording not found"}`
	var cases []routeCase

	// Session lists: viewer.
	for _, p := range []string{proj + "/sessions", proj + "/hosts/" + e.hostID + "/sessions"} {
		cases = append(cases,
			routeCase{role: "viewer", method: "GET", path: p, status: 200},
			routeCase{role: "non-member", method: "GET", path: p, status: 403, want: deniedProjectRole},
			routeCase{role: "non-member", method: "GET", path: p + "?limit=junk", status: 403, want: deniedProjectRole},
			routeCase{role: "viewer", method: "GET", path: p + "?limit=junk", status: 400, want: `{"error":"limit must be a non-negative integer"}`},
			routeCase{role: "", method: "GET", path: p, status: 401},
		)
	}
	cases = append(cases,
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/sessions", status: 404, want: `{"error":"project not found"}`},
		routeCase{role: "viewer", method: "GET", path: proj + "/sessions?live=maybe", status: 400, want: `{"error":"live must be true or false"}`},
		routeCase{role: "viewer", method: "GET", path: proj + "/sessions?since=junk", status: 400, want: `{"error":"since must be RFC3339"}`},
		routeCase{role: "viewer", method: "GET", path: proj + "/sessions?live=true", status: 200},
		routeCase{role: "viewer", method: "GET", path: proj + "/hosts/" + e.otherHost + "/sessions", status: 404, want: `{"error":"host not found"}`},
		routeCase{role: "global-admin", method: "GET", path: proj + "/hosts/" + e.otherHost + "/sessions", status: 404, want: `{"error":"host not found"}`},
		routeCase{role: "viewer", method: "GET", path: proj + "/hosts/nope/sessions", status: 404, want: `{"error":"host not found"}`},
	)

	// Dispatch: operator.
	dispatch := proj + "/dispatch"
	cases = append(cases,
		routeCase{role: "viewer", method: "POST", path: dispatch, body: `{"command":"id"}`, status: 403, want: deniedProjectRole},
		routeCase{role: "viewer", method: "POST", path: dispatch, body: `{}`, status: 403, want: deniedProjectRole},
		routeCase{role: "non-member", method: "POST", path: dispatch, body: `{"command":"id"}`, status: 403, want: deniedProjectRole},
		routeCase{role: "", method: "POST", path: dispatch, body: `{"command":"id"}`, status: 401},
		routeCase{role: "operator", method: "POST", path: dispatch, body: `{"command":"id"}`, status: 200, want: `{"count":0,"results":[]}`},
		routeCase{role: "global-admin", method: "POST", path: dispatch, body: `{"command":"id"}`, status: 200, want: `{"count":0,"results":[]}`},
		routeCase{role: "operator", method: "POST", path: dispatch, body: `{}`, status: 400, want: `{"error":"command is required"}`},
		routeCase{role: "operator", method: "POST", path: dispatch, body: `junk`, status: 400, want: `{"error":"command is required"}`},
		routeCase{role: "global-admin", method: "POST", path: "/api/v1/projects/nope/dispatch", body: `{"command":"id"}`, status: 404, want: `{"error":"project not found"}`},
	)

	// Terminal: operator, agent in the project. No agent is connected.
	term := func(agent string) string { return proj + "/agents/" + agent + "/terminal/ws" }
	offline := "agent " + e.fixture.AgentID + " not connected"
	cases = append(cases,
		routeCase{role: "viewer", method: "GET", path: term(e.fixture.AgentID), status: 403, want: deniedProjectRole},
		routeCase{role: "non-member", method: "GET", path: term(e.fixture.AgentID), status: 403, want: deniedProjectRole},
		routeCase{role: "", method: "GET", path: term(e.fixture.AgentID), status: 401,
			want: `{"error":"missing or invalid websocket auth (Bearer header or Sec-WebSocket-Protocol)"}`},
		routeCase{role: "operator", method: "GET", path: term(e.fixture.AgentID), status: 404, want: offline},
		routeCase{role: "admin", method: "GET", path: term(e.fixture.AgentID), status: 404, want: offline},
		routeCase{role: "global-admin", method: "GET", path: term(e.fixture.AgentID), status: 404, want: offline},
		routeCase{role: "operator", method: "GET", path: term(e.otherAgent), status: 403, want: deniedAgent},
		routeCase{role: "global-admin", method: "GET", path: term(e.otherAgent), status: 403, want: deniedAgent},
		routeCase{role: "operator", method: "GET", path: term("ghost"), status: 403, want: deniedAgent},
		routeCase{role: "global-admin", method: "GET", path: term("ghost"), status: 404, want: `{"error":"agent not found"}`},
		routeCase{role: "viewer", method: "GET", path: term(e.otherAgent), status: 403, want: deniedProjectRole},
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/agents/" + e.fixture.AgentID + "/terminal/ws", status: 404, want: `{"error":"project not found"}`},
	)

	// Recording reads: viewer; another project's recording is not found.
	for _, sfx := range []string{"", "/cast", "/download_url"} {
		cases = append(cases,
			routeCase{role: "non-member", method: "GET", path: recs + "/" + done + sfx, status: 403, want: deniedProjectRole},
			routeCase{role: "", method: "GET", path: recs + "/" + done + sfx, status: 401},
			routeCase{role: "viewer", method: "GET", path: recs + "/" + other + sfx, status: 404, want: notFound},
			routeCase{role: "global-admin", method: "GET", path: recs + "/" + other + sfx, status: 404, want: notFound},
			routeCase{role: "viewer", method: "GET", path: recs + "/nope" + sfx, status: 404, want: notFound},
			routeCase{role: "non-member", method: "GET", path: recs + "/nope" + sfx, status: 403, want: deniedProjectRole},
		)
	}
	cases = append(cases,
		routeCase{role: "viewer", method: "GET", path: recs, status: 200},
		routeCase{role: "non-member", method: "GET", path: recs, status: 403, want: deniedProjectRole},
		routeCase{role: "non-member", method: "GET", path: recs + "?cursor=junk", status: 403, want: deniedProjectRole},
		routeCase{role: "viewer", method: "GET", path: recs + "?cursor=junk", status: 400, want: `{"error":"invalid cursor"}`},
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/recordings", status: 404, want: `{"error":"project not found"}`},
		routeCase{role: "", method: "GET", path: recs, status: 401},
		routeCase{role: "viewer", method: "GET", path: recs + "/" + done, status: 200},
		routeCase{role: "viewer", method: "GET", path: recs + "/" + done + "/cast", status: 503, want: `{"error":"recording disabled"}`},
		routeCase{role: "viewer", method: "GET", path: recs + "/" + running + "/cast", status: 409, want: `{"error":"recording still in progress"}`},
		routeCase{role: "operator", method: "GET", path: recs + "/" + done + "/download_url", status: 403, want: deniedProjectRole},
		routeCase{role: "operator", method: "GET", path: recs + "/" + done + "/cast_with_input", status: 403, want: deniedProjectRole},
		routeCase{role: "admin", method: "GET", path: recs + "/" + done + "/download_url", status: 503, want: `{"error":"recording disabled"}`},
		routeCase{role: "admin", method: "GET", path: recs + "/" + running + "/download_url", status: 409, want: `{"error":"recording still in progress"}`},
	)

	// Recording mutations: operator.
	for _, rt := range []struct{ method, sfx, body string }{
		{"PATCH", "", `{"title":"t"}`},
		{"DELETE", "", ""},
	} {
		cases = append(cases,
			routeCase{role: "viewer", method: rt.method, path: recs + "/" + done + rt.sfx, body: rt.body, status: 403, want: deniedProjectRole},
			routeCase{role: "non-member", method: rt.method, path: recs + "/" + done + rt.sfx, body: rt.body, status: 403, want: deniedProjectRole},
			routeCase{role: "", method: rt.method, path: recs + "/" + done + rt.sfx, body: rt.body, status: 401},
			routeCase{role: "operator", method: rt.method, path: recs + "/" + other + rt.sfx, body: rt.body, status: 404, want: notFound},
			routeCase{role: "global-admin", method: rt.method, path: recs + "/" + other + rt.sfx, body: rt.body, status: 404, want: notFound},
			routeCase{role: "viewer", method: rt.method, path: recs + "/" + other + rt.sfx, body: rt.body, status: 403, want: deniedProjectRole},
		)
	}
	cases = append(cases,
		routeCase{role: "operator", method: "PATCH", path: recs + "/" + done, body: `junk`, status: 400, want: `{"error":"invalid body"}`},
		routeCase{role: "operator", method: "PATCH", path: recs + "/" + done, body: `{"title":"renamed"}`, status: 200},
		routeCase{role: "operator", method: "DELETE", path: recs + "/" + running, status: 204},
		routeCase{role: "operator", method: "DELETE", path: recs + "/" + running, status: 404, want: notFound},
	)
	e.check(t, cases)

	// Another project's recordings are untouched by everything above.
	if rec, err := e.fixture.DB.TerminalRecordings().Get(context.Background(), other); err != nil || rec.Title != "" {
		t.Fatalf("other project's recording: %+v, %v", rec, err)
	}
}
