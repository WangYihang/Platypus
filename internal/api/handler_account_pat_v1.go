package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/accessdoc"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// AccountPATHandler serves the caller's personal access tokens at
// /api/v1/account/pat (internal/operations/ops_account_tokens.go). Only the
// POST response has the token itself.
type AccountPATHandler struct {
	ops *operations.Service
}

// NewAccountPATHandler builds the handler; verifier is told about
// every revoked token.
func NewAccountPATHandler(db *storage.DB, verifier *TokenVerifier) *AccountPATHandler {
	return &AccountPATHandler{ops: operations.New(operations.Deps{
		DB: db, Hooks: operations.Hooks{TokenRevoked: tokenRevokedHook(verifier)},
	})}
}

// PAT lifetime bounds (operations.DefaultPATTTL and friends).
const (
	DefaultPATTTL = operations.DefaultPATTTL
	MinPATTTL     = operations.MinPATTTL
	MaxPATTTL     = operations.MaxPATTTL
)

// --- Wire shapes ----------------------------------------------------------

type issueAccountPATRequest struct {
	Name        string   `json:"name" example:"backup"`
	Description string   `json:"description,omitempty"`
	Scopes      []string `json:"scopes,omitempty" example:"hosts:read,files:read"`
	TTLSeconds  int      `json:"ttl_seconds,omitempty" example:"2592000"`
	// MCP marks a token made for an AI agent.
	MCP bool `json:"mcp,omitempty"`
}

// issueAccountPATResponse is the only place the PAT plaintext leaves
// the server. Returned ONCE on issue; clients must persist it
// immediately (mirrors the `git remote add ... https://ghp_...`
// experience).
type issueAccountPATResponse struct {
	TokenID string   `json:"token_id"`
	Token   string   `json:"token"` // pat_<id>.<secret>
	Name    string   `json:"name"`
	Scopes  []string `json:"scopes"`
	// AllProjects: it works in every project of its owner; else only in
	// Projects, by their slugs.
	AllProjects bool     `json:"all_projects"`
	Projects    []string `json:"projects,omitempty"`
	// Addresses is where it may be used from; absent for anywhere.
	Addresses []string  `json:"addresses,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	// OldSecret is there after a new secret, while the one before works, too.
	OldSecret *oldSecretJSON `json:"old_secret,omitempty"`
}

// accountPATListItem is the redacted shape returned by List / Get.
// SecretHash never leaves the storage layer; this struct couldn't
// surface it even by accident.
type accountPATListItem struct {
	TokenID     string   `json:"token_id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Scopes      []string `json:"scopes"`
	// AllProjects: the token works in every project of its owner; else
	// only in Projects, by their slugs.
	AllProjects bool     `json:"all_projects"`
	Projects    []string `json:"projects,omitempty"`
	// Addresses is where it may be used from; absent for anywhere.
	Addresses  []string   `json:"addresses,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP string     `json:"last_used_ip,omitempty"`
	Revoked    bool       `json:"revoked"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	// MCPClient is the AI client that last connected with the token over
	// MCP: absent for an ordinary token, "" for one made for an AI agent
	// that has not connected yet.
	MCPClient *string `json:"mcp_client,omitempty"`
	// OldSecret is there while the secret before the current one works, too.
	OldSecret *oldSecretJSON `json:"old_secret,omitempty"`
}

// accountPATDetail is one token, also as the document that PUT takes.
type accountPATDetail struct {
	accountPATListItem
	Document accessdoc.Document `json:"document" swaggertype:"object"`
	// PermissionUse is how the token used its permissions; only in the
	// answer of GET.
	PermissionUse *permissionUseJSON `json:"permission_use,omitempty"`
}

// permissionUseJSON says which permissions a token used and which it lacked.
// What another replica of the server knows is up to a minute late.
type permissionUseJSON struct {
	// Since is from when on this is known: nothing says what the token did
	// before.
	Since time.Time `json:"since"`
	// Permissions has those that were used or refused since then.
	Permissions []permissionUseItem `json:"permissions"`
}

type permissionUseItem struct {
	Permission string     `json:"permission"`
	UsedAt     *time.Time `json:"used_at,omitempty"`
	// RefusedAt is when a call last failed because this permission was
	// missing, in the token or in the role of its owner.
	RefusedAt *time.Time `json:"refused_at,omitempty"`
	// Refused is how many calls failed for that.
	Refused int64 `json:"refused"`
}

