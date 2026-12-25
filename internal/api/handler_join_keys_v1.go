package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

type joinKeysHandler struct{ ops *operations.Service }

type joinPolicyRequest struct {
	Enabled *bool `json:"enabled"`
}

// joinKey is what can be read of a join key, never its text.
type joinKey struct {
	KeyID         string     `json:"key_id" example:"plt_abcdefghij2345672345"`
	Description   string     `json:"description,omitempty"`
	CreatedByUser string     `json:"created_by_user"` // user id
	CreatedAt     time.Time  `json:"created_at"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"` // none: no end
	MaxUses       *int       `json:"max_uses,omitempty"`   // none: no limit
	Uses          int        `json:"uses"`
	Status        string     `json:"status" enums:"pending,consumed,expired,revoked"` // pending: it can be used
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	// Where new hosts connect to. IncludesServer: the key has it too.
	ServerEndpoint string                  `json:"server_endpoint"`
	IncludesServer bool                    `json:"includes_server"`
	Hosts          []string                `json:"hosts"`
	Networks       []string                `json:"networks"`
	Tags           []operations.JoinKeyTag `json:"tags"`
}

type createdJoinKey struct {
	// The key itself, for platypus-agent join. It is not shown again.
	Text string  `json:"text" example:"pjoin_eyJrIjoi..."`
	Key  joinKey `json:"key"`
}

func toJoinKey(t *storage.JoinToken, now time.Time) joinKey {
	k := joinKey{
		KeyID: t.TokenID, Description: t.Description, CreatedByUser: t.IssuedByUser, CreatedAt: t.IssuedAt,
		ExpiresAt: t.ExpiresAt, MaxUses: t.MaxUses, Uses: t.Uses, Status: string(t.Status(now)), RevokedAt: t.RevokedAt,
		ServerEndpoint: t.ServerEndpoint, IncludesServer: t.InKey,
		Hosts: append([]string{}, t.Addrs...), Networks: append([]string{}, t.Networks...), Tags: []operations.JoinKeyTag{},
	}
	for _, tag := range t.Tags {
		k.Tags = append(k.Tags, operations.JoinKeyTag{Key: tag[0], Value: tag[1]})
	}
	return k
}

// policy handles GET /projects/:pid/join_policy.
//
// @Summary     Whether hosts can join a project with a key
// @Description Needs projects:read. search says whether the hosts of the project answer new
// @Description hosts in their network; without it a key needs the server's address.
// @ID          get_join_policy
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.JoinPolicy
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/join_policy [get]
func (h *joinKeysHandler) policy(c *gin.Context) {
	res, err := h.ops.GetJoinPolicy.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// setPolicy handles PUT /projects/:pid/join_policy.
//
// @Summary     Let hosts join a project with a key
// @Description Switching it off refuses all join keys; they work again when it is switched on.
// @Description Needs projects:settings.
// @ID          set_join_policy
// @Tags        enrollment
// @Accept      json
// @Produce     json
// @Param       pid  path string            true "Project id"
// @Param       body body joinPolicyRequest true "The switch"
// @Success     200 {object} operations.JoinPolicy
// @Failure     400 {object} errorJSON "no switch in the body"
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/join_policy [put]
func (h *joinKeysHandler) setPolicy(c *gin.Context) {
	req := joinPolicyRequest{}
	op := &operations.SetJoinPolicyRequest{Project: c.Param("pid")}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.SetJoinPolicy.Check(c.Request.Context(), restCaller(c), op), "%s", err)
		return
	}
	op.Enabled = req.Enabled
	res, err := h.ops.SetJoinPolicy.Do(c.Request.Context(), restCaller(c), op)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// create handles POST /projects/:pid/join-keys.
