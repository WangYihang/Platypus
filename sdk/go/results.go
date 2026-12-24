package platypus

import (
	"context"
	"iter"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// outcomes are the states of a host that the task is done with.
const outcomes = "succeeded,failed,offline,cancelled,unknown"

// Results waits for the task and gives the result of each host as soon as it
// is there, until all are. It can be called again, and gives all of them
// again. After an error there is no more; the task goes on.
func (t *Task) Results(ctx context.Context) iter.Seq2[*Result, error] {
	return func(yield func(*Result, error) bool) {
		seen := map[int64]bool{}
		for {
			// Asked before the hosts, so that none is missed at the end.
			now, err := t.client.Task(ctx, t.ID)
			if err != nil {
				yield(nil, err)
				return
			}
			for r, err := range t.newResults(ctx, seen) {
				if !yield(r, err) || err != nil {
					return
				}
			}
			if now.Finished {
				return
			}
			if err := pause(ctx, taskInterval); err != nil {
				yield(nil, err)
				return
			}
		}
	}
}

// newResults are those of the hosts that are done and not in seen yet.
func (t *Task) newResults(ctx context.Context, seen map[int64]bool) iter.Seq2[*Result, error] {
	c := t.client
	rows := list(ctx, c, func(project, cursor string) (*api.BulkTaskHostsResponse, error) {
		return c.api.BulkTaskHosts(ctx, project, t.ID, &api.BulkTaskHostsQuery{State: outcomes, Limit: pageSize, Cursor: cursor})
	}, func(p *api.BulkTaskHostsResponse) []api.BulkTaskHostView { return p.Hosts })
	return func(yield func(*Result, error) bool) {
		for row, err := range rows {
			if err == nil && seen[row.Seq] {
				continue
			}
			var r *Result
			if err == nil {
				seen[row.Seq] = true
				r, err = t.result(ctx, row)
			}
			if !yield(r, err) || err != nil {
				return
			}
		}
	}
}

// result asks for the whole output of a host that ran a command: the list has
// only its start.
func (t *Task) result(ctx context.Context, row *api.BulkTaskHostView) (*Result, error) {
	r := &Result{
		Host: row.Hostname, HostID: row.HostID, State: row.State, OK: row.State == "succeeded",
		ExitCode: int(row.ExitCode), Error: row.Error,
	}
	if t.Kind != "exec" || row.State != "succeeded" && row.State != "failed" {
		return r, nil
	}
	project, err := t.client.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	full, err := t.client.api.BulkTaskHost(ctx, project, t.ID, row.Seq)
	if err != nil {
		return nil, err
	}
	if out := full.Result; out != nil {
		r.Stdout, r.Stderr = string(out.Stdout), string(out.Stderr)
		r.Truncated = out.StdoutTruncated || out.StderrTruncated
	}
	return r, nil
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