// timeOrNil leaves a zero time out of the JSON.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func toPermissionUseJSON(p *operations.PATDetail) *permissionUseJSON {
	out := &permissionUseJSON{Since: p.UsesSince, Permissions: make([]permissionUseItem, len(p.Uses))}
	for i, u := range p.Uses {
		out.Permissions[i] = permissionUseItem{Permission: u.Permission, UsedAt: timeOrNil(u.UsedAt), RefusedAt: timeOrNil(u.RefusedAt), Refused: u.Refused}
	}
	return out
}

func toAccountPATDetail(p *operations.PATRow) accountPATDetail {
	return accountPATDetail{accountPATListItem: toAccountPATListItem(p), Document: p.Document()}
}

func toAccountPATListItem(p *operations.PATRow) accountPATListItem {
	return accountPATListItem{
		TokenID:     p.TokenID,
		Name:        p.Name,
		Description: p.Description,
		Scopes:      orEmpty(p.Scopes), // an old token may have none
		AllProjects: p.Projects.All,
		Projects:    p.ProjectSlugs,
		Addresses:   p.Addresses,
		CreatedAt:   p.CreatedAt,
		ExpiresAt:   p.ExpiresAt,
		LastUsedAt:  p.LastUsedAt,
		LastUsedIP:  p.LastUsedIP,
		Revoked:     p.Revoked,
		RevokedAt:   p.RevokedAt,
		MCPClient:   p.MCPClient,
		OldSecret:   toOldSecretJSON(p.PAT),
	}
}

// --- Handlers --------------------------------------------------------------

// Issue handles POST /api/v1/account/pat. Only a browser session may
// issue a token: a token cannot mint further tokens.
//
// @Summary     Create a personal access token
// @Description The token is in the answer and is shown only this once. Its scopes must be
// @Description permissions the caller holds; without any it gets all of them. ttl_seconds
// @Description is 90 days by default and at most a year. Needs a signed-in session: a
// @Description token cannot create another one.
// @Description
// @Description The body can also be a document of kind token, which can limit it to chosen
// @Description projects: see /api/v1/access/schema.json. A mistake in it is answered with
// @Description problems. A field that neither of the two has is refused.
// @Description Answers confirmation_required without the header X-Platypus-Confirmation: see
// @Description confirm_identity.
// @ID          issue_pat
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body issueAccountPATRequest true "The token"
// @Success     201 {object} issueAccountPATResponse
// @Failure     400 {object} problemsJSON "no name, ttl_seconds too short, an unknown field, or problems in the document"
// @Failure     403 {object} deniedJSON "confirmation_required, a scope the caller does not hold, or not a session"
// @Security    BearerAuth
// @Router      /api/v1/account/pat [post]
func (h *AccountPATHandler) Issue(c *gin.Context) {
	caller := restCaller(c)
	var req issueAccountPATRequest
	doc, err := readAccessBody(c, accessdoc.KindToken, &req)
	if err != nil {
		msg := "invalid body"
		if unknown := (unknownFieldsError)(nil); errors.As(err, &unknown) {
			msg = unknown.Error()
		}
		writeUnparsed(c, h.ops.IssuePAT.Check(c.Request.Context(), caller, nil), "%s", msg)
		return
	}
	res, err := h.ops.IssuePAT.Do(c.Request.Context(), caller, &operations.IssuePATRequest{
		Name: req.Name, Description: req.Description, Scopes: req.Scopes, TTLSeconds: req.TTLSeconds, MCP: req.MCP, Document: doc,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toIssuedPAT(res))
}

func toIssuedPAT(res *operations.NewPAT) issueAccountPATResponse {
	return issueAccountPATResponse{
		TokenID:     res.PAT.TokenID,
		Token:       res.Token,
		Name:        res.PAT.Name,
		Scopes:      res.PAT.Scopes,
		AllProjects: res.PAT.Projects.All,
		Projects:    res.PAT.ProjectSlugs,
		Addresses:   res.PAT.Addresses,
		CreatedAt:   res.PAT.CreatedAt,
		ExpiresAt:   res.PAT.ExpiresAt,
		OldSecret:   toOldSecretJSON(res.PAT.PAT),
	}
}

// List handles GET /api/v1/account/pat?include_revoked=bool: the
// caller's own tokens.
//
// @Summary     List your personal access tokens
// @Description Without the tokens themselves.
// @ID          list_pats
// @Tags        account
// @Produce     json
// @Param       include_revoked query bool false "Also the revoked ones"
// @Success     200 {object} object{tokens=[]accountPATListItem}
// @Security    BearerAuth
// @Router      /api/v1/account/pat [get]
func (h *AccountPATHandler) List(c *gin.Context) {
	res, err := h.ops.ListPATs.Do(c.Request.Context(), restCaller(c),
		&operations.ListPATsRequest{IncludeRevoked: c.Query("include_revoked") == "true"})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]accountPATListItem, 0, len(res.Tokens))
	for _, pt := range res.Tokens {
		out = append(out, toAccountPATListItem(pt))
	}
	c.JSON(http.StatusOK, gin.H{"tokens": out})
}

