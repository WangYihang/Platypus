package cli

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type taskCmd struct {
	List   taskListCmd   `cmd:"" help:"List the tasks of the project, the newest first."`
	Show   taskShowCmd   `cmd:"" help:"Show one task."`
	Follow taskFollowCmd `cmd:"" help:"Show the results of a task, and wait for those that are missing."`
	Cancel taskCancelCmd `cmd:"" help:"Cancel a task for the hosts that have not started. A command that runs goes on."`
	Retry  taskRetryCmd  `cmd:"" help:"Start a new task for the hosts that failed or were offline."`
}

type taskListCmd struct {
	jsonFlag
	connection
}

func (c *taskListCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	rows, err := pages(func(cursor string) (*api.BulkTasksResponse, error) {
		return client.API().BulkTaskList(rc, project, &api.BulkTaskListQuery{Limit: pageSize, Cursor: cursor})
	}, func(p *api.BulkTasksResponse) []api.BulkTaskView { return p.Tasks })
	if err != nil {
		return err
	}
	return show(rc, rows, "No tasks.", []string{"ID", "STARTED", "BY", "STATE", "HOSTS", "TASK"},
		func(t api.BulkTaskView) []string {
			return []string{t.ID, when(time.UnixMilli(t.CreatedAtMs)), cmp.Or(t.CreatedByName, t.CreatedBy), t.State, taskHosts(&t), t.Title}
		})
}

// taskHosts is such as "3 succeeded, 1 offline".
func taskHosts(t *api.BulkTaskView) string {
	var parts []string
	for _, state := range []string{"queued", "running", "succeeded", "failed", "offline", "cancelled", "unknown"} {
		if n := t.Counts[state]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, state))
		}
	}
	return strings.Join(parts, ", ")
}

type taskArg struct {
	ID string `arg:"" help:"ID of the task."`
	connection
}

type taskShowCmd struct {
	taskArg
	jsonFlag
}

func (c *taskShowCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	t, err := client.API().BulkTaskGet(rc, project, c.ID)
	if err != nil {
		return err
	}
	return showFields(rc, t, [][]string{
		{"Task", t.Title}, {"State", t.State}, {"Hosts", strconv.FormatInt(t.Hosts, 10)}, {"Results", taskHosts(t)},
		{"Started", when(time.UnixMilli(t.CreatedAtMs))}, {"By", cmp.Or(t.CreatedByName, t.CreatedBy)},
		{"Finished", when(time.UnixMilli(t.FinishedAtMs))}, {"Cancelled", when(time.UnixMilli(t.CancelledAtMs))},
		{"Chosen by", t.Selector}, {"Repeats", t.RetryOf}, {"ID", t.ID},
	})
}

type taskFollowCmd struct {
	taskArg
	jsonFlag
}

func (c *taskFollowCmd) Run(rc *runContext) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	task, err := client.Task(rc, c.ID)
	if err != nil {
		return err
	}
	return follow(rc, []*platypus.Task{task}, nil)
}

type taskCancelCmd struct{ taskArg }

func (c *taskCancelCmd) Run(rc *runContext) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	task, err := client.Task(rc, c.ID)
	if err != nil {
		return err
	}
	return task.Cancel(rc)
}

type taskRetryCmd struct {
	taskArg
	Detach bool `help:"Do not wait for the hosts: print the ID of the new task."`
	jsonFlag
}

func (c *taskRetryCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	t, err := client.API().BulkTaskRetry(rc, project, c.ID, nil)
	if err != nil {
		return err
	}
	return startedTasks(rc, client, []*api.BulkTaskView{t}, nil, c.Detach)
}
