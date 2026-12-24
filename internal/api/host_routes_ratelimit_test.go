package api

import (
	"fmt"
	"testing"
	"time"
)

// REST rate limiting happens inside the operation chain (trace → audit
// → authorize → rate_limit → run), not in route middleware: a refused
// caller gets its 403 and is not charged, and an allowed request is
// charged exactly once.
func TestRESTRateLimit_AfterAuthorizationAndOnce(t *testing.T) {
	e := setupHostAuthzEnv(t)
	throttle := e.fixture.RBAC.RPCThrottle()
	at := time.Unix(1_700_000_000, 0)
	throttle.now = func() time.Time { return at } // no refill
	throttle.cfg.burst = 2

	pid := e.fixture.ProjectID
	agent := "/api/v1/projects/" + pid + "/agents/" + e.fixture.AgentID
	foreign := "/api/v1/projects/" + pid + "/agents/" + e.otherAgent
	bulk := "/api/v1/projects/" + pid + "/agents/bulk"
	exec := `{"command":"id"}`
	const limited = `{"error":"rpc rate limit exceeded — slow down"}`

	// Refused calls, however many, cost nothing and are never 429.
	e.check(t, []routeCase{
		{role: "viewer", method: "POST", path: agent + "/exec", body: exec, status: 403, want: deniedProjectRole},
		{role: "viewer", method: "POST", path: agent + "/exec", body: exec, status: 403, want: deniedProjectRole},
		{role: "viewer", method: "DELETE", path: agent + "/fs/remove?path=/tmp/x", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "POST", path: bulk + "/exec", body: fmt.Sprintf(`{"agent_ids":[%q],"command":"id"}`, e.fixture.AgentID), status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: foreign + "/exec", body: exec, status: 403, want: deniedAgent},
		{role: "operator", method: "POST", path: foreign + "/fs/mkdir?path=/tmp/x", status: 403, want: deniedAgent},
		{role: "operator", method: "POST", path: bulk + "/sys_info", body: fmt.Sprintf(`{"agent_ids":[%q]}`, e.otherAgent),
			status: 403, want: fmt.Sprintf(`{"error":"agent %s not in project %s"}`, e.otherAgent, pid)},
	})
	if n := len(throttle.keys); n != 0 {
		t.Fatalf("refused calls created %d rate-limit buckets", n)
	}

	// Two allowed calls fit a burst of two only if each is charged
	// once (the agent is offline: allowed, then 404).
	e.check(t, []routeCase{
		{role: "operator", method: "POST", path: agent + "/exec", body: exec, status: 404, want: "agent " + e.fixture.AgentID + " not connected"},
		{role: "operator", method: "DELETE", path: agent + "/fs/remove?path=/tmp/x", status: 404},
		{role: "operator", method: "POST", path: agent + "/fs/mkdir?path=/tmp/x", status: 429, want: limited},
		{role: "operator", method: "POST", path: bulk + "/exec", body: fmt.Sprintf(`{"agent_ids":[%q],"command":"id"}`, e.fixture.AgentID), status: 429, want: limited},
		{role: "operator", method: "POST", path: "/api/v1/projects/" + pid + "/hosts/" + e.hostID + "/env/refresh", status: 429, want: limited},
	})

	// Out of budget, a refused call is still refused for its reason.
	e.check(t, []routeCase{
		{role: "operator", method: "POST", path: foreign + "/exec", body: exec, status: 403, want: deniedAgent},
		{role: "operator", method: "POST", path: "/api/v1/projects/" + pid + "/agent_upgrades", body: fmt.Sprintf(`{"agent_ids":[%q]}`, e.fixture.AgentID), status: 403, want: deniedProjectRole},
	})
	// Reads are not rate limited.
	e.check(t, []routeCase{
		{role: "operator", method: "GET", path: agent + "/fs/list?path=/", status: 404},
		{role: "operator", method: "GET", path: agent + "/sys", status: 404},
	})
}