// Get handles GET /api/v1/account/pat/:tid: one of the caller's
// tokens; anyone else's is "not found".
//
// @Summary     Get one of your personal access tokens
// @Description Its document is what a change starts from; the ETag says which state of it.
// @Description permission_use says when it last used each permission, and which it lacked.
// @ID          get_pat
// @Tags        account
// @Produce     json
// @Param       tid path string true "Token ID"
// @Success     200 {object} accountPATDetail
// @Header      200 {string} ETag "for If-Match"
// @Failure     404 {object} errorJSON "no such token of the caller"
// @Security    BearerAuth
// @Router      /api/v1/account/pat/{tid} [get]
func (h *AccountPATHandler) Get(c *gin.Context) {
	pat, err := h.ops.GetPAT.Do(c.Request.Context(), restCaller(c), &operations.PATRequest{TokenID: c.Param("tid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("ETag", pat.ETag())
	out := toAccountPATDetail(pat.PATRow)
	out.PermissionUse = toPermissionUseJSON(pat)
	c.JSON(http.StatusOK, out)
}

// Update handles PUT /api/v1/account/pat/:tid.
//
// @Summary     Change one of your personal access tokens
// @Description The body is a document of kind token (/api/v1/access/schema.json), without
// @Description expires_in_days: the token keeps its secret and its end. What it has open is
// @Description checked again at once. Needs a signed-in session.
// @Description
// @Description A permission, a project or an address more answers confirmation_required without the
// @Description header X-Platypus-Confirmation: see confirm_identity.
// @ID          update_pat
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       tid path string true "Token ID"
// @Param       If-Match header string false "ETag of the token the change was made from"
// @Param       body body object true "The document"
// @Success     200 {object} accountPATDetail
// @Header      200 {string} ETag "for If-Match"
// @Failure     400 {object} problemsJSON "problems in the document"
// @Failure     403 {object} deniedJSON "confirmation_required, or not a session"
// @Failure     404 {object} errorJSON "no such token of the caller"
// @Failure     409 {object} errorJSON "changed_meanwhile, or the token is revoked or expired"
// @Security    BearerAuth
// @x-example   {"version": 1, "kind": "token", "name": "deploy-web", "projects": ["web"], "permissions": ["files:*", "hosts:read"]}
// @Router      /api/v1/account/pat/{tid} [put]
func (h *AccountPATHandler) Update(c *gin.Context) {
	req := &operations.UpdatePATRequest{TokenID: c.Param("tid"), IfMatch: ifMatch(c)}
	body, err := c.GetRawData()
	if err != nil {
		writeUnparsed(c, h.ops.UpdatePAT.Check(c.Request.Context(), restCaller(c), req), "invalid body")
		return
	}
	req.Document = operations.ParseAccessDocument(body, accessdoc.KindToken)
	pat, err := h.ops.UpdatePAT.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("ETag", pat.ETag())
	c.JSON(http.StatusOK, toAccountPATDetail(pat))
}

// ListMyPermissions handles GET /api/v1/account/permissions: every
// permission the caller holds somewhere (global role and project
// roles), which is what a token they issue may carry. The issue dialog
// offers exactly these scopes.
//
// @Summary     List your permissions
// @Description Every permission the caller holds in at least one project or on the
// @Description server: what a token of theirs may have as scopes.
// @ID          list_my_permissions
// @Tags        account
// @Produce     json
// @Success     200 {object} object{permissions=[]string}
// @Security    BearerAuth
// @Router      /api/v1/account/permissions [get]
func (h *AccountPATHandler) ListMyPermissions(c *gin.Context) {
	res, err := h.ops.ListMyPermissions.Do(c.Request.Context(), restCaller(c), nil)
	if err != nil {
		writeError(c, err)
		return
	}
	perms := res.Permissions
	if perms == nil {
		perms = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"permissions": perms})
}

type permissionAccess struct {
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Held        bool   `json:"held"`
}

type accessResponse struct {
	Permissions []permissionAccess `json:"permissions"`
	// HostTags: the caller sees only the hosts of the project with all of these
	// tags. Left out for every host.
	HostTags []string `json:"host_tags,omitempty"`
}

// Access handles GET /api/v1/account/access?project=<id>: every
// permission and whether the caller may use it, on the server and in the
// project. A UI offers what is held; each request is checked again.
//
// @Summary     Say what you may do
// @Description Every permission, and whether the caller holds it on the server or in the
// @Description project. A project the caller is not in answers like one that does not
// @Description exist: nothing in it is held. Without a project, activity:read is about the
// @Description activity log of the whole server.
// @ID          get_access
// @Tags        account
// @Produce     json
// @Param       project query string false "Project ID; only the server without it"
// @Success     200 {object} accessResponse
// @Security    BearerAuth
// @Router      /api/v1/account/access [get]
func (h *AccountPATHandler) Access(c *gin.Context) {
	res, err := h.ops.GetAccess.Do(c.Request.Context(), restCaller(c), &operations.AccessRequest{Project: c.Query("project")})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]permissionAccess, len(res.Permissions))
	for i, p := range res.Permissions {
		out[i] = permissionAccess(p)
	}
	tags, _ := res.Hosts.Tags()
	c.JSON(http.StatusOK, accessResponse{Permissions: out, HostTags: tags})
}

