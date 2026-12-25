package api

import (
	"encoding/pem"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
)

// CAHandler serves a project's PKI: initialise / fetch the project
// CA, list and revoke issued certs, and publish its CRL. Thin adapters
// over the PKI operations (projects:pki). PKI is optional; without
// `PLATYPUS_CA_KEK` the signing endpoints answer 503.
type CAHandler struct {
	ops  *operations.Service
	deps operations.Deps
}

func NewCAHandler(db *storage.DB, svc *pki.Service) *CAHandler {
	deps := operations.Deps{DB: db, PKI: svc}
	return &CAHandler{deps: deps, ops: operations.New(deps)}
}

// WithAgentLinks lets revoking a certificate end the live links that
// proved it, on every replica.
func (h *CAHandler) WithAgentLinks(links *core.AgentLinkService) *CAHandler {
	h.deps.Links = links
	h.ops = operations.New(h.deps)
	return h
}

// --- Response shapes ------------------------------------------------

type caResponse struct {
	ProjectID     string    `json:"project_id"`
	CertPEM       string    `json:"cert_pem"`
	CreatedAt     time.Time `json:"created_at"`
	CreatedByUser string    `json:"created_by_user"`
	SerialCounter int64     `json:"serial_counter"`
}

type issuedCertItem struct {
	Serial        int64      `json:"serial"`
	ProjectID     string     `json:"project_id"`
	AgentID       string     `json:"agent_id,omitempty"`
	CertPEM       string     `json:"cert_pem"`
	PubKeyPEM     string     `json:"pubkey_pem"`
	IssuedAt      time.Time  `json:"issued_at"`
	NotBefore     time.Time  `json:"not_before"`
	NotAfter      time.Time  `json:"not_after"`
	IssuedReason  string     `json:"issued_reason"`
	IssuedByUser  string     `json:"issued_by_user,omitempty"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	RevokedReason string     `json:"revoked_reason,omitempty"`
	Active        bool       `json:"active"`
}

func toCertItem(c *storage.IssuedCert, now time.Time) issuedCertItem {
	return issuedCertItem{
		Serial:        c.Serial,
		ProjectID:     c.ProjectID,
		AgentID:       c.AgentID,
		CertPEM:       c.CertPEM,
		PubKeyPEM:     c.PubKeyPEM,
		IssuedAt:      c.IssuedAt,
		NotBefore:     c.NotBefore,
		NotAfter:      c.NotAfter,
		IssuedReason:  c.IssuedReason,
		IssuedByUser:  c.IssuedByUser,
		RevokedAt:     c.RevokedAt,
		RevokedReason: c.RevokedReason,
		Active:        c.IsActive(now),
	}
}

// --- Handlers -------------------------------------------------------

func writeCA(c *gin.Context, ca *storage.ProjectCA, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, caResponse{
		ProjectID:     ca.ProjectID,
		CertPEM:       ca.CertPEM,
		CreatedAt:     ca.CreatedAt,
		CreatedByUser: ca.CreatedByUser,
		SerialCounter: ca.SerialCounter,
	})
}

// GetCA handles GET /api/v1/projects/:pid/ca. 404 until an admin
// initialises the CA with POST.
//
// @Summary     Get the certificate authority of a project
// @Description It signs the certificates of the agents. Needs projects:pki.
// @ID          get_project_ca
// @Tags        pki
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} caResponse
// @Failure     403 {object} deniedJSON "missing projects:pki"
// @Failure     404 {object} errorJSON "no such project, or it has no authority yet"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/ca [get]
func (h *CAHandler) GetCA(c *gin.Context) {
	ca, err := h.ops.GetCA.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writeCA(c, ca, err)
}

// InitCA handles POST /api/v1/projects/:pid/ca. Idempotent: again, it
// returns the existing CA.
//
// @Summary     Create the certificate authority of a project
// @Description Answers the existing one if there is one. Needs projects:pki.
// @ID          init_project_ca
// @Tags        pki
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} caResponse
// @Failure     403 {object} deniedJSON "missing projects:pki"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/ca [post]
func (h *CAHandler) InitCA(c *gin.Context) {
	ca, err := h.ops.InitCA.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writeCA(c, ca, err)
}

// ListCerts handles GET /api/v1/projects/:pid/certs.
// ?active=true (default) hides revoked and expired rows. Paged,
// highest serial first: ?limit= (default 50, at most 200) and ?cursor=
// (next_cursor of the previous page).
//
// @Summary     List the certificates of agents
// @Description Highest serial number first. Needs projects:pki.
// @ID          list_issued_certs
// @Tags        pki
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       active query bool false "false: also revoked and expired ones (default true)"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} object{certs=[]issuedCertItem,next_cursor=string}
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing projects:pki"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/certs [get]
func (h *CAHandler) ListCerts(c *gin.Context) {
	res, err := h.ops.ListCerts.Do(c.Request.Context(), restCaller(c), &operations.ListCertsRequest{
		Project: c.Param("pid"), ActiveOnly: c.DefaultQuery("active", "true") == "true", ListPage: listPage(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]issuedCertItem, 0, len(res.Certs))
	for _, cc := range res.Certs {
		out = append(out, toCertItem(cc, res.At))
	}
	c.JSON(http.StatusOK, paged(gin.H{"certs": out}, res.NextCursor))
}

// RevokeCert handles DELETE /api/v1/projects/:pid/certs/:serial.
// Idempotent; an unknown serial is a 404.
//
// @Summary     Revoke a certificate of an agent
// @Description Its agent cannot connect with it again. Revoking it again changes nothing.
// @Description Needs projects:pki.
// @ID          revoke_issued_cert
// @Tags        pki
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       serial path string true "Serial number" example(1)
// @Param       reason query string false "Why, for the activity log"
// @Success     204
// @Failure     400 {object} errorJSON "the serial number is not a number"
// @Failure     403 {object} deniedJSON "missing projects:pki"
// @Failure     404 {object} errorJSON "no such project or certificate"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/certs/{serial} [delete]
func (h *CAHandler) RevokeCert(c *gin.Context) {
	caller := restCaller(c)
	req := &operations.RevokeCertRequest{Project: c.Param("pid"), Reason: c.Query("reason")}
	serial, err := strconv.ParseInt(c.Param("serial"), 10, 64)
	if err != nil {
		writeUnparsed(c, h.ops.RevokeCert.Check(c.Request.Context(), caller, req), "invalid serial")
		return
	}
	req.Serial = serial
	_, err = h.ops.RevokeCert.Do(c.Request.Context(), caller, req)
	writeDone(c, err)
}

// CRL handles GET /api/v1/projects/:pid/crl: the project's RFC 5280
// CRL, DER by default, PEM with ?format=pem.
//
// @Summary     Get the list of revoked certificates
// @Description An RFC 5280 list, as DER or PEM. Needs projects:pki.
// @ID          build_crl
// @Tags        pki
// @Produce     application/pkix-crl,application/x-pem-file,json
// @Param       pid path string true "Project ID"
// @Param       format query string false "pem for PEM; DER without it" Enums(pem)
// @Success     200 {file} file
// @Failure     403 {object} deniedJSON "missing projects:pki"
// @Failure     404 {object} errorJSON "no such project, or it has no authority yet"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/crl [get]
func (h *CAHandler) CRL(c *gin.Context) {
	res, err := h.ops.BuildCRL.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	if c.Query("format") == "pem" {
		c.Header("Content-Type", "application/x-pem-file")
		_ = pem.Encode(c.Writer, &pem.Block{Type: "X509 CRL", Bytes: res.DER})
		return
	}
	c.Header("Content-Type", "application/pkix-crl")
	_, _ = c.Writer.Write(res.DER)
}

// RegisterV1CARoutes wires the CA surface behind authentication; the
// operations require projects:pki in the project.
func RegisterV1CARoutes(engine *gin.Engine, h *CAHandler, rbac *RBAC) {
	grp := engine.Group("/api/v1/projects/:pid")
	grp.Use(rbac.RequireAuth())
	{
		grp.GET("/ca", h.GetCA)
		grp.POST("/ca", h.InitCA)
		grp.GET("/certs", h.ListCerts)
		grp.DELETE("/certs/:serial", h.RevokeCert)
		grp.GET("/crl", h.CRL)
	}
}
