package mcpserver

import (
	"fmt"

	"github.com/WangYihang/Platypus/internal/operations"
)

// vulnerabilityTools are the tools for known vulnerabilities (#603).
func vulnerabilityTools(ops *operations.Service) []Tool {
	return []Tool{
		toolFor(ops.ListVulnerabilities,
			"List the known vulnerabilities of the installed packages of a project's hosts, one row for each CVE and package, the worst first, with the number of hosts and a version that repairs it. For what to update first, use severities critical and high with repaired and no_kernel. The versions and ratings are those of the distribution, so repairs that it took over into an older version count. states says of how many hosts nothing is known; an empty list means nothing for those. Software that is not a package of the distribution is never compared. Paginated: pass next_cursor back as cursor."+untrusted,
			func(_ *operations.VulnerabilitiesRequest, r *operations.Vulnerabilities) string {
				if !r.Enabled {
					return "The comparison with known vulnerabilities is turned off in the settings of the server"
				}
				hosts := 0
				for _, n := range r.States {
					hosts += n
				}
				return fmt.Sprintf("%d of %d vulnerabilities, %d more are expected; %d of %d hosts were compared%s",
					len(r.Vulnerabilities), r.Total, r.Expected, r.States["compared"], hosts, more(r.NextCursor))
			}),
		toolFor(ops.ListVulnerabilityHosts,
			"List the hosts of a project that have a vulnerability in a package, with the installed version and the one that repairs it. Paginated: pass next_cursor back as cursor."+untrusted,
			func(q *operations.VulnerabilityHostsRequest, r *operations.VulnerableHosts) string {
				return fmt.Sprintf("%d hosts with %s in %s%s", len(r.Hosts), q.Vulnerability, q.Package, more(r.NextCursor))
			}),
		withGate(toolFor(ops.RefreshHostVulnerabilities,
			"Read a host's installed packages now. The server compares them within a minute: then ask list_vulnerabilities with host_id. It changes nothing on the host. Rate limited and recorded in the activity log. The host must be online."+untrusted,
			func(_ *operations.RefreshRequest, r *operations.HostVulnerabilityCheck) string {
				return fmt.Sprintf("The packages were read; the last comparison: %s, %d packages", r.State, r.Packages)
			}), actionsGate, actionsEnabled),
	}
}