// Revoke handles DELETE /api/v1/account/pat/:tid. Idempotent, and 204
// for a token that is missing or someone else's too, so existence does
// not leak.
//
// @Summary     Revoke one of your personal access tokens
// @Description Also answers 204 when there is no such token. Needs a signed-in session: a
// @Description token can revoke only itself.
// @ID          revoke_pat
// @Tags        account
// @Produce     json
// @Param       tid path string true "Token ID"
// @Success     204
// @Failure     403 {object} deniedJSON "not a session, nor this token"
// @Security    BearerAuth
// @Router      /api/v1/account/pat/{tid} [delete]
func (h *AccountPATHandler) Revoke(c *gin.Context) {
	caller, id := restCaller(c), c.Param("tid")
	var err error
	if caller.Token && caller.TokenID == id {
		// A token may end itself, but change nothing else of the account.
		_, err = h.ops.Logout.Do(c.Request.Context(), caller, nil)
	} else {
		_, err = h.ops.RevokePAT.Do(c.Request.Context(), caller, &operations.PATRequest{TokenID: id})
	}
	if err != nil && !operations.ObjectMissing(err, operations.PersonalPAT) {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RegisterV1AccountPATRoutes mounts the user-self PAT routes and the
// /api/v1/account/permissions and /access reflectors behind RequireAuth. The
// operations enforce "browser session only" on changes, and ownership.
func RegisterV1AccountPATRoutes(engine *gin.Engine, h *AccountPATHandler, rbac *RBAC) {
	auth := engine.Group("/api/v1/account").Use(rbac.RequireAuth())
	auth.GET("/permissions", h.ListMyPermissions)
	auth.GET("/access", h.Access)
	g := engine.Group("/api/v1/account/pat")
	g.Use(rbac.RequireAuth())
	{
		g.POST("", h.Issue)
		g.GET("", h.List)
		g.GET("/:tid", h.Get)
		g.PUT("/:tid", h.Update)
		g.DELETE("/:tid", h.Revoke)
		g.POST("/:tid/secret", h.NewSecret)
		g.DELETE("/:tid/old_secret", h.EndOldSecret)
	}
}
