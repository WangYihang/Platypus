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
}

// NewSecret handles POST /api/v1/account/pat/:tid/secret.
//
// @Summary     Give a personal access token a new secret
// @Description The answer has the token with its new secret, only this once. Its ID,
// @Description permissions and end stay. The old secret works for another day, or as long as
// @Description old_secret_seconds says; one from before that ends now. Needs a signed-in
// @Description session.
// @ID          new_pat_secret
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       tid path string true "Token ID"
// @Param       body body newSecretRequest false "How long the old secret works"
// @Success     200 {object} issueAccountPATResponse
// @Failure     400 {object} errorJSON "old_secret_seconds is below 0 or above 604800"
// @Failure     403 {object} deniedJSON "not a session"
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
	req.OldSeconds = body.OldSecretSeconds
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
