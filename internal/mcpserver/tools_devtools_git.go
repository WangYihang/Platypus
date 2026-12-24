package mcpserver

import (
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostfacts/devtools"
	"github.com/WangYihang/Platypus/internal/hostfacts/gitrepos"
	"github.com/WangYihang/Platypus/internal/operations"
)

// devtoolsGitTools are the tools for developer tools and Git
// repositories.
func devtoolsGitTools(ops *operations.Service) []Tool {
	return []Tool{
		toolFor(ops.GetHostDeveloperTools,
			"Show what the last collection of a host's language runtimes and developer tools covers: number of versions by tool (types), users who have their own, and what could not be read. There are no findings. incomplete and incomplete_reasons say what is missing. Use list_host_developer_tools for the versions."+untrusted,
			auditText("developer tools")),
		toolFor(ops.ListHostDeveloperTools,
			fmt.Sprintf("List the versions of language runtimes and developer tools on a host, optionally by type (%s), user or substring of the path, name or version: version, path, what installed it (a package, a version manager), whose home it is in, and whether the plain name leads to it. They are read from files; no tool was started, so a version can be empty. Paginated: pass next_cursor back as cursor.", strings.Join(devtools.Tools, ", "))+untrusted,
			func(_ *operations.AuditItemsRequest, r *operations.HostDeveloperTools) string {
				return fmt.Sprintf("%d of %d versions of tools on %s%s%s", len(r.Items), r.Total, r.HostID, partial(r.InventoryHead), more(r.NextCursor))
			}),
		withGate(toolFor(ops.RefreshHostDeveloperTools,
			"Look for developer tools on a host now and store what is found; answers with the number of versions and what could not be read. No tool is started. Rate limited and recorded in the activity log. The host must be online."+untrusted,
			auditRefreshedText("developer tools")),
			actionsGate, actionsEnabled),
		toolFor(ops.GetHostGitRepositories,
			"Show what the last collection of a host's Git repositories covers: their number by type, findings about credentials in their configuration, permissions and web roots with severity, confidence and evidence, and what could not be looked at. incomplete and incomplete_reasons say what is missing. Use list_host_git_repositories for the repositories."+untrusted,
			auditText("Git repositories")),
		toolFor(ops.ListHostGitRepositories,
			fmt.Sprintf("List the Git repositories in homes, /srv, /opt and /var/www of a host, optionally by type (%s), user, flag or substring of the path, branch or remote address: owner, branch, commit, upstream, remotes without their credentials, and when HEAD last moved. Git was not run: whether files are changed, how far a branch is ahead and who made the last commit is not known. Paginated: pass next_cursor back as cursor.", strings.Join(gitrepos.Types, ", "))+untrusted,
			func(_ *operations.AuditItemsRequest, r *operations.HostGitRepositories) string {
				return fmt.Sprintf("%d of %d Git repositories on %s%s%s", len(r.Items), r.Total, r.HostID, partial(r.InventoryHead), more(r.NextCursor))
			}),
		withGate(toolFor(ops.RefreshHostGitRepositories,
			"Look for Git repositories on a host now and store what is found; answers with their number, findings by severity, and what could not be looked at. Git is not run. Rate limited and recorded in the activity log. The host must be online."+untrusted,
			auditRefreshedText("Git repositories")),
			actionsGate, actionsEnabled),
	}
}
