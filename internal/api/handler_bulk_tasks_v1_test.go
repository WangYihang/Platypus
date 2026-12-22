package api

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// bulkTaskJSON is what a client reads of a bulk task.
type bulkTaskJSON struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Title   string         `json:"title"`
	State   string         `json:"state"`
	Hosts   int            `json:"hosts"`
	Counts  map[string]int `json:"counts"`
	RetryOf string         `json:"retry_of"`
	Request map[string]any `json:"request"`
}

// tasksCall sends one request to the bulk_tasks routes and decodes the
// answer into out.
func (e *bulkRPCEnv) tasksCall(t *testing.T, method, suffix, body string, wantStatus int, out any) string {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+"/api/v1/projects/"+e.projectID+suffix, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d (%s), want %d", method, suffix, resp.StatusCode, raw, wantStatus)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: %v in %s", method, suffix, err, raw)
		}
	}
	return string(raw)
}

func (e *bulkRPCEnv) finishedTask(t *testing.T, id string) bulkTaskJSON {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var got bulkTaskJSON
		e.tasksCall(t, http.MethodGet, "/bulk_tasks/"+id, "", 200, &got)
		if got.State == "finished" {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("task %+v did not finish", got)
		}
	}
}

// An async bulk command answers 202 with its task; the task's routes
// then show it, its hosts and the row a synchronous call returns, and
// can retry and cancel it.
func TestBulkTasksOverREST(t *testing.T) {
	env := setupBulkRPC(t, []string{"a1", "a2"}, func(id string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		code := int32(0)
		if id == "a2" {
			code = 4
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{
			ExitCode: code, Stdout: []byte(strings.Repeat("x", 20000)), Stderr: []byte(req.GetExec().GetEnv()["TOKEN"]),
		}}}
	})
	var task bulkTaskJSON
	raw := env.tasksCall(t, http.MethodPost, "/agents/bulk/exec",
		`{"agent_ids":["a1","a2"],"command":"sh","args":["-c","id"],"env":{"TOKEN":"s3cret"},"async":true}`, 202, &task)
	if task.ID == "" || task.Kind != "exec" || task.Title != "sh -c id" || task.Hosts != 2 || strings.Contains(raw, "s3cret") {
		t.Fatalf("202 body = %s", raw)
	}
	got := env.finishedTask(t, task.ID)
	if got.Counts["succeeded"] != 1 || got.Counts["failed"] != 1 || got.Counts["queued"] != 0 {
		t.Errorf("counts = %v", got.Counts)
	}
	if want := (map[string]any{"command": "sh", "args": []any{"-c", "id"}, "timeout_ms": 30000.0, "env_names": []any{"TOKEN"}}); !reflect.DeepEqual(got.Request, want) {
		t.Errorf("request = %v, want %v", got.Request, want)
	}

	var list struct {
		Tasks      []bulkTaskJSON `json:"tasks"`
		NextCursor string         `json:"next_cursor"`
	}
	env.tasksCall(t, http.MethodGet, "/bulk_tasks?kind=exec", "", 200, &list)
	if len(list.Tasks) != 1 || list.Tasks[0].ID != task.ID || list.Tasks[0].Request != nil {
		t.Errorf("list = %+v", list)
	}
	env.tasksCall(t, http.MethodGet, "/bulk_tasks?active=true", "", 200, &list)
	if len(list.Tasks) != 0 {
		t.Errorf("active = %+v", list)
	}
	env.tasksCall(t, http.MethodGet, "/bulk_tasks?limit=x", "", 400, nil)

	var hosts struct {
		Hosts []struct {
			Seq     int    `json:"seq"`
			AgentID string `json:"agent_id"`
			State   string `json:"state"`
			Code    string `json:"code"`
		} `json:"hosts"`
	}
	raw = env.tasksCall(t, http.MethodGet, "/bulk_tasks/"+task.ID+"/hosts?state=failed", "", 200, &hosts)
	if len(hosts.Hosts) != 1 || hosts.Hosts[0].AgentID != "a2" || hosts.Hosts[0].Code != "exit_nonzero" || strings.Contains(raw, "stdout") {
		t.Errorf("failed hosts = %s", raw)
	}

	// The stored row is the row the synchronous call returns.
	var host struct {
		Hostname string         `json:"hostname"`
		Result   BulkExecResult `json:"result"`
	}
	env.tasksCall(t, http.MethodGet, "/bulk_tasks/"+task.ID+"/hosts/1", "", 200, &host)
	var sync BulkExecResponse
	env.tasksCall(t, http.MethodPost, "/agents/bulk/exec", `{"agent_ids":["a2"],"command":"sh","env":{"TOKEN":"s3cret"}}`, 200, &sync)
	if !reflect.DeepEqual(host.Result, sync.Results[0]) || host.Result.ExitCode != 4 || !host.Result.StdoutTruncated || host.Hostname != "host-a2" {
		t.Errorf("stored row = %+v\nsync row = %+v", host.Result, sync.Results[0])
	}
	env.tasksCall(t, http.MethodGet, "/bulk_tasks/"+task.ID+"/hosts/9", "", 404, nil)

	if raw = env.tasksCall(t, http.MethodPost, "/bulk_tasks/"+task.ID+"/retry", "", 409, nil); !strings.Contains(raw, "send it again") {
		t.Errorf("retry of a command with environment values = %s", raw)
	}
	env.tasksCall(t, http.MethodPost, "/agents/bulk/exec", `{"agent_ids":["a1","a2"],"command":"id","async":true}`, 202, &task)
	env.finishedTask(t, task.ID)
	env.tasksCall(t, http.MethodPost, "/bulk_tasks/"+task.ID+"/retry", `{"states":"failed"}`, 400, nil)
	env.tasksCall(t, http.MethodPost, "/bulk_tasks/"+task.ID+"/retry", `{"states":["succeeded"]}`, 400, nil)
	var again bulkTaskJSON
	env.tasksCall(t, http.MethodPost, "/bulk_tasks/"+task.ID+"/retry", "", 202, &again)
	if again.RetryOf != task.ID || again.Hosts != 1 {
		t.Errorf("retry = %+v", again)
	}
	env.finishedTask(t, again.ID)
	env.tasksCall(t, http.MethodPost, "/bulk_tasks/"+task.ID+"/cancel", "", 200, &got)
	if got.State != "finished" || got.Counts["cancelled"] != 0 {
		t.Errorf("cancel of a finished task = %+v", got)
	}
	env.tasksCall(t, http.MethodGet, "/bulk_tasks/nope", "", 404, nil)
}

// Bulk tasks need a session like every other route.
func TestBulkTasksNeedAuth(t *testing.T) {
	env := setupBulkRPC(t, []string{"a1"}, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse { return &v2pb.RpcResponse{} })
	env.token = "nope"
	for _, call := range []string{"GET ", "GET /x", "GET /x/hosts", "GET /x/hosts/0", "POST /x/cancel", "POST /x/retry"} {
		method, path, _ := strings.Cut(call, " ")
		env.tasksCall(t, method, "/bulk_tasks"+path, "", 401, nil)
	}
}
