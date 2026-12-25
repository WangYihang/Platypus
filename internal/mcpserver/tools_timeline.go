package mcpserver

import (
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
)

// hostWorkTool reads who works on a host.
func hostWorkTool(ops *operations.Service) Tool {
	return toolFor(ops.ListHostWork,
		"Who works on a host now: open terminals, desktops and tunnels, running file transfers and tasks, and commands that run for more than 2 seconds. "+
			"Look before you restart or stop something there, and tell the user whom it would disturb. It does not say which command, file or port."+untrusted,
		func(_ *operations.HostWorkRequest, r *operations.HostWorkList) string {
			return fmt.Sprintf("%d things are done on the host now", len(r.Work))
		})
}

// timelineTools reads what happened on a host and who works on it.
func timelineTools(ops *operations.Service) []Tool {
	return []Tool{hostWorkTool(ops), toolFor(ops.ListHostTimeline,
		"What happened on a host and to it, newest first, from several sources: changes, logins, failed_logins (only when asked for), commands, connections of its agent, alerts, and platypus (what people did through Platypus). "+
			"To look around a time, pass since_unix and until_unix. time says whether at_us is when it happened or when a collection first saw it, clock whose clock it is. "+
			"sources says which sources you may read and which permission the others need; ahead counts events that a wrong clock dates into the future. Paginated: pass next_cursor back as cursor."+
			maskedStarts+hiddenNames+untrusted,
		func(_ *operations.HostTimelineRequest, r *operations.HostTimeline) string {
			var missing []string
			for _, s := range r.Sources {
				if !s.Allowed {
					missing = append(missing, s.Source)
				}
			}
			text := fmt.Sprintf("%d events on %s%s", len(r.Events), r.HostID, more(r.NextCursor))
			if len(missing) > 0 {
				text += "; you may not read " + strings.Join(missing, ", ")
			}
			return text
		})}
}
