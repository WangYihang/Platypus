package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Host notes and tags: thin adapters over the host-annotation
// operations. Reading needs hosts:read, editing hosts:annotate; the
// operations enforce both. Notes and tags are returned verbatim and
// are never HTML — clients render them safely.

// setHostNoteBody is the PUT .../note request.
type setHostNoteBody struct {
	Note string `json:"note" example:"Moves to the new rack in March."`
}

// setHostTagBody is the POST .../tags request.
type setHostTagBody struct {
	Key   string `json:"key" example:"env"`
	Value string `json:"value,omitempty" example:"prod"`
}

// GetHostAnnotations handles GET /projects/:pid/hosts/:hid/annotations.
//
// @Summary     Host notes and tags
// @Description The host's note and its tags, for the host detail view.
// @ID          get_host_annotations
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAnnotationsResult
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/annotations [get]
func (h *HostsHandler) GetHostAnnotations(c *gin.Context) {
	res, err := h.ops.GetHostAnnotations.Do(c.Request.Context(), restCaller(c),
		&operations.HostAnnotationsRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// SetHostNote handles PUT /projects/:pid/hosts/:hid/note.
//
// @Summary     Set a host's note
// @Description Replaces the host's free-form note. Needs hosts:annotate.
// @ID          set_host_note
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid  path string          true "Project ID"
// @Param       hid  path string          true "Host ID"
// @Param       body body setHostNoteBody true "The note"
// @Success     200 {object} operations.HostNoteView
// @Failure     400 {object} errorJSON "invalid body or note too long"
// @Failure     403 {object} deniedJSON "missing hosts:annotate"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/note [put]
func (h *HostsHandler) SetHostNote(c *gin.Context) {
	var body setHostNoteBody
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	res, err := h.ops.SetHostNote.Do(c.Request.Context(), restCaller(c),
		&operations.SetHostNoteRequest{HostTarget: restHostTarget(c), Note: body.Note})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// SetHostTag handles POST /projects/:pid/hosts/:hid/tags.
//
// @Summary     Add or update a host tag
// @Description Adds a tag, or replaces the value of an existing key. Needs
// @Description hosts:annotate. A key is a short label (letters, digits and - _ . : /);
// @Description the value may be empty for a bare key.
// @ID          set_host_tag
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid  path string         true "Project ID"
// @Param       hid  path string         true "Host ID"
// @Param       body body setHostTagBody true "The tag"
// @Success     200 {object} operations.HostTagView
// @Failure     400 {object} errorJSON "invalid body, key or value"
// @Failure     403 {object} deniedJSON "missing hosts:annotate"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/tags [post]
func (h *HostsHandler) SetHostTag(c *gin.Context) {
	var body setHostTagBody
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	res, err := h.ops.SetHostTag.Do(c.Request.Context(), restCaller(c),
		&operations.SetHostTagRequest{HostTarget: restHostTarget(c), Key: body.Key, Value: body.Value})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// DeleteHostTag handles DELETE /projects/:pid/hosts/:hid/tags?key=K.
// The key is a query parameter so tags whose key contains '/' work.
//
// @Summary     Remove a host tag
// @Description Removes the tag with the given key. Needs hosts:annotate. Removing a
// @Description missing tag succeeds with removed=false.
// @ID          delete_host_tag
// @Tags        hosts
// @Produce     json
// @Param       pid path  string true "Project ID"
// @Param       hid path  string true "Host ID"
// @Param       key query string true "Tag key to remove" example(env)
// @Success     200 {object} operations.DeleteHostTagResult
// @Failure     400 {object} errorJSON "key required"
// @Failure     403 {object} deniedJSON "missing hosts:annotate"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/tags [delete]
func (h *HostsHandler) DeleteHostTag(c *gin.Context) {
	res, err := h.ops.DeleteHostTag.Do(c.Request.Context(), restCaller(c),
		&operations.DeleteHostTagRequest{HostTarget: restHostTarget(c), Key: c.Query("key")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// bulkTagHostsBody is the POST .../hosts/bulk/tags request.
type bulkTagHostsBody struct {
	HostIDs []string `json:"host_ids"`
	Key     string   `json:"key" example:"env"`
	Value   string   `json:"value,omitempty" example:"prod"`
	Remove  bool     `json:"remove,omitempty"`
}

// BulkTagHosts handles POST /projects/:pid/hosts/bulk/tags.
//
// @Summary     Add or remove one tag on many hosts
// @Description Adds the tag to every host in host_ids (at most 500), replacing the
// @Description value of an existing key, or with remove set removes the key from them.
// @Description All or nothing: if one of them is archived or not in the project,
// @Description nothing changes and the answer is 404. changed counts the hosts whose
// @Description tags changed. Needs hosts:annotate.
// @ID          bulk_tag_hosts
// @Tags        hosts
// @Accept      json
// @Produce     json
// @Param       pid  path string           true "Project ID"
// @Param       body body bulkTagHostsBody true "The hosts and the tag"
// @Success     200 {object} operations.BulkTagHostsResult
// @Failure     400 {object} errorJSON "invalid body, key or value, or no or too many hosts"
// @Failure     403 {object} deniedJSON "missing hosts:annotate"
// @Failure     404 {object} errorJSON "a host is archived or not in the project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/bulk/tags [post]
func (h *HostsHandler) BulkTagHosts(c *gin.Context) {
	var body bulkTagHostsBody
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	res, err := h.ops.BulkTagHosts.Do(c.Request.Context(), restCaller(c), &operations.BulkTagHostsRequest{
		Project: c.Param("pid"), HostIDs: body.HostIDs, Key: body.Key, Value: body.Value, Remove: body.Remove,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// ListHostsByTag handles GET /projects/:pid/hosts/by-tag?key=K&value=V.
//
// @Summary     List a project's hosts carrying a tag
// @Description Returns the ids of the project's hosts with a tag. An empty value
// @Description matches any value for the key; a value matches exactly. For filtering
// @Description the host list and selecting hosts for bulk operations. Needs hosts:read.
// @ID          list_hosts_by_tag
// @Tags        hosts
// @Produce     json
// @Param       pid   path  string true  "Project ID"
// @Param       key   query string true  "Tag key" example(env)
// @Param       value query string false "Tag value (exact); omit to match any value"
// @Success     200 {object} operations.HostsByTagResult
// @Failure     400 {object} errorJSON "key required"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/by-tag [get]
func (h *HostsHandler) ListHostsByTag(c *gin.Context) {
	res, err := h.ops.ListHostsByTag.Do(c.Request.Context(), restCaller(c),
		&operations.HostsByTagRequest{Project: c.Param("pid"), Key: c.Query("key"), Value: c.Query("value")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// registerHostAnnotationRoutes mounts the host note and tag routes.
// They carry authentication only; each operation declares the
// permission it needs (hosts:read to view, hosts:annotate to edit).
func registerHostAnnotationRoutes(engine *gin.Engine, h *HostsHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid")
	g.Use(rbac.RequireAuth())
	g.GET("/hosts/by-tag", h.ListHostsByTag)
	g.POST("/hosts/bulk/tags", h.BulkTagHosts)
	g.GET("/hosts/:hid/annotations", h.GetHostAnnotations)
	g.PUT("/hosts/:hid/note", h.SetHostNote)
	g.POST("/hosts/:hid/tags", h.SetHostTag)
	g.DELETE("/hosts/:hid/tags", h.DeleteHostTag)
}
