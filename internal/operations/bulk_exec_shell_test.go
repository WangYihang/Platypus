package operations

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A line for the shell goes to the shell of each host, also when the task
// is repeated.
func TestBulkExecShell(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	for _, os := range []string{"linux", "windows"} {
		h := mkTestHost(t, f, "A", os, "ag-"+os)
		if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET os = ? WHERE id = ?`, os, h.ID); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	ran := map[string][][]string{}
	links := fakeAgents(t, func(id string, r *v2pb.RpcRequest) *v2pb.RpcResponse {
		mu.Lock()
		defer mu.Unlock()
		ran[id] = append(ran[id], append([]string{r.GetExec().Command}, r.GetExec().Args...))
		return execReply(1, "")
	}, "ag-linux", "ag-windows")
	svc := newBulkServer(f.db, links, "s/1", "").svc
	operator := f.callers["operator"]
	line := `echo "a b" && hostname`
	targets := BulkRequest{Agents: []string{"ag-linux", "ag-windows"}}
	task := asyncExec(t, svc, operator, BulkExecRequest{BulkRequest: targets, Command: line, Shell: true})
	ended(t, f.db, task.ID)
	if task.Title != line {
		t.Errorf("title = %q", task.Title)
	}
	again, err := svc.RetryBulkTask.Do(ctx, operator, &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}})
	if err != nil {
		t.Fatal(err)
	}
	ended(t, f.db, again.ID)
	mu.Lock()
	defer mu.Unlock()
	for id, want := range map[string][]string{"ag-linux": {"sh", "-c", line}, "ag-windows": {"cmd", "/c", line}} {
		if len(ran[id]) != 2 || !slices.Equal(ran[id][0], want) || !slices.Equal(ran[id][1], want) {
			t.Errorf("%s ran %q, want twice %q", id, ran[id], want)
		}
	}
	targets.Project = "A"
	_, err = svc.BulkExec.Do(ctx, operator, &BulkExecRequest{BulkRequest: targets, Command: "ls", Args: []string{"-l"}, Shell: true})
	if KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "args") {
		t.Errorf("shell with args: %v", err)
	}
}
