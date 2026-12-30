package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// ProjectsHandler serves /projects and /projects/:pid/members routes.
// The routes carry authentication only; the operations decide
// (internal/operations, #441).
type ProjectsHandler struct {
	deps operations.Deps
	ops  *operations.Service
}

// WithLogForwardNotifier makes level changes reach connected agents
// (logingest.Hub.SetProjectLevel in production).
func (h *ProjectsHandler) WithLogForwardNotifier(fn func(projectID string, level logfwd.Level)) *ProjectsHandler {
	h.deps.Hooks.LogForwardLevel = fn
	h.ops = operations.New(h.deps)
	return h
}

// WithTunnels makes a change of members end the tunnels that it should.
func (h *ProjectsHandler) WithTunnels(ts *operations.Tunnels) *ProjectsHandler {
	h.deps.Tunnels = ts
	h.ops = operations.New(h.deps)
	return h
}

// RunMemberEnds is work of the leader (operations.Service.RunMemberEnds).
func (h *ProjectsHandler) RunMemberEnds(ctx context.Context) { h.ops.RunMemberEnds(ctx) }

// WithDeletion gives the deletion of a project what it needs outside the
// database: the agents' links, the recordings and the project that cannot be
// deleted (operations.Deps.CertProject).
func (h *ProjectsHandler) WithDeletion(links *core.AgentLinkService, recordings *recording.Manager, certProject string) *ProjectsHandler {
	h.deps.Links, h.deps.Recordings, h.deps.CertProject = links, recordings, certProject
	h.ops = operations.New(h.deps)
	return h
}

func NewProjectsHandler(db *storage.DB) *ProjectsHandler {
	deps := operations.Deps{DB: db, NameLimiter: newThrottle(memberNameRateConfig)}
	return &ProjectsHandler{deps: deps, ops: operations.New(deps)}
}

type createProjectRequest struct {
	Name string `json:"name" binding:"required" example:"Web shop"`
	Slug string `json:"slug" binding:"required" example:"web-shop"`
}

type addMemberRequest struct {
	UserID   string `json:"user_id,omitempty"`
	Username string `json:"username,omitempty" example:"alice"`
	Role     string `json:"role" binding:"required" example:"operator"`
	// EndsAt is when the access ends by itself. Without it, a member keeps the
	// end they have, and a new one has none.
	EndsAt *time.Time `json:"ends_at,omitempty"`
	// NoEnd takes the end away.
	NoEnd bool `json:"no_end,omitempty"`
	// HostTags let the member see only hosts that have all of these tags, each
	// "key" or "key=value". Without them, a member keeps the ones they have, and a
	// new one sees every host.
	HostTags []string `json:"host_tags,omitempty" example:"role=web"`
	// AllHosts takes the limit to chosen hosts away.
	AllHosts bool `json:"all_hosts,omitempty"`
}

// memberHosts are the hosts that a member sees, in an answer.
type memberHosts struct {
	// Limited: only some of the project's hosts.
	Limited bool `json:"limited,omitempty"`
	// HostTags are the tags that a host must all have for the member to see it.
	// Left out for somebody who sees only some hosts themselves.
	HostTags []string `json:"host_tags,omitempty"`
}

func hostsOfMember(l storage.HostLimit) memberHosts {
	tags, _ := l.Tags()
	return memberHosts{Limited: len(l) > 0, HostTags: tags}
}

// memberEnd is the end in a request; the zero time for none.
func memberEnd(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	end := t.UTC().Truncate(time.Millisecond) // as it is stored
	if end.IsZero() {
		return time.UnixMilli(1).UTC() // the year 1 is long ago, and must not read as "none"
	}
	return end
}

// endsAt is an end in an answer; nil for none.
func endsAt(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

type projectResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
	// HostCount and OnlineCount are the project's approved hosts and those of
	// them online. Only in the list of projects, and only where the caller
	// has hosts:read.
	HostCount   *int `json:"host_count,omitempty"`
	OnlineCount *int `json:"online_count,omitempty"`
	// AISummariesEnabled mirrors the per-project opt-in for sending
	// finished terminal recordings to an LLM for a one-line summary.
	// Always present (not omitempty) so the settings UI can render the
	// toggle's real state rather than inferring off from a missing key.
	AISummariesEnabled bool `json:"ai_summaries_enabled"`
	// LogForwardLevel is the minimum level of agent and plugin log
	// lines the project's agents forward: off, error, warn, info or
	// debug.
	LogForwardLevel string `json:"log_forward_level" enums:"off,error,warn,info,debug"`
	// SignsServerCertificate is true for the project whose CA signs the
	// server's own TLS certificate. It cannot be deleted.
	SignsServerCertificate bool `json:"signs_server_certificate"`
}

