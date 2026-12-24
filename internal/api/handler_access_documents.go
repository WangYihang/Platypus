package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/WangYihang/Platypus/internal/accessdoc"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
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
	// gin reads the first value only: a document with a comma too many after
	// it would count as a plain body without any limit.
	if !json.Valid(body) {
		return nil, errors.New("not one JSON value")
	}
	if accessdoc.Is(body, kind) {
		return operations.ParseAccessDocument(body, kind), nil
	}
	if kind == accessdoc.KindToken {
		if err := knownFields(body, plain); err != nil {
			return nil, err
		}
	}
	return nil, binding.JSON.BindBody(body, plain)
}

// unknownFieldsError names fields that the request does not have.
type unknownFieldsError []string

func (e unknownFieldsError) Error() string {
	const most = 5 // of the names of somebody's mistake
	return fmt.Sprintf("unknown fields: %q", []string(e[:min(len(e), most)]))
}

// knownFields refuses a body with a field that plain, a struct, does not
// have: it may be meant as a limit.
func knownFields(body []byte, plain any) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return err
	}
	typ := reflect.TypeOf(plain).Elem()
	var unknown unknownFieldsError
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		_, known := typ.FieldByNameFunc(func(field string) bool {
			f, _ := typ.FieldByName(field)
			tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			return strings.EqualFold(tag, name) // as encoding/json does
		})
		if !known {
			unknown = append(unknown, name)
		}
	}
	if unknown != nil {
		return unknown
	}
	return nil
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
	// SeenRange is what to allow for it: an IPv6 address changes within its
	// network.
	SeenRange string `json:"seen_range"`
}

// seenAddress is where the request came from, in the spelling that a document
// can have, and the range to allow for it.
func seenAddress(c *gin.Context) (address, allow string) {
	if a, ok := optoken.ClientAddress(c.ClientIP()); ok {
		return a.String(), optoken.OfferedRange(a)
	}
	return c.ClientIP(), c.ClientIP()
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
// @Param       kind  query string false "What a new one must be" Enums(role, token)
// @Param       role  query string false "Slug of the role to change"
// @Param       token query string false "ID of the token to change"
// @Param       body  body  object true  "The document"
// @Success     200 {object} accessCheckJSON
// @Failure     400 {object} errorJSON "another kind"
// @Failure     403 {object} deniedJSON "the caller could not save any such document"
// @Failure     404 {object} errorJSON "no such role, or no such token of the caller"
// @Failure     409 {object} errorJSON "the token is revoked or expired"
// @Security    BearerAuth
// @x-example   {"version": 1, "kind": "token", "name": "deploy-web", "projects": ["web"], "permissions": ["files:*", "hosts:read"], "expires_in_days": 90}
// @Router      /api/v1/access/check [post]
func (h *AccessDocumentsHandler) Check(c *gin.Context) {
	req := &operations.CheckAccessRequest{Role: c.Query("role"), TokenID: c.Query("token"), Kind: c.Query("kind")}
	body, err := c.GetRawData()
	if err != nil {
		writeUnparsed(c, h.ops.CheckAccess.Check(c.Request.Context(), restCaller(c), req), "invalid body")
		return
	}
	if !slices.Contains([]string{"", accessdoc.KindRole, accessdoc.KindToken}, req.Kind) {
		writeUnparsed(c, h.ops.CheckAccess.Check(c.Request.Context(), restCaller(c), req), "kind must be role or token")
		return
	}
	req.Text = body
	res, err := h.ops.CheckAccess.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	seen, seenRange := seenAddress(c)
	c.JSON(http.StatusOK, accessCheckJSON{
		Document: res.Document, Problems: orEmpty(res.Problems), Warnings: orEmpty(res.Warnings),
		Added: orEmpty(res.Added), Removed: orEmpty(res.Removed),
		ProjectsAdded: orEmpty(res.ProjectsAdded), ProjectsRemoved: orEmpty(res.ProjectsRemoved),
		AddressesAdded: orEmpty(res.AddressesAdded), AddressesRemoved: orEmpty(res.AddressesRemoved), SeenAddress: seen, SeenRange: seenRange,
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
