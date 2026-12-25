package access

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// taskWithBoth stores a task on the host that Li sees and on the hidden one, each
// in state.
func (s *limitScene) taskWithBoth(t *testing.T, id, state string) {
	t.Helper()
	must(t, s.db.BulkTasks().Create(t.Context(), &storage.BulkTask{
		ID: id, ProjectID: s.here.id, Kind: "exec", Title: "id", Request: `{"command":"id","shell":true}`, MaxConcurrency: 1, CreatedBy: s.root.ID, CreatedAt: 1,
	}, "", []*storage.BulkTaskHost{
		{HostID: s.hidden.host.ID, AgentID: s.hidden.host.AgentID, Hostname: s.hidden.host.Hostname},
		{HostID: s.here.host.ID, AgentID: s.here.host.AgentID, Hostname: s.here.host.Hostname},
	}))
	_, err := s.db.ExecContext(t.Context(), `UPDATE bulk_task_hosts SET state = ?, finished_at = CASE WHEN ? = 'queued' THEN NULL ELSE 2 END WHERE task_id = ?`, state, state, id)
	must(t, err)
	if state != storage.BulkQueued {
		_, err = s.db.ExecContext(t.Context(), `UPDATE bulk_tasks SET finished_at = 2 WHERE id = ?`, id)
		must(t, err)
	}
}

// agentsOf are the agents of a task and their states.
func (s *limitScene) agentsOf(t *testing.T, id string) map[string]string {
	t.Helper()
	hosts, err := s.db.BulkTasks().Hosts(t.Context(), storage.AllHosts(), id, storage.BulkHostFilter{})
	must(t, err)
	out := map[string]string{}
	for _, h := range hosts {
		out[h.AgentID] = h.State
	}
	return out
}

func (s *limitScene) asLi(t *testing.T, method, path, body string, want int, out any) {
	t.Helper()
	w := s.do(method, "/api/v1/projects/"+s.here.id+path, s.li, body)
	if w.Code != want {
		t.Fatalf("%s %s: %d %s, want %d", method, path, w.Code, w.Body, want)
	}
	if strings.Contains(w.Body.String(), hidden) {
		t.Errorf("%s %s shows the hidden host: %s", method, path, w.Body)
	}
	if out != nil {
		must(t, json.Unmarshal(w.Body.Bytes(), out))
	}
}

func TestTasksOfALimitedMemberSpareTheHiddenHost(t *testing.T) {
	s := newLimitScene(t, true)
	li, other := s.here.host.AgentID, s.hidden.host.AgentID
	var task operations.BulkTaskView

	s.taskWithBoth(t, "waits", storage.BulkQueued)
	s.asLi(t, http.MethodPost, "/bulk_tasks/waits/cancel", "", http.StatusOK, &task)
	if got := s.agentsOf(t, "waits"); got[li] != storage.BulkCancelled || got[other] != storage.BulkQueued {
		t.Errorf("after the cancel: %v", got)
	}
	if task.State != "finished" || task.Hosts != 1 || task.Counts[storage.BulkCancelled] != 1 {
		t.Errorf("Li's cancelled task: %+v", task)
	}
	whole, err := s.db.BulkTasks().Get(t.Context(), storage.AllHosts(), "waits")
	must(t, err)
	if whole.CancelledAt != 0 || whole.FinishedAt != 0 {
		t.Errorf("the task as a whole ended: %+v", whole)
	}

	s.taskWithBoth(t, "failed", storage.BulkFailed)
	s.asLi(t, http.MethodPost, "/bulk_tasks/failed/retry", "", http.StatusAccepted, &task)
	if got := s.agentsOf(t, task.ID); len(got) != 1 || got[li] == "" {
		t.Errorf("the retry is on %v", got)
	}

	var rows struct {
		Hosts []operations.BulkTaskHostView `json:"hosts"`
	}
	s.asLi(t, http.MethodGet, "/bulk_tasks/failed/hosts", "", http.StatusOK, &rows)
	if len(rows.Hosts) != 1 || rows.Hosts[0].AgentID != li {
		t.Errorf("hosts of the task: %+v", rows.Hosts)
	}
	s.asLi(t, http.MethodGet, "/bulk_tasks/failed/hosts/0", "", http.StatusNotFound, nil)
	s.asLi(t, http.MethodGet, "/bulk_tasks/failed/hosts/1", "", http.StatusOK, nil)
}

func TestScriptsOfALimitedMember(t *testing.T) {
	s := newLimitScene(t, true)
	script := "/scripts/" + s.here.objects["scripts/:id"]
	var task operations.BulkTaskView
	s.asLi(t, http.MethodPost, script+"/run", "{}", http.StatusAccepted, &task)
	if got := s.agentsOf(t, task.ID); len(got) != 1 || got[s.here.host.AgentID] == "" {
		t.Errorf("the script ran on %v", got)
	}
	// Who sees everything runs it on both.
	w := s.do(http.MethodPost, "/api/v1/projects/"+s.here.id+script+"/run", s.sessionOf(t, s.root.ID), "{}")
	must(t, json.Unmarshal(w.Body.Bytes(), &task))
	if got := s.agentsOf(t, task.ID); len(got) != 2 {
		t.Errorf("without a limit it ran on %v: %s", got, w.Body)
	}
	for _, r := range [][2]string{{http.MethodPost, "/scripts"}, {http.MethodPatch, script}, {http.MethodDelete, script}} {
		s.asLi(t, r[0], r[1], `{"name":"mine","text":"id","revision":1}`, http.StatusForbidden, nil)
	}
}

func TestATagForAHiddenHostChangesNothing(t *testing.T) {
	s := newLimitScene(t, true)
	tagged := func() bool {
		ids, err := s.db.HostAnnotations().HostIDsByTag(t.Context(), storage.AllHosts(), s.here.id, "new", "")
		must(t, err)
		return slices.Contains(ids, s.here.host.ID) || slices.Contains(ids, s.hidden.host.ID)
	}
	body := func(ids ...string) string {
		b, err := json.Marshal(map[string]any{"key": "new", "value": "x", "host_ids": ids})
		must(t, err)
		return string(b)
	}
	s.asLi(t, http.MethodPost, "/hosts/bulk/tags", body(s.here.host.ID, s.hidden.host.ID), http.StatusNotFound, nil)
	if tagged() {
		t.Error("a host got the tag")
	}
	s.asLi(t, http.MethodPost, "/hosts/bulk/tags", body(s.here.host.ID), http.StatusOK, nil)
	if !tagged() {
		t.Error("the visible host did not get the tag")
	}
}
