package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

type confirmResponse struct {
	// Confirmation goes into the header X-Platypus-Confirmation.
	Confirmation string    `json:"confirmation"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// Confirm handles POST /api/v1/account/confirm.
//
// @Summary     Confirm who you are
// @Description Making an access token, giving one a new secret or more rights, and signing a command
// @Description line in answer 403 confirmation_required without a confirmation. Send the password of
// @Description your account here, with a code if you have a second factor, or a passkey. The answer goes
// @Description into the header X-Platypus-Confirmation of those requests; it counts for five
// @Description minutes, in this session only. Signing in with a password or a passkey gives one too.
// @ID          confirm_identity
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body proofBody true "The password of the account and a current code, or a passkey"
// @Success     200 {object} confirmResponse
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} secondFactorJSON "confirmation_required, or called with a token"
// @Failure     429 {object} secondFactorJSON "too many wrong passwords or codes; Retry-After says how long to wait"
// @Security    BearerAuth
// @x-example   {"account_password": "correct-horse-battery-staple", "code": "123456"}
// @Router      /api/v1/account/confirm [post]
func (h *AuthHandler) Confirm(c *gin.Context) {
	var body proofBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.Confirm.Check(c.Request.Context(), restCaller(c), nil), "%s", err)
		return
	}
	res, err := h.ops.Confirm.Do(c.Request.Context(), restCaller(c), &operations.ConfirmRequest{Proof: body.proof()})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, confirmResponse{Confirmation: res.Receipt, ExpiresAt: res.Ends})
}
