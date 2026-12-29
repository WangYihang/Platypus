package api

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// oldSecretJSON is the secret that a token had before.
type oldSecretJSON struct {
	Until time.Time `json:"until"` // it works until then
	// LastUsedAt is when it was last used since there is a new one.
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

func toOldSecretJSON(p *storage.PAT) *oldSecretJSON {
	now := time.Now()
	if p.Revoked || !p.ExpiresAt.After(now) || !p.Old.Until.After(now) {
		return nil
	}
	return &oldSecretJSON{Until: p.Old.Until, LastUsedAt: timeOrNil(p.OldUsedAt)}
}

type newSecretRequest struct {
	// OldSecretSeconds is how long the secret of now works on: 86400 without
	// it, 604800 at most, 0 to end it at once.
	OldSecretSeconds *int64 `json:"old_secret_seconds,omitempty"`
	// ExpiresInDays gives the token a new end, 1 to 365 days from now. Without
	// it the end stays.
	ExpiresInDays *int `json:"expires_in_days,omitempty"`
}

// NewSecret handles POST /api/v1/account/pat/:tid/secret.
//
// @Summary     Give a personal access token a new secret
// @Description The answer has the token with its new secret, only this once. Its ID
// @Description and permissions stay, and its end without expires_in_days. The old secret works
// @Description for another day, or as long as old_secret_seconds says, but not longer than it
// @Description would have without this; one from before that ends now. Needs a signed-in session.
// @Description Answers confirmation_required without the header X-Platypus-Confirmation: see
// @Description confirm_identity.
// @ID          new_pat_secret
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       tid path string true "Token ID"
// @Param       body body newSecretRequest false "How long the old secret and the token work"
// @Success     200 {object} issueAccountPATResponse
// @Failure     400 {object} errorJSON "old_secret_seconds is not 0 to 604800, or expires_in_days not 1 to 365"
// @Failure     403 {object} deniedJSON "confirmation_required, or not a session"
// @Failure     404 {object} errorJSON "no such token of the caller"
// @Failure     409 {object} errorJSON "the token is revoked or expired"
// @Security    BearerAuth
// @Router      /api/v1/account/pat/{tid}/secret [post]
func (h *AccountPATHandler) NewSecret(c *gin.Context) {
	req := &operations.NewPATSecretRequest{TokenID: c.Param("tid")}
	var body newSecretRequest
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		writeUnparsed(c, h.ops.NewPATSecret.Check(c.Request.Context(), restCaller(c), req), "invalid body")
		return
	}
	req.OldSeconds, req.Days = body.OldSecretSeconds, body.ExpiresInDays
	res, err := h.ops.NewPATSecret.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toIssuedPAT(res))
}

// EndOldSecret handles DELETE /api/v1/account/pat/:tid/old_secret.
//
// @Summary     End the old secret of a personal access token now
// @Description What was opened with it ends too. Also answers 204 when no old secret works.
// @Description Needs a signed-in session.
// @ID          end_old_pat_secret
// @Tags        account
// @Produce     json
// @Param       tid path string true "Token ID"
// @Success     204
// @Failure     403 {object} deniedJSON "not a session"
// @Failure     404 {object} errorJSON "no such token of the caller"
// @Security    BearerAuth
// @Router      /api/v1/account/pat/{tid}/old_secret [delete]
func (h *AccountPATHandler) EndOldSecret(c *gin.Context) {
	if _, err := h.ops.EndOldPATSecret.Do(c.Request.Context(), restCaller(c), &operations.PATRequest{TokenID: c.Param("tid")}); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
