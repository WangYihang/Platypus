package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// DisplayHandler serves the big screen of a project (docs/design/wall-display.md).
type DisplayHandler struct{ ops *operations.Service }

// NewDisplayHandler wires the handler.
func NewDisplayHandler(rbac *RBAC) *DisplayHandler {
	deps := rbac.deps(nil)
	deps.DisplayLimiter = newThrottle(displayRateConfig)
	deps.WrongDisplayLimiter = addressThrottle{newThrottle(wrongDisplayRateConfig)}
	return &DisplayHandler{ops: operations.New(deps)}
}

// RegisterV1DisplayRoutes mounts the big screen.
func RegisterV1DisplayRoutes(engine *gin.Engine, h *DisplayHandler, rbac *RBAC) {
	engine.GET("/api/v1/display", h.OfLink)
	engine.GET("/api/v1/projects/:pid/display", rbac.RequireAuth(), h.OfProject)
	engine.GET("/api/v1/projects/:pid/displays", rbac.RequireAuth(), h.List)
	engine.POST("/api/v1/projects/:pid/displays", rbac.RequireAuth(), h.Create)
	engine.DELETE("/api/v1/projects/:pid/displays/:id", rbac.RequireAuth(), h.Delete)
}

// OfProject handles GET /projects/:pid/display.
//
// @Summary     Read what a big screen shows of a project
// @Description Its hosts by place, the open alerts and what the hosts use, in one small answer:
// @Description no addresses, no titles of alerts and no people. It counts the hosts and alerts
// @Description that the caller may see, and is up to 10 seconds old. Needs hosts:read.
// @ID          project_display
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.Display
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/display [get]
func (h *DisplayHandler) OfProject(c *gin.Context) {
	res, err := h.ops.ProjectDisplay.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writeDisplay(c, res, err)
}

func writeDisplay(c *gin.Context, d *operations.Display, err error) {
	c.Header("Cache-Control", "no-store")
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// OfLink handles GET /display. The secret is no access token: it opens this
// route and no other.
//
// @Summary     Read what a display on a wall shows
// @Description The bearer token is the secret of a link for a display (create_display). The hosts
// @Description are named only if the link says so. The code display_ended says that the link does
// @Description not work, or not any more; every other error may pass. A link may ask 30 times a minute.
// @ID          read_display
// @Tags        projects
// @Produce     json
// @Success     200 {object} operations.Display
// @Failure     403 {object} errorJSON "display_ended"
// @Failure     429 {object} errorJSON
// @Router      /api/v1/display [get]
func (h *DisplayHandler) OfLink(c *gin.Context) {
	scheme, secret, _ := strings.Cut(c.GetHeader("Authorization"), " ")
	if !strings.EqualFold(scheme, "bearer") {
		secret = ""
	}
	res, err := h.ops.ReadDisplay.Do(c.Request.Context(), publicCaller(c), &operations.ReadDisplayRequest{Secret: secret})
	writeDisplay(c, res, err)
}

type createDisplayRequest struct {
	// Name says where the display is. Only the list and the activity show it.
	Name string `json:"name" binding:"required" example:"Hall, ground floor"`
	// Names: the display names the hosts.
	Names bool `json:"names"`
	// Addresses is where it may be used from; absent for anywhere.
	Addresses []string `json:"addresses,omitempty" example:"203.0.113.0/24"`
}

// displayLinkJSON is the link of a display.
type displayLinkJSON struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Names     bool      `json:"names"`
	Addresses []string  `json:"addresses"`
	MadeByID  string    `json:"made_by_id"`
	MadeBy    string    `json:"made_by"`
	CreatedAt time.Time `json:"created_at"`
	// LastUsedAt can be an hour old; absent before the first use.
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	LastUsedFrom string     `json:"last_used_from,omitempty"`
	// EndsAt is when the link ends if nobody uses it.
	EndsAt time.Time `json:"ends_at"`
	// Refused: who made it may not change the project any more, so it does not work.
	Refused bool `json:"refused,omitempty"`
}

// newDisplayJSON is a link just made.
type newDisplayJSON struct {
	ID string `json:"id"`
	// Secret is shown only here. The link is the address of the server with
	// /display# and the secret.
	Secret string `json:"secret"`
}

// List handles GET /projects/:pid/displays.
//
// @Summary     List the links for displays of a project
// @Description Needs projects:settings.
// @ID          list_displays
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} object{displays=[]displayLinkJSON}
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/displays [get]
func (h *DisplayHandler) List(c *gin.Context) {
	res, err := h.ops.ListDisplays.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]displayLinkJSON, 0, len(res.Links))
	for _, l := range res.Links {
		v := displayLinkJSON{
			ID: l.ID, Name: l.Name, Names: l.Names, Addresses: orEmpty(l.Addresses), MadeByID: l.MadeBy, MadeBy: l.Maker,
			CreatedAt: l.CreatedAt, LastUsedFrom: l.LastUsedFrom, EndsAt: l.EndsAt(), Refused: l.Refused,
		}
		if !l.LastUsedAt.IsZero() {
			v.LastUsedAt = &l.LastUsedAt
		}
		out = append(out, v)
	}
	c.JSON(http.StatusOK, gin.H{"displays": out})
}

// Create handles POST /projects/:pid/displays.
//
// @Summary     Make a link for a display on a wall
// @Description Whoever has the link sees the big screen of the project, and nothing else. It works
// @Description while the caller may change the project, and ends after 90 days without use. A
// @Description project can have 20. Needs projects:settings and a signed-in session.
// @ID          create_display
// @Tags        projects
// @Accept      json
// @Produce     json
// @Param       pid  path string true "Project ID"
// @Param       body body createDisplayRequest true "Where it is, and what it shows"
// @Success     201 {object} newDisplayJSON
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "session_required, or missing projects:settings"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "the project has 20"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/displays [post]
func (h *DisplayHandler) Create(c *gin.Context) {
	var body createDisplayRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.CreateDisplay.Check(c.Request.Context(), restCaller(c), &operations.CreateDisplayRequest{Project: c.Param("pid")}), "%s", err)
		return
	}
	res, err := h.ops.CreateDisplay.Do(c.Request.Context(), restCaller(c), &operations.CreateDisplayRequest{
		Project: c.Param("pid"), Name: body.Name, Names: body.Names, Addresses: body.Addresses,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, newDisplayJSON{ID: res.Link.ID, Secret: res.Secret})
}

// Delete handles DELETE /projects/:pid/displays/:id.
//
// @Summary     Remove a display
// @Description Its link stops working, and its screen is empty within 15 seconds. Needs projects:settings.
// @ID          delete_display
// @Tags        projects
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Display ID"
// @Success     204
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/displays/{id} [delete]
func (h *DisplayHandler) Delete(c *gin.Context) {
	if _, err := h.ops.DeleteDisplay.Do(c.Request.Context(), restCaller(c), &operations.DisplayLinkRequest{Project: c.Param("pid"), ID: c.Param("id")}); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
