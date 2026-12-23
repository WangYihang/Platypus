package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/objstore"
)

// kindTaskJSON is what a client reads of a plugin or upgrade task.
type kindTaskJSON struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	State   string         `json:"state"`
	RetryOf string         `json:"retry_of"`
	Codes   map[string]int `json:"codes"`
	Request map[string]any `json:"request"`
}

// taskRoutes serves e's plugin and upgrade routes and the bulk task
// routes over one runner, as the server wires them.
func (e *upgradeRouteEnv) taskRoutes(t *testing.T) {
	t.Helper()
	builds, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	f := e.a.fixture
	tasks := RegisterV2BulkRPCRoutes(r, e.a.svc, f.RBAC, nil)
	tasks.Builds = builds
	RegisterV1AgentPluginRoutes(r, NewAgentPluginsHandler(e.a.svc).WithMarketplace(e.h.catalog, e.h.fetcher).WithBulkTasks(tasks), f.RBAC)
	RegisterV1FleetUpgradeRoutes(r, NewFleetUpgradesHandler(f.DB, e.a.svc).WithBulkTasks(tasks), f.RBAC)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
}

func (e *upgradeRouteEnv) call(t *testing.T, method, path, body string, wantStatus int, out any) string {
	t.Helper()
	status, raw := e.do(t, method, "/api/v1/projects/"+e.project+path, body)
	if status != wantStatus {
		t.Fatalf("%s %s: %d %s, want %d", method, path, status, raw, wantStatus)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return string(raw)
}

func (e *upgradeRouteEnv) taskEnded(t *testing.T, id string) kindTaskJSON {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var got kindTaskJSON
		e.call(t, http.MethodGet, "/bulk_tasks/"+id, "", 200, &got)
		if got.State == "finished" {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("task %+v did not finish", got)
		}
	}
}

// A bulk plugin upgrade over REST as a task: 202 at once, the scope
// change to approve in the host list, and a retry that approves it. Where
// the build was fetched from is not stored.
func TestBulkTasksPluginOverREST(t *testing.T) {
	e := newUpgradeRouteEnv(t)
	e.taskRoutes(t)
	var task kindTaskJSON
	e.call(t, http.MethodPost, "/agents/bulk/upgrade_plugin",
		`{"agent_ids":["agent-upgrade"],"plugin_id":"com.example.x","version":"2.0.0","async":true}`, 202, &task)
	if task.Kind != "plugin_upgrade" {
		t.Fatalf("task = %+v", task)
	}
	done := e.taskEnded(t, task.ID)
	if done.Codes["needs_approval"] != 1 || done.Request["plugin_id"] != "com.example.x" || done.Request["version"] != "2.0.0" ||
		done.Request["publisher_key_id"] != e.pub.KeyID || done.Request["wasm_sha256"] == "" {
		t.Errorf("finished task = %+v", done)
	}
	raw := e.call(t, http.MethodGet, "/bulk_tasks/"+task.ID, "", 200, nil)
	if strings.Contains(raw, "example.test") {
		t.Errorf("the task names where the build came from: %s", raw)
	}
	var hosts struct {
		Hosts []struct {
			Code   string         `json:"code"`
			State  string         `json:"state"`
			Plugin map[string]any `json:"plugin"`
		} `json:"hosts"`
	}
	e.call(t, http.MethodGet, "/bulk_tasks/"+task.ID+"/hosts?code=needs_approval", "", 200, &hosts)
	if len(hosts.Hosts) != 1 || hosts.Hosts[0].State != "failed" || hosts.Hosts[0].Plugin["status"] != "needs_approval" ||
		hosts.Hosts[0].Plugin["from_version"] != "1.0.0" {
		t.Fatalf("hosts = %+v", hosts)
	}
	digest, _ := hosts.Hosts[0].Plugin["scope_change"].(map[string]any)["digest"].(string)
	e.call(t, http.MethodPost, "/bulk_tasks/"+task.ID+"/retry", `{"confirm_scope_change":true}`, 400, nil)
	var again kindTaskJSON
	e.call(t, http.MethodPost, "/bulk_tasks/"+task.ID+"/retry", `{"confirm_scope_change":true,"scope_digest":"`+digest+`"}`, 202, &again)
	if again.RetryOf != task.ID || again.Request["scope_digest"] != digest {
		t.Errorf("retry = %+v", again)
	}
	e.taskEnded(t, again.ID)
	if v := <-e.pushed; v != "2.0.0" {
		t.Errorf("pushed %s", v)
	}
	var host struct {
		State  string         `json:"state"`
		Plugin map[string]any `json:"plugin"`
		Result any            `json:"result"`
	}
	e.call(t, http.MethodGet, "/bulk_tasks/"+again.ID+"/hosts/0", "", 200, &host)
	if host.State != "succeeded" || host.Plugin["status"] != "installed" || host.Result != nil {
		t.Errorf("host = %+v", host)
	}
}

// An agent upgrade batch is a bulk task with the same id.
func TestBulkTasksAgentUpgradeOverREST(t *testing.T) {
	e := newUpgradeRouteEnv(t)
	e.taskRoutes(t)
	var batch upgradeBatchJSON
	e.call(t, http.MethodPost, "/agent_upgrades", `{"agent_ids":["agent-upgrade"],"target_version":"2.0.0"}`, 202, &batch)
	done := e.taskEnded(t, batch.ID)
	if done.Kind != "agent_upgrade" || done.Request["target_version"] != "2.0.0" {
		t.Errorf("task = %+v", done)
	}
	e.call(t, http.MethodGet, "/agent_upgrades/"+batch.ID, "", 200, &batch)
	if !batch.Done || len(batch.Items) != 1 {
		t.Errorf("batch = %+v", batch)
	}
	var list struct {
		Tasks []kindTaskJSON `json:"tasks"`
	}
	e.call(t, http.MethodGet, "/bulk_tasks?kind=agent_upgrade", "", 200, &list)
	if len(list.Tasks) != 1 || list.Tasks[0].ID != batch.ID {
		t.Errorf("list = %+v", list)
	}
}
