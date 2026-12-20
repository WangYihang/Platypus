package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
)

// Deliberate changes of the host route migration (#441): checks the
// removed middleware did not make.
func TestHostRoutes_ProjectChecksAddedByOperations(t *testing.T) {
	e := setupHostAuthzEnv(t)
	pid := e.fixture.ProjectID
	foreignHost := "/api/v1/projects/" + pid + "/hosts/" + e.otherHost
	notFound := `{"error":"host not found"}`
	e.check(t, []routeCase{
		// Approve / reject / archive / restore took any host id under
		// a project the caller administered.
		{role: "admin", method: "POST", path: foreignHost + "/approve", status: 404, want: notFound},
		{role: "admin", method: "POST", path: foreignHost + "/reject", status: 404, want: notFound},
		{role: "admin", method: "DELETE", path: foreignHost, status: 404, want: notFound},
		{role: "admin", method: "POST", path: foreignHost + "/restore", status: 404, want: notFound},
		// Machine history read any host's samples.
		{role: "viewer", method: "GET", path: "/api/v1/projects/" + pid + "/topology/machines/" + e.otherHost + "/stats", status: 404, want: notFound},
		// The single-agent upgrade did not check the agent's project.
		{role: "admin", method: "POST", path: "/api/v1/projects/" + pid + "/agents/" + e.otherAgent + "/upgrade", status: 403, want: deniedAgent},
	})
	h, err := e.fixture.DB.Hosts().GetByID(context.Background(), e.otherHost)
	if err != nil || h.ArchivedAt != nil || h.ApprovalStatus == "rejected" {
		t.Fatalf("host of another project changed: %+v %v", h, err)
	}
}

// TestHostRoutes_ParityWithOperations checks the REST routes answer
// with the status of the operation they adapt, for every role, on an
// agent and a host of the project and of another one.
func TestHostRoutes_ParityWithOperations(t *testing.T) {
	e := setupHostAuthzEnv(t)
	ops := operations.New(operations.Deps{DB: e.fixture.DB, Links: core.NewAgentLinkService()})
	pid := e.fixture.ProjectID
	ctx := context.Background()
	status := func(err error) int {
		if err == nil {
			return http.StatusOK
		}
		return operations.HTTPStatus(err)
	}
	for role, tok := range e.tokens {
		p, reason, err := NewTokenVerifier(e.fixture.DB, optoken.NewCache(8, time.Minute)).Verify(ctx, tok)
		if err != nil || reason != "success" {
			t.Fatalf("%s: verify %s %v", role, reason, err)
		}
		caller := &operations.Caller{Principal: authzPrincipal(p), Origin: operations.OriginREST}
		for _, tc := range []struct{ agent, host string }{{e.fixture.AgentID, e.hostID}, {e.otherAgent, e.otherHost}} {
			agentTarget := operations.HostTarget{Project: pid, AgentID: tc.agent}
			hostTarget := operations.HostTarget{Project: pid, HostID: tc.host}
			_, sysErr := ops.AgentSysInfo.Do(ctx, caller, &operations.SysInfoRequest{HostTarget: agentTarget})
			_, bulkErr := ops.BulkSysInfo.Do(ctx, caller, &operations.BulkSysInfoRequest{
				BulkRequest: operations.BulkRequest{Project: pid, Agents: []string{tc.agent}},
			})
			_, proofErr := ops.GetControlProof.Do(ctx, caller, &operations.GetHostRequest{HostTarget: hostTarget})
			_, pendingErr := ops.ListPendingHosts.Do(ctx, caller, &operations.ProjectRequest{Project: pid})
			for _, c := range []struct {
				method, path, body string
				opErr              error
			}{
				{"GET", "/api/v1/projects/" + pid + "/agents/" + tc.agent + "/sys", "", sysErr},
				{"POST", "/api/v1/projects/" + pid + "/agents/bulk/sys_info", `{"agent_ids":["` + tc.agent + `"]}`, bulkErr},
				{"GET", "/api/v1/projects/" + pid + "/hosts/" + tc.host + "/control-proof", "", proofErr},
				{"GET", "/api/v1/projects/" + pid + "/hosts/pending", "", pendingErr},
			} {
				got, body := e.call(t, role, c.method, c.path, c.body)
				if want := status(c.opErr); got != want {
					t.Errorf("%s %s %s: REST %d %s, operation %d (%v)", role, c.method, c.path, got, body, want, c.opErr)
				}
			}
		}
	}
}
