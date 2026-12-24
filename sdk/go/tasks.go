package platypus

import (
	"context"
	"iter"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// taskInterval is the pause between two questions about a task.
const taskInterval = time.Second

// Task is something that the server does on many hosts, as it was when it was
// asked for. It goes on without this program.
type Task struct {
	ID    string
	Kind  string // exec, agent_upgrade, plugin_install or plugin_upgrade
	Title string
	// Finished: every host has its outcome.
	Finished bool
	Hosts    int
	// Counts are the hosts in each state (Result.State).
	Counts  map[string]int
	Created time.Time

	client *Client
}

func (c *Client) task(t *api.BulkTaskView) *Task {
	counts := map[string]int{}
	for state, n := range t.Counts {
		counts[state] = int(n)
	}
	return &Task{
		ID: t.ID, Kind: t.Kind, Title: t.Title, Finished: t.State == "finished", Hosts: int(t.Hosts),
		Counts: counts, Created: time.UnixMilli(t.CreatedAtMs), client: c,
	}
}

// Task is a task from before.
func (c *Client) Task(ctx context.Context, id string) (*Task, error) {
	project, err := c.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	t, err := c.api.BulkTaskGet(ctx, project, id)
	if err != nil {
		return nil, err
	}
	return c.task(t), nil
}

// Tasks are the tasks of the project, the newest first. After an error there
// is no more.
func (c *Client) Tasks(ctx context.Context) iter.Seq2[*Task, error] {
	rows := list(ctx, c, func(project, cursor string) (*api.BulkTasksResponse, error) {
		return c.api.BulkTaskList(ctx, project, &api.BulkTaskListQuery{Limit: pageSize, Cursor: cursor})
	}, func(p *api.BulkTasksResponse) []api.BulkTaskView { return p.Tasks })
	return convert(rows, c.task)
}

// Cancel stops the task for the hosts that have not started. A command that
// runs already goes on.
func (t *Task) Cancel(ctx context.Context) error {
	project, err := t.client.ProjectID(ctx)
	if err != nil {
		return err
	}
	_, err = t.client.api.BulkTaskCancel(ctx, project, t.ID)
	return err
}

// Retry starts a new task for the hosts that failed or were offline. The first
// one must have finished.
func (t *Task) Retry(ctx context.Context) (*Task, error) {
	project, err := t.client.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	again, err := t.client.api.BulkTaskRetry(ctx, project, t.ID, nil)
	if err != nil {
		return nil, err
	}
	return t.client.task(again), nil
}
