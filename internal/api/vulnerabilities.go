package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Routes of the known vulnerabilities (#603): thin adapters over the operations
// of ops_vulnerabilities.go.

func registerVulnerabilitiesRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/vulnerabilities", h.ListVulnerabilities)
	g.GET("/vulnerabilities/hosts", h.ListVulnerabilityHosts)
	g.POST("/hosts/:hid/vulnerabilities/refresh", h.RefreshHostVulnerabilities)
}

// ListVulnerabilities handles GET /projects/:pid/vulnerabilities.
//
// @Summary     Known vulnerabilities of a project's hosts
// @Description One page of the vulnerabilities that the installed packages have according to their
// @Description distribution, one for each CVE and package, the worst first. Repairs that a distribution
// @Description took over into an older version count. states says of how many hosts nothing is known.
// @Description Packages that are not of the distribution are never compared. Needs inventory:read.
// @ID          list_vulnerabilities
// @Tags        inventory
// @Produce     json
// @Param       pid       path  string true  "Project ID"
// @Param       host_id   query string false "Only those of this host"
// @Param       package   query string false "Only in this package"
// @Param       severity  query []string false "critical | high | medium | low; may be repeated" collectionFormat(multi)
// @Param       repaired  query bool   false "Only those that a version repairs"
// @Param       no_kernel query bool   false "Without the Linux kernel"
// @Param       tag       query string false "Only hosts with this tag: a key, or key=value"
// @Param       q         query string false "Part of the CVE or the package"
// @Param       expected  query bool   false "Also those that are marked as expected on every host"
// @Param       sort      query string false "severity (default) | hosts | since"
// @Param       desc      query bool   false "Largest first, with sort"
// @Param       limit     query int    false "Per page (default 50, max 200)"
// @Param       cursor    query string false "next_cursor of the previous page"
// @Success     200 {object} operations.Vulnerabilities
// @Failure     400 {object} errorJSON "invalid severity, sort, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/vulnerabilities [get]
func (h *HostsHandler) ListVulnerabilities(c *gin.Context) {
	res, err := h.ops.ListVulnerabilities.Do(c.Request.Context(), restCaller(c), &operations.VulnerabilitiesRequest{
		Project: c.Param("pid"), HostID: c.Query("host_id"), Package: c.Query("package"), Severities: c.QueryArray("severity"),
		Repaired: c.Query("repaired") == "true", NoKernel: c.Query("no_kernel") == "true", Tag: c.Query("tag"), Query: c.Query("q"),
		Expected: c.Query("expected") == "true", SortBy: sortBy(c), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// ListVulnerabilityHosts handles GET /projects/:pid/vulnerabilities/hosts.
//
// @Summary     Hosts with a vulnerability
// @Description One page of the hosts that have a vulnerability in a package, with the installed version
// @Description and the one that repairs it. Needs inventory:read.
// @ID          list_vulnerability_hosts
// @Tags        inventory
// @Produce     json
// @Param       pid           path  string true  "Project ID"
// @Param       vulnerability query string true  "Id of the vulnerability" example(CVE-2024-6387)
// @Param       package       query string true  "Package" example(openssh-server)
// @Param       tag           query string false "Only hosts with this tag: a key, or key=value"
// @Param       limit         query int    false "Per page (default 50, max 200)"
// @Param       cursor        query string false "next_cursor of the previous page"
// @Success     200 {object} operations.VulnerableHosts
// @Failure     400 {object} errorJSON "no vulnerability or package, or invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/vulnerabilities/hosts [get]
func (h *HostsHandler) ListVulnerabilityHosts(c *gin.Context) {
	res, err := h.ops.ListVulnerabilityHosts.Do(c.Request.Context(), restCaller(c), &operations.VulnerabilityHostsRequest{
		Project: c.Param("pid"), Vulnerability: c.Query("vulnerability"), Package: c.Query("package"), Tag: c.Query("tag"), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// RefreshHostVulnerabilities handles POST /projects/:pid/hosts/:hid/vulnerabilities/refresh.
//
// @Summary     Read the host's packages now
// @Description Reads the list of installed packages from the host. The server compares it with the known
// @Description vulnerabilities within a minute; the answer is how the last comparison went. Rate limited.
// @ID          refresh_host_vulnerabilities
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostVulnerabilityCheck
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "turned off by the policy or in the settings of the server"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/vulnerabilities/refresh [post]
func (h *HostsHandler) RefreshHostVulnerabilities(c *gin.Context) {
	res, err := h.ops.RefreshHostVulnerabilities.Do(c.Request.Context(), restCaller(c), &operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}
