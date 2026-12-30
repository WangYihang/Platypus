package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Routes of developer tools and Git repositories: thin adapters
// over the operations of ops_devtools_git.go.

func registerDeveloperToolsRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/developer-tools", h.GetHostDeveloperTools)
	g.GET("/hosts/:hid/developer-tools/items", h.ListHostDeveloperTools)
	g.POST("/hosts/:hid/developer-tools/refresh", h.RefreshHostDeveloperTools)
}

func registerGitRepositoriesRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/git-repositories", h.GetHostGitRepositories)
	g.GET("/hosts/:hid/git-repositories/items", h.ListHostGitRepositories)
	g.POST("/hosts/:hid/git-repositories/refresh", h.RefreshHostGitRepositories)
}

// GetHostDeveloperTools handles GET /projects/:pid/hosts/:hid/developer-tools.
//
// @Summary     Host developer tools
// @Description What the last collection of the host's language runtimes and developer tools
// @Description covers: the number of versions by tool, the users they belong to, and what could
// @Description not be read. No tool was started; versions come from files. There are no findings.
// @Description incomplete and incomplete_reasons say what the collection did not cover.
// @Description Needs inventory:read.
// @ID          get_host_developer_tools
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAudit
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/developer-tools [get]
func (h *HostsHandler) GetHostDeveloperTools(c *gin.Context) {
	res, err := h.ops.GetHostDeveloperTools.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostDeveloperTools handles GET /projects/:pid/hosts/:hid/developer-tools/items.
//
// @Summary     Versions of developer tools on a host
// @Description One page of the versions of runtimes and tools, those of the system first: where
// @Description each is, what installed it, whose home it is in, and whether its plain name leads
// @Description to it. version is empty when no file says it. Needs inventory:read.
// @ID          list_host_developer_tools
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       type   query []string false "Name of a tool: python | node | go | rust | java | dotnet | ruby | php | perl | git | docker | podman | kubectl | helm | terraform | gcc | clang | make | cmake | ninja; may be repeated" collectionFormat(multi)
// @Param       user   query string false "Exact name of the user whose home it is in"
// @Param       q      query string false "Substring of the path, tool, version or user"
// @Param       limit  query int    false "Versions per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuditItems[devtools.Tool]
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/developer-tools/items [get]
func (h *HostsHandler) ListHostDeveloperTools(c *gin.Context) {
	res, err := h.ops.ListHostDeveloperTools.Do(c.Request.Context(), restCaller(c), auditItemsRequest(c))
	writeInventoryResult(c, res, err)
}

// RefreshHostDeveloperTools handles POST /projects/:pid/hosts/:hid/developer-tools/refresh.
//
// @Summary     Look for the host's developer tools now
// @Description Runs the collector on the host, stores the result and answers with the number
// @Description of versions and what could not be read. Rate limited. Needs inventory:refresh.
// @ID          refresh_host_developer_tools
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.AuditRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/developer-tools/refresh [post]
func (h *HostsHandler) RefreshHostDeveloperTools(c *gin.Context) {
	res, err := h.ops.RefreshHostDeveloperTools.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// GetHostGitRepositories handles GET /projects/:pid/hosts/:hid/git-repositories.
//
// @Summary     Host Git repositories
// @Description What the last collection of the host's Git repositories covers: their number by
// @Description type, the findings about credentials and permissions, and what could not be
// @Description looked at. Git was not run. incomplete and incomplete_reasons say what the
// @Description collection did not cover. Needs inventory:read.
// @ID          get_host_git_repositories
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAudit
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/git-repositories [get]
func (h *HostsHandler) GetHostGitRepositories(c *gin.Context) {
	res, err := h.ops.GetHostGitRepositories.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostGitRepositories handles GET /projects/:pid/hosts/:hid/git-repositories/items.
//
// @Summary     Git repositories on a host
// @Description One page of the repositories in homes, /srv, /opt and /var/www: path, owner,
// @Description branch, commit, upstream, remotes, and when HEAD last moved. Addresses of remotes
// @Description come without user name, password and query. Whether files are changed and who made
// @Description the last commit is not known. Needs inventory:read.
// @ID          list_host_git_repositories
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       type    query []string false "normal | bare | worktree; may be repeated" collectionFormat(multi)
// @Param       user    query string false "Exact name of the user whose home it is in"
// @Param       flag    query string false "Only repositories with this flag, e.g. credential_in_config"
// @Param       flagged query bool   false "Only repositories with any flag"
// @Param       q       query string false "Substring of the path, branch, address of a remote, or user"
// @Param       limit   query int    false "Repositories per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuditItems[gitrepos.Repository]
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/git-repositories/items [get]
func (h *HostsHandler) ListHostGitRepositories(c *gin.Context) {
	res, err := h.ops.ListHostGitRepositories.Do(c.Request.Context(), restCaller(c), auditItemsRequest(c))
	writeInventoryResult(c, res, err)
}

// RefreshHostGitRepositories handles POST /projects/:pid/hosts/:hid/git-repositories/refresh.
//
// @Summary     Look for the host's Git repositories now
// @Description Runs the collector on the host, stores the result and answers with the number
// @Description of repositories, the number of findings by severity and what could not be looked
// @Description at. Rate limited. Needs inventory:refresh.
// @ID          refresh_host_git_repositories
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.AuditRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/git-repositories/refresh [post]
func (h *HostsHandler) RefreshHostGitRepositories(c *gin.Context) {
	res, err := h.ops.RefreshHostGitRepositories.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}