type memberResponse struct {
	UserID   string    `json:"user_id"`
	Username string    `json:"username"`
	Role     user.Role `json:"role" swaggertype:"string"`
	// EndsAt is when the access ends by itself, if it does.
	EndsAt *time.Time `json:"ends_at,omitempty"`
	memberHosts
}

func (h *ProjectsHandler) toProjectResponse(p *storage.Project) projectResponse {
	return projectResponse{
		ID:                 p.ID,
		Name:               p.Name,
		Slug:               p.Slug,
		CreatedAt:          p.CreatedAt,
		CreatedBy:          p.CreatedBy,
		AISummariesEnabled: p.AISummariesEnabled,
		LogForwardLevel:    p.LogForwardLevel,

		SignsServerCertificate: p.ID == h.deps.CertProject,
	}
}

// Create handles POST /projects: the server permission
// projects:create.
//
// @Summary     Create a project
// @Description The caller becomes its admin. Needs projects:create on the server.
// @ID          create_project
// @Tags        projects
// @Accept      json
// @Produce     json
// @Param       body body createProjectRequest true "Name and slug"
// @Success     201 {object} projectResponse
// @Failure     400 {object} errorJSON "invalid body or slug"
// @Failure     403 {object} deniedJSON "missing projects:create"
// @Failure     409 {object} errorJSON "the slug is taken"
// @Security    BearerAuth
// @Router      /api/v1/projects [post]
func (h *ProjectsHandler) Create(c *gin.Context) {
	var req createProjectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.CreateProject.Check(c.Request.Context(), restCaller(c), nil), "%s", err)
		return
	}
	res, err := h.ops.CreateProject.Do(c.Request.Context(), restCaller(c),
		&operations.CreateProjectRequest{Name: req.Name, Slug: req.Slug})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, h.toProjectResponse(res.Project))
}

// List handles GET /projects and returns projects visible to the caller:
// global admins see everything; everyone else sees only projects they
// hold a project_members row in.
//
// @Summary     List projects
// @Description The projects the caller may see: every one for a global admin, for others
// @Description those they are a member of.
// @ID          list_projects
// @Tags        projects
// @Produce     json
// @Success     200 {object} object{projects=[]projectResponse}
// @Security    BearerAuth
// @Router      /api/v1/projects [get]
func (h *ProjectsHandler) List(c *gin.Context) {
	caller := restCaller(c)
	if caller == nil {
		writeCode(c, apierror.CodeUnauthenticated, "no claims")
		return
	}
	res, err := h.ops.ListProjects.Do(c.Request.Context(), caller, &operations.ListProjectsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]projectResponse, 0, len(res.Projects))
	for _, p := range res.Projects {
		r := h.toProjectResponse(p.Row)
		r.HostCount, r.OnlineCount = p.HostCount, p.OnlineCount
		out = append(out, r)
	}
	c.JSON(http.StatusOK, gin.H{"projects": out})
}

// Get handles GET /projects/:pid: projects:read.
//
// @Summary     Get a project
// @Description Needs projects:read.
// @ID          get_project
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} projectResponse
// @Failure     403 {object} deniedJSON "missing projects:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid} [get]
func (h *ProjectsHandler) Get(c *gin.Context) {
	res, err := h.ops.GetProject.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, h.toProjectResponse(res.Project))
}