//
// @Summary     Create a join key
// @Description A new host that has it joins the project by itself, approved, with
// @Description platypus-agent join. The key is in the answer and is shown only this once.
// @Description Needs hosts:enroll, and projects:settings for a tag that decides which hosts a member sees.
// @ID          create_join_key
// @Tags        enrollment
// @Accept      json
// @Produce     json
// @Param       pid  path string                          true "Project id"
// @Param       body body operations.CreateJoinKeyRequest true "What the key allows"
// @Success     201 {object} createdJoinKey
// @Failure     400 {object} errorJSON "a value is not allowed"
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "switched off, no host would answer, or too many keys"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/join-keys [post]
func (h *joinKeysHandler) create(c *gin.Context) {
	req := operations.CreateJoinKeyRequest{Project: c.Param("pid")}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.CreateJoinKey.Check(c.Request.Context(), restCaller(c), &req), "%s", err)
		return
	}
	res, err := h.ops.CreateJoinKey.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, createdJoinKey{Text: res.Text, Key: toJoinKey(res.Key, time.Now())})
}

// list handles GET /projects/:pid/join-keys.
//
// @Summary     List join keys
// @Description Those that can be used, newest first, without the keys themselves. Needs hosts:enroll.
// @ID          list_join_keys
// @Tags        enrollment
// @Produce     json
// @Param       pid    path  string true  "Project id"
// @Param       include_inactive query bool false "Also revoked, used up and expired ones"
// @Param       host   query string false "Host id: only keys that it joined with"
// @Param       made_by query string false "User id: only keys that they made"
// @Param       limit  query int    false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} object{keys=[]joinKey,next_cursor=string}
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/join-keys [get]
func (h *joinKeysHandler) list(c *gin.Context) {
	res, err := h.ops.ListJoinKeys.Do(c.Request.Context(), restCaller(c), &operations.ListJoinKeysRequest{
		Project: c.Param("pid"), IncludeInactive: c.Query("include_inactive") == "true", HostID: c.Query("host"), MadeBy: c.Query("made_by"), ListPage: listPage(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	now := time.Now()
	out := make([]joinKey, 0, len(res.Keys))
	for _, t := range res.Keys {
		out = append(out, toJoinKey(t, now))
	}
	c.JSON(http.StatusOK, paged(gin.H{"keys": out}, res.NextCursor))
}

// revoke handles DELETE /projects/:pid/join-keys/:kid.
//
// @Summary     Revoke a join key
// @Description No host can join with it any more; those that did stay. Needs hosts:enroll.
// @ID          revoke_join_key
// @Tags        enrollment
// @Param       pid path string true "Project ID"
// @Param       kid path string true "Key id" example(plt_abcdefghij2345672345)
// @Success     204
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project or key"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/join-keys/{kid} [delete]
func (h *joinKeysHandler) revoke(c *gin.Context) {
	_, err := h.ops.RevokeJoinKey.Do(c.Request.Context(), restCaller(c), &operations.JoinKeyRequest{Project: c.Param("pid"), KeyID: c.Param("kid")})
	writeDone(c, err)
}

// JoinKeyDeps is what the routes of join keys need.
type JoinKeyDeps struct {
	DB         *storage.DB
	Enrollment *enrollment.Service
	Settings   *settings.Registry
	OwnHosts   func(string) bool // operations.Deps.OwnHost
}

// RegisterV1JoinKeyRoutes mounts the keys by which hosts join by themselves
// (#680).
func RegisterV1JoinKeyRoutes(engine *gin.Engine, rbac *RBAC, d JoinKeyDeps) {
	deps := rbac.deps(nil)
	deps.DB, deps.Enrollment, deps.Settings, deps.OwnHost = d.DB, d.Enrollment, d.Settings, d.OwnHosts
	h := &joinKeysHandler{ops: operations.New(deps)}
	grp := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	grp.GET("/join_policy", h.policy)
	grp.PUT("/join_policy", h.setPolicy)
	grp.POST("/join-keys", h.create)
	grp.GET("/join-keys", h.list)
	grp.DELETE("/join-keys/:kid", h.revoke)
}
