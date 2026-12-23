package mcpserver

import (
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
)

// timelineTools reads what happened on a host by time (#468).
func timelineTools(ops *operations.Service) []Tool {
	return []Tool{toolFor(ops.ListHostTimeline,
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