// Delete handles DELETE /projects/:pid: the server permission
// projects:delete.
//
// @Summary     Delete a project
// @Description With its hosts, recordings and everything else in it; only its activity log
// @Description stays. Its agents are disconnected and refused from then on. Needs
// @Description projects:delete on the server.
// @ID          delete_project
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     204
// @Failure     403 {object} deniedJSON "missing projects:delete"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "its CA signs the server's own certificate"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid} [delete]
func (h *ProjectsHandler) Delete(c *gin.Context) {
	_, err := h.ops.DeleteProject.Do(c.Request.Context(), restCaller(c), &operations.DeleteProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// updateProjectRequest is the body for PATCH /projects/:pid. Pointer
// fields so "absent" and "explicitly false" stay distinguishable — a
// PATCH that omits the key must not silently turn the opt-in off.
type updateProjectRequest struct {
	AISummariesEnabled *bool   `json:"ai_summaries_enabled,omitempty"`
	LogForwardLevel    *string `json:"log_forward_level,omitempty" example:"warn"`
}

// Update handles PATCH /projects/:pid: the AI-summary opt-in and the
// agent log forwarding level, each projects:settings. Enabling
// summaries sends terminal output to a third party, and the
// forwarding level decides what host logs leave the hosts.
//
// @Summary     Change the settings of a project
// @Description ai_summaries_enabled sends terminal output to the AI service of the
// @Description server. log_forward_level says which log lines of the agents the server
// @Description gets: off, error, warn, info or debug. Needs projects:settings.
// @ID          update_project
// @Tags        projects
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body updateProjectRequest true "What changes"
// @Success     200 {object} projectResponse
// @Failure     400 {object} errorJSON "invalid body or level, or nothing to change"
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid} [patch]
func (h *ProjectsHandler) Update(c *gin.Context) {
	var req updateProjectRequest
	check := func() error {
		return h.ops.SetAISummaries.Check(c.Request.Context(), restCaller(c), &operations.SetAISummariesRequest{Project: c.Param("pid")})
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, check(), "invalid body")
		return
	}
	if req.AISummariesEnabled == nil && req.LogForwardLevel == nil {
		writeUnparsed(c, check(), "no updatable fields in body")
		return
	}
	ctx, caller, pid := c.Request.Context(), restCaller(c), c.Param("pid")
	var (
		res *operations.ProjectRow
		err error
	)
	// The level first: it is the field that can be malformed, and a
	// malformed one must change nothing.
	if req.LogForwardLevel != nil {
		res, err = h.ops.SetLogForwardLevel.Do(ctx, caller, &operations.SetLogForwardLevelRequest{Project: pid, Level: *req.LogForwardLevel})
		if err != nil {
			writeError(c, err)
			return
		}
	}
	if req.AISummariesEnabled != nil {
		res, err = h.ops.SetAISummaries.Do(ctx, caller, &operations.SetAISummariesRequest{Project: pid, Enabled: *req.AISummariesEnabled})
		if err != nil {
			writeError(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, h.toProjectResponse(res.Project))
}

// AddMember handles POST /projects/:pid/members: projects:settings,
// and every permission of the role given. The body names the user by
// user_id, or by username, which only adds someone who is no member yet.
//
// @Summary     Add a member, or change their role, the end of their access or their hosts
// @Description Name the user by user_id or by username; by username only somebody who is
// @Description not a member yet. The caller must hold every permission of the role, and
// @Description of the role the member has; one whose own access ends gives and changes nothing
// @Description that lasts longer. With ends_at the access ends by itself. With host_tags the member
// @Description sees only the hosts with all of these tags, and what is about the whole project is
// @Description refused. A new member, a wider role, a later end or other hosts answer
// @Description confirmation_required to a signed-in session without the header
// @Description X-Platypus-Confirmation: see confirm_identity. Needs projects:settings.
// @ID          add_project_member
// @Tags        projects
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body addMemberRequest true "The user and the role"
// @Success     204
// @Failure     400 {object} errorJSON "invalid body or role, an end that has passed, or no user has the username"
// @Failure     403 {object} deniedJSON "confirmation_required, or missing projects:settings"
// @Failure     404 {object} errorJSON "no such project or user"
// @Failure     409 {object} errorJSON "a member already, or the last admin whose access has no end and no limit"
// @Failure     429 {object} errorJSON "too many added by username; Retry-After says how long to wait"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/members [post]
func (h *ProjectsHandler) AddMember(c *gin.Context) {
	var req addMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.AddMember.Check(c.Request.Context(), restCaller(c), &operations.AddMemberRequest{Project: c.Param("pid")}), "%s", err)
		return
	}
	op := &operations.AddMemberRequest{Project: c.Param("pid"), UserID: req.UserID, Username: req.Username, Role: req.Role}
	if req.EndsAt != nil || req.NoEnd {
		end := memberEnd(req.EndsAt)
		op.EndsAt = &end
	}
	if len(req.HostTags) > 0 || req.AllHosts {
		op.HostTags = &req.HostTags
	}
	var wrong string
	switch {
	case req.EndsAt != nil && req.NoEnd:
		wrong = "give either ends_at or no_end"
	case len(req.HostTags) > 0 && req.AllHosts:
		wrong = "give either host_tags or all_hosts"
	case req.HostTags != nil && len(req.HostTags) == 0 && !req.AllHosts:
		wrong = "host_tags is empty: all_hosts gives every host"
	}
	if wrong != "" {
		writeUnparsed(c, h.ops.AddMember.Check(c.Request.Context(), restCaller(c), op), "%s", wrong)
		return
	}
	_, err := h.ops.AddMember.Do(c.Request.Context(), restCaller(c), op)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RemoveMember handles DELETE /projects/:pid/members/:uid:
// projects:settings. An unknown member is a 404.
//
// @Summary     Remove a member
// @Description The caller must hold every permission of the role the member has. Needs
// @Description projects:settings.
// @ID          remove_project_member
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       uid path string true "User ID"
// @Success     204
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such project or member"
// @Failure     409 {object} errorJSON "the last admin of the project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/members/{uid} [delete]
func (h *ProjectsHandler) RemoveMember(c *gin.Context) {
	_, err := h.ops.RemoveMember.Do(c.Request.Context(), restCaller(c), &operations.RemoveMemberRequest{
		Project: c.Param("pid"), UserID: c.Param("uid"),
	})
	writeDone(c, err)
}

// ListMembers handles GET /projects/:pid/members: projects:read.
//
// @Summary     List the members of a project
// @Description Needs projects:read.
// @ID          list_project_members
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} object{members=[]memberResponse}
// @Failure     403 {object} deniedJSON "missing projects:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/members [get]
func (h *ProjectsHandler) ListMembers(c *gin.Context) {
	res, err := h.ops.ListMembers.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]memberResponse, 0, len(res.Members))
	for _, m := range res.Members {
		out = append(out, memberResponse{UserID: m.UserID, Username: m.Username, Role: m.Role, EndsAt: endsAt(m.EndsAt), memberHosts: hostsOfMember(m.Hosts)})
	}
	c.JSON(http.StatusOK, gin.H{"members": out})
}

