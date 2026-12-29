package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Signing a command line in for the terminals of its user
// (internal/operations/ops_terminal_sign_in.go).

type issueTerminalCodeRequest struct {
	// Name is that of the command line, for example "platypus-cli on laptop".
	Name string `json:"name"`
}

type terminalSignInResponse struct {
	// Token is for the operations on terminals only, and is shown only here.
	Token    string `json:"token"`
	TokenID  string `json:"token_id"`
	Username string `json:"username"`
	// ExpiresAt is the latest end. It ends sooner when it is not used for a day.
	ExpiresAt time.Time `json:"expires_at"`
}

// IssueTerminalCode handles POST /api/v1/account/terminal-codes.
//
// @Summary     Get a code that signs a command line in for your terminals
// @Description Whoever sends the code to exchange_terminal_code within a minute gets a sign-in that
// @Description opens, lists, attaches and ends the terminals of the caller which go on without a
// @Description browser, and can do nothing else. It takes a signed-in person: an access token gets none.
// @Description Answers confirmation_required without the header X-Platypus-Confirmation: see
// @Description confirm_identity.
// @ID          issue_terminal_code
// @x-web-ui    true
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body issueTerminalCodeRequest true "What the command line is called"
// @Success     201 {object} issueCLICodeResponse
// @Failure     400 {object} errorJSON "no name"
// @Failure     403 {object} deniedJSON "confirmation_required, or not a session"
// @Security    BearerAuth
// @Router      /api/v1/account/terminal-codes [post]
func (h *AuthHandler) IssueTerminalCode(c *gin.Context) {
	caller := restCaller(c)
	var req issueTerminalCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.IssueTerminalCode.Check(c.Request.Context(), caller, nil), "invalid body")
		return
	}
	res, err := h.ops.IssueTerminalCode.Do(c.Request.Context(), caller, &operations.TerminalCodeRequest{Name: req.Name})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, issueCLICodeResponse{Code: res.Code, ExpiresAt: res.ExpiresAt})
}

// ExchangeTerminalCode handles POST /api/v1/auth/terminal-codes/exchange.
//
// @Summary     Sign a command line in for terminals with a code
// @Description Needs no token. The code comes from issue_terminal_code and works once. The token of
// @Description the answer ends as a session does: 24 hours after its last use, 30 days after now, or
// @Description with logout. It is good for list_terminals, attach_terminal, close_terminal, for
// @Description open_terminal with keep=true, and for logout.
// @ID          exchange_terminal_code
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body exchangeCLICodeRequest true "The code"
// @Success     201 {object} terminalSignInResponse
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     401 {object} errorJSON "the code is wrong, too old or was used, or the user signed out"
// @Failure     429 {object} errorJSON "too many wrong codes; Retry-After says how long to wait"
// @Router      /api/v1/auth/terminal-codes/exchange [post]
func (h *AuthHandler) ExchangeTerminalCode(c *gin.Context) {
	var req exchangeCLICodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.ExchangeTerminalCode.Do(c.Request.Context(), publicCaller(c), &operations.ExchangeCLICodeRequest{Code: req.Code})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, terminalSignInResponse{
		Token: res.Token, TokenID: res.Session.TokenID, Username: res.User.Username, ExpiresAt: res.Session.ExpiresAt,
	})
}
