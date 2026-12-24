package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/WangYihang/Platypus/internal/accessdoc"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// AccessDocumentsHandler serves /api/v1/access: what a page or an editor
// needs to write the document of a role or a token.
type AccessDocumentsHandler struct{ ops *operations.Service }

// NewAccessDocumentsHandler builds the handler.
func NewAccessDocumentsHandler(db *storage.DB) *AccessDocumentsHandler {
	return &AccessDocumentsHandler{ops: operations.New(operations.Deps{DB: db})}
}

// readAccessBody reads a body that is either a document of kind or, in
// plain, the request without one. A plain one has no document.
func readAccessBody(c *gin.Context, kind string, plain any) (*accessdoc.Parsed, error) {
	body, err := c.GetRawData()
	if err != nil {
		return nil, err
	}
	if accessdoc.Is(body) {
		return operations.ParseAccessDocument(body, kind), nil
	}
	return nil, binding.JSON.BindBody(body, plain)
}

// writeProblems answers a document that cannot be saved. check is the
// operation's Check, as for writeUnparsed.
func writeProblems(c *gin.Context, check error, doc *accessdoc.Parsed) {
	if check == nil {
		err := doc.Err()
		check = &operations.Error{Kind: apierror.CodeInvalidArgument, Msg: err.Error(), Err: err}
	}
	writeError(c, check)
}

// ifMatch is the ETag of If-Match, "" for none or any. A proxy that
// compresses answers makes an ETag a weak one.
func ifMatch(c *gin.Context) string {
	tag := strings.TrimPrefix(strings.TrimSpace(c.GetHeader("If-Match")), "W/")
	if tag == "*" {
		return ""
	}
	return tag
}

type accessCheckJSON struct {
	// Document is what would be saved, with files:* and the like written
	// out; absent while there are problems.
	Document *accessdoc.Document    `json:"document,omitempty" swaggertype:"object"`
	Problems []accessdoc.DocProblem `json:"problems"`
	Warnings []accessdoc.DocProblem `json:"warnings"`
	// Added and Removed are the permissions that change, for a new role or
	// token all of them.
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
	// ProjectsAdded and ProjectsRemoved are slugs, or "all".
	ProjectsAdded   []string `json:"projects_added"`
	ProjectsRemoved []string `json:"projects_removed"`
	// AddressesAdded and AddressesRemoved are where a token may be used
	// from, or "anywhere".
	AddressesAdded   []string `json:"addresses_added"`
	AddressesRemoved []string `json:"addresses_removed"`
	// SeenAddress is where this request came from, as the server sees it:
	// behind a proxy that it does not trust, the address of the proxy.
	SeenAddress string `json:"seen_address"`
}

// orEmpty is list, but never null in JSON.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// Check handles POST /api/v1/access/check.
//
// @Summary     Check the document of a role or a token
// @Description Changes nothing. The body is the document as somebody wrote it, also one with
// @Description mistakes. The answer is the one saving would give, with every problem and its
// @Description line. With role or token it is a change of that one. A role needs admin:roles, a
// @Description token a signed-in session.
// @ID          check_access_document
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       role  query string false "Slug of the role to change"
// @Param       token query string false "ID of the token to change"
// @Param       body  body  object true  "The document"
// @Success     200 {object} accessCheckJSON
// @Failure     403 {object} deniedJSON "the caller could not save any such document"
// @Failure     404 {object} errorJSON "no such role, or no such token of the caller"
// @Failure     409 {object} errorJSON "the token is revoked or expired"
// @Security    BearerAuth
// @Router      /api/v1/access/check [post]
func (h *AccessDocumentsHandler) Check(c *gin.Context) {
	req := &operations.CheckAccessRequest{Role: c.Query("role"), TokenID: c.Query("token")}
	body, err := c.GetRawData()
	if err != nil {
		writeUnparsed(c, h.ops.CheckAccess.Check(c.Request.Context(), restCaller(c), req), "invalid body")
		return
	}
	req.Text = body
	res, err := h.ops.CheckAccess.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, accessCheckJSON{
		Document: res.Document, Problems: orEmpty(res.Problems), Warnings: orEmpty(res.Warnings),
		Added: orEmpty(res.Added), Removed: orEmpty(res.Removed),
		ProjectsAdded: orEmpty(res.ProjectsAdded), ProjectsRemoved: orEmpty(res.ProjectsRemoved),
		AddressesAdded: orEmpty(res.AddressesAdded), AddressesRemoved: orEmpty(res.AddressesRemoved), SeenAddress: c.ClientIP(),
	})
}

// Schema handles GET /api/v1/access/schema.json.
//
// @Summary     JSON Schema of the documents
// @Description For an editor: the fields of a role and of a token, and the permissions of this
// @Description server.
// @ID          get_access_schema
// @Tags        account
// @Produce     json
// @Success     200 {object} object
// @Security    BearerAuth
// @Router      /api/v1/access/schema.json [get]
func (h *AccessDocumentsHandler) Schema(c *gin.Context) {
	c.JSON(http.StatusOK, accessdoc.Schema(authz.Permissions()))
}

type accessLevel struct {
	Kind   string   `json:"kind"`
	View   []string `json:"view"`
	Change []string `json:"change"`
}

type accessLevelsJSON struct {
	Levels []accessLevel `json:"levels"`
	// OneByOne are permissions that no level gives.
	OneByOne []string `json:"one_by_one"`
	// Server are permissions for the whole server: only a global role
	// gives them, and no token for chosen projects has them.
	Server []string `json:"server"`
	// Unused permissions are in older roles and allow nothing.
	Unused []string `json:"unused"`
}

// Levels handles GET /api/v1/access/levels.
//
// @Summary     How the permissions are grouped
// @Description For a form: for each kind of thing, what View gives and what Change adds.
// @ID          get_access_levels
// @Tags        account
// @Produce     json
// @Success     200 {object} accessLevelsJSON
// @Security    BearerAuth
// @Router      /api/v1/access/levels [get]
func (h *AccessDocumentsHandler) Levels(c *gin.Context) {
	out := accessLevelsJSON{OneByOne: slugs(authz.OneByOne), Server: slugs(authz.ServerPermissions()), Unused: slugs(authz.Unused)}
	for _, l := range authz.Levels {
		out.Levels = append(out.Levels, accessLevel{Kind: l.Kind, View: slugs(l.View), Change: slugs(l.Change)})
	}
	c.JSON(http.StatusOK, out)
}

func slugs(actions []authz.Action) []string {
	out := make([]string, len(actions))
	for i, a := range actions {
		out[i] = string(a)
	}
	return out
}

// RegisterV1AccessDocumentRoutes mounts /api/v1/access.
func RegisterV1AccessDocumentRoutes(engine *gin.Engine, h *AccessDocumentsHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/access")
	g.Use(rbac.RequireAuth())
	g.POST("/check", h.Check)
	g.GET("/schema.json", h.Schema)
	g.GET("/levels", h.Levels)
}