// roleChoice is a role a picker offers.
type roleChoice struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Assignable says whether the caller may give the role.
	Assignable bool `json:"assignable"`
	// Displays says whether a member with the role may have links for displays.
	Displays bool `json:"displays"`
	// Enrolls says whether a member with the role may make join keys.
	Enrolls bool `json:"enrolls"`
}

func writeRoleChoices(c *gin.Context, res *operations.AssignableRoles, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]roleChoice, 0, len(res.Roles))
	for _, r := range res.Roles {
		out = append(out, roleChoice{Slug: r.Role.Slug, Name: r.Role.Name, Description: r.Role.Description, Assignable: r.Assignable, Displays: r.Role.GivesDisplays(), Enrolls: slices.Contains(r.Role.Permissions, string(authz.HostsEnroll))})
	}
	c.JSON(http.StatusOK, gin.H{"roles": out})
}

// ListRoles handles GET /projects/:pid/roles: projects:read.
//
// @Summary     List the roles a member can have
// @Description assignable says whether the caller may give the role. Needs projects:read.
// @ID          list_project_roles
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} object{roles=[]roleChoice}
// @Failure     403 {object} deniedJSON "missing projects:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/roles [get]
func (h *ProjectsHandler) ListRoles(c *gin.Context) {
	res, err := h.ops.ListProjectRoles.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writeRoleChoices(c, res, err)
}

// RegisterV1ProjectsRoutes mounts the /projects surface. The routes
// carry authentication only; each operation declares the permission
// it needs.
func RegisterV1ProjectsRoutes(engine *gin.Engine, h *ProjectsHandler, rbac *RBAC) {
	auth := rbac.RequireAuth()
	engine.GET("/api/v1/projects", auth, h.List)
	engine.POST("/api/v1/projects", auth, h.Create)
	engine.GET("/api/v1/projects/:pid", auth, h.Get)
	engine.DELETE("/api/v1/projects/:pid", auth, h.Delete)
	engine.PATCH("/api/v1/projects/:pid", auth, h.Update)
	engine.GET("/api/v1/projects/:pid/members", auth, h.ListMembers)
	engine.GET("/api/v1/projects/:pid/roles", auth, h.ListRoles)
	engine.POST("/api/v1/projects/:pid/members", auth, h.AddMember)
	engine.DELETE("/api/v1/projects/:pid/members/:uid", auth, h.RemoveMember)
}
