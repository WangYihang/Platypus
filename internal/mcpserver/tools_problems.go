package mcpserver

import (
	"fmt"

	"github.com/WangYihang/Platypus/internal/operations"
)

// problemTools are the tools for what is broken on the hosts.
func problemTools(ops *operations.Service) []Tool {
	return []Tool{
		toolFor(ops.ListProblems,
			"List what is broken on the hosts of a project, the worst first: one row for each thing and what is wrong with it, such as a RAID without a disk a service that failed or a backup that is too old. Security findings are not here. coverage says how many hosts were never checked or not lately: nothing is known of them, which does not mean that they are well. Problems that somebody marked as expected are left out unless expected is true. Paginated: pass next_cursor back as cursor."+untrusted,
			func(_ *operations.ProblemsRequest, r *operations.Problems) string {
				unknown := 0
				for _, c := range r.Coverage {
					unknown = max(unknown, c.Never)
				}
				total := 0
				for _, n := range r.Kinds {
					total += n
				}
				return fmt.Sprintf("%d of %d problems on %d hosts, %d more are expected; %d hosts were never checked%s",
					len(r.Problems), total, r.Hosts, r.Expected, unknown, more(r.NextCursor))
			}),
	}
}
