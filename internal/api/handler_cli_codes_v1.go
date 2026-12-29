package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/operations"
)

// WithCodes keeps the codes that sign a command line in
// (internal/operations/ops_cli_codes.go) where codes says: with several
// replicas, or to end them with the session at once.
func (h *AuthHandler) WithCodes(codes authn.Codes) *AuthHandler {
	h.deps.Codes = codes
	h.ops = operations.New(h.deps)
	return h
}

type issueCLICodeRequest struct {
	// Name is that of the token, for example "platypus-cli on laptop".
	Name       string   `json:"name"`
	Scopes     []string `json:"scopes,omitempty"`
	TTLSeconds int      `json:"ttl_seconds,omitempty"`
}

type issueCLICodeResponse struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

type exchangeCLICodeRequest struct {
	Code string `json:"code" binding:"required" example:"the-code-from-the-web-ui"`
}

type exchangeCLICodeResponse struct {
	issueAccountPATResponse
	Username string `json:"username"`
}

// IssueCLICode handles POST /api/v1/account/cli-codes.
//
// @Summary     Get a code that signs a command line in
// @Description Whoever sends the code to exchange_cli_code within a minute gets a personal
// @Description access token with this name, these scopes and this lifetime, once. The rules
// @Description are those of issue_pat: it needs a signed-in session, and ends with it.
// @Description Answers confirmation_required without the header X-Platypus-Confirmation: see
// @Description confirm_identity.
// @ID          issue_cli_code
// @x-web-ui    true
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body issueCLICodeRequest true "The token that the code is for"
// @Success     201 {object} issueCLICodeResponse
// @Failure     400 {object} errorJSON "no name, or ttl_seconds too short"
// @Failure     403 {object} deniedJSON "confirmation_required, a scope the caller does not hold, or not a session"
// @Security    BearerAuth
// @Router      /api/v1/account/cli-codes [post]
func (h *AuthHandler) IssueCLICode(c *gin.Context) {
	caller := restCaller(c)
	var req issueCLICodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.IssueCLICode.Check(c.Request.Context(), caller, nil), "invalid body")
		return
	}
	res, err := h.ops.IssueCLICode.Do(c.Request.Context(), caller, &operations.IssuePATRequest{
		Name: req.Name, Scopes: req.Scopes, TTLSeconds: req.TTLSeconds,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, issueCLICodeResponse{Code: res.Code, ExpiresAt: res.ExpiresAt})
}

// ExchangeCLICode handles POST /api/v1/auth/cli-codes/exchange.
//
// @Summary     Sign a command line in with a code
// @Description Needs no token. The code comes from issue_cli_code and works once. The answer
// @Description has a personal access token, shown only this once.
// @ID          exchange_cli_code
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body exchangeCLICodeRequest true "The code"
// @Success     201 {object} exchangeCLICodeResponse
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     401 {object} errorJSON "the code is wrong, too old or was used, or the user signed out"
// @Failure     403 {object} deniedJSON "the user no longer holds one of the scopes"
// @Failure     429 {object} errorJSON "too many wrong codes; Retry-After says how long to wait"
// @Router      /api/v1/auth/cli-codes/exchange [post]
func (h *AuthHandler) ExchangeCLICode(c *gin.Context) {
	var req exchangeCLICodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.ExchangeCLICode.Do(c.Request.Context(), publicCaller(c), &operations.ExchangeCLICodeRequest{Code: req.Code})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, exchangeCLICodeResponse{issueAccountPATResponse: toIssuedPAT(&res.NewPAT), Username: res.Username})
}
