package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Container routes: thin adapters over the container operations.

func registerContainersRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/containers", h.GetHostContainers)
	g.GET("/hosts/:hid/containers/list", h.ListHostContainers)
	g.GET("/hosts/:hid/containers/images", h.ListHostContainerImages)
	g.POST("/hosts/:hid/containers/refresh", h.RefreshHostContainers)
	g.GET("/hosts/:hid/containers/:cid/logs", h.GetContainerLogs)
	g.POST("/hosts/:hid/containers/:cid/start", h.StartContainer)
	g.POST("/hosts/:hid/containers/:cid/stop", h.StopContainer)
	g.POST("/hosts/:hid/containers/:cid/restart", h.RestartContainer)
}

// GetHostContainers handles GET /projects/:pid/hosts/:hid/containers.
//
// @Summary     Host container inventory
// @Description What the last collection of the host's containers and images covers: each
// @Description runtime (Docker, Podman, CRI) with the reason when it is missing, stopped or
// @Description refuses the agent's user, the number of containers by state, the findings and
// @Description what could not be read. incomplete and incomplete_reasons say what is missing.
// @ID          get_host_containers
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostContainers
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/containers [get]
func (h *HostsHandler) GetHostContainers(c *gin.Context) {
	res, err := h.ops.GetHostContainers.Do(c.Request.Context(), restCaller(c),
		&operations.HostContainersRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostContainers handles GET /projects/:pid/hosts/:hid/containers/list.
//
// @Summary     Host containers
// @Description One page of the host's containers, running ones first, with ports, mounts,
// @Description networks, restart policy, labels, what weakens their isolation, and flags for
// @Description the rules that apply. Environment variables are not collected, and labels come
// @Description without their values but for a few. Commands are masked unless the caller holds
// @Description inventory:secrets.
// @ID          list_host_containers
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       runtime query string false "docker | podman | cri"
// @Param       state   query string false "Exact state, e.g. running or exited"
// @Param       flag    query string false "Only containers with this flag, e.g. privileged"
// @Param       flagged query bool   false "Only containers with any flag"
// @Param       q       query string false "Substring of the name, pod, image or ID, and of the command if it is not masked"
// @Param       limit   query int    false "Containers per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.HostContainerList
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/containers/list [get]
func (h *HostsHandler) ListHostContainers(c *gin.Context) {
	res, err := h.ops.ListHostContainers.Do(c.Request.Context(), restCaller(c), &operations.ContainerListRequest{
		HostTarget: restHostTarget(c), Runtime: c.Query("runtime"), State: c.Query("state"),
		Flag: c.Query("flag"), Flagged: c.Query("flagged") == "true", Query: c.Query("q"), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// ListHostContainerImages handles GET /projects/:pid/hosts/:hid/containers/images.
//
// @Summary     Host container images
// @Description One page of the host's images by tag, those without one last, with size,
// @Description digests and how many containers of the host use them.
// @ID          list_host_container_images
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       runtime query string false "docker | podman | cri"
// @Param       use     query string false "used | unused | dangling"
// @Param       q       query string false "Substring of a tag or the ID"
// @Param       limit   query int    false "Images per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.HostContainerImages
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/containers/images [get]
func (h *HostsHandler) ListHostContainerImages(c *gin.Context) {
	res, err := h.ops.ListHostContainerImages.Do(c.Request.Context(), restCaller(c), &operations.ContainerImageListRequest{
		HostTarget: restHostTarget(c), Runtime: c.Query("runtime"), Use: c.Query("use"), Query: c.Query("q"), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// RefreshHostContainers handles POST /projects/:pid/hosts/:hid/containers/refresh.
//
// @Summary     Collect the host's containers now
// @Description Asks the container runtimes on the host, stores the result and answers with
// @Description the number of containers and images, the number of findings by severity and
// @Description what could not be read. Rate limited.
// @ID          refresh_host_containers
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       opened query bool   false "A page that was opened asks: no row in the activity log"
// @Success     200 {object} operations.ContainersRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/containers/refresh [post]
func (h *HostsHandler) RefreshHostContainers(c *gin.Context) {
	res, err := h.ops.RefreshHostContainers.Do(c.Request.Context(), restCaller(c),
		&operations.ContainersRefreshRequest{HostTarget: restHostTarget(c), Opened: c.Query("opened") == "true"})
	writeInventoryResult(c, res, err)
}
