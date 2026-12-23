package mcpserver

import (
	"fmt"

	"github.com/WangYihang/Platypus/internal/operations"
)

// serviceTools are the tools for the services and timers of a host (#583).
func serviceTools(ops *operations.Service) []Tool {
	return []Tool{
		toolFor(ops.GetHostServices,
			"Show which services and timed jobs of a Linux host have failed or keep restarting, as of the last collection, and how many services and timers it has (types). A service that failed and ran again between two collections is not seen. collected false means that nothing is known, not that all is well; get_inventory_status says why. Use list_host_services for the services."+untrusted,
			auditText("services")),
		toolFor(ops.ListHostServices,
			"List the services and timers of a host, optionally by type (service, timer), flag (service_failed, service_looping) or substring of the name: state, how and when the last run ended (result, exit_code, signal), when it last ended well (last_good_unix), automatic restarts, and what a timer starts. The result of a timed job is that of its service. Paginated: pass next_cursor back as cursor."+untrusted,
			func(_ *operations.AuditItemsRequest, r *operations.HostServices) string {
				return fmt.Sprintf("%d of %d services and timers of %s%s%s", len(r.Items), r.Total, r.HostID, partial(r.InventoryHead), more(r.NextCursor))
			}),
		withGate(toolFor(ops.RefreshHostServices,
			"Look at a host's services and timers now and store their state; answers with their number and with findings by severity. It changes no service. Rate limited and recorded in the activity log. The host must be online."+untrusted,
			auditRefreshedText("services and timers")),
			actionsGate, actionsEnabled),
	}
}
