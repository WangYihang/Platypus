package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
)

// The second factor of the caller (operations.SetSecondFactor and others) and,
// for administrators, of somebody else. See docs/design/second-factor.md.

// RequireSecondFactor has v follow the setting that says who must have a
// second factor. A change applies to signed-in users at once.
func RequireSecondFactor(v *TokenVerifier, reg *settings.Registry) {
	v.RequireSecondFactor(func(ctx context.Context) (string, error) { return reg.RequireSecondFactor(ctx) })
	reg.OnChange(func(key string) { recheckSecondFactor(v, key) })
}

// recheckSecondFactor has every session judged again when key is that setting.
func recheckSecondFactor(v *TokenVerifier, key string) {
	if v != nil && key == settings.KeyAuthRequireSecondFactor {
		v.InvalidateAllLocal()
	}
}

type setSecondFactorRequest struct {
	Secret string `json:"secret" binding:"required" example:"JBSWY3DPEHPK3PXP"`
	// Code is what the new app shows.
	Code string `json:"code" binding:"required" example:"123456"`
	// AccountPassword is that of the caller.
	AccountPassword string `json:"account_password,omitempty" example:"correct-horse-battery-staple"`
	// CurrentCode, of the old app or a recovery code, is needed for another app.
	CurrentCode string `json:"current_code,omitempty"`
	// Passkey is what the browser answered to the options of
	// /account/passkeys/confirm, in place of both.
	Passkey json.RawMessage `json:"passkey,omitempty" swaggertype:"object"`
}

// GetSecondFactor tells whether the caller has a second factor.
//
// @Summary     Get your second factor
// @Description Whether it is on, since when, how many recovery codes are left, and whether
// @Description the server requires it. Needs a browser session, not a token.
// @ID          get_second_factor
// @Tags        account
// @Produce     json
// @Success     200 {object} operations.SecondFactorStatus
// @Failure     403 {object} deniedJSON "called with a token"
// @Security    BearerAuth
// @Router      /api/v1/account/second-factor [get]
func (h *AuthHandler) GetSecondFactor(c *gin.Context) {
	res, err := h.ops.GetSecondFactor.Do(c.Request.Context(), restCaller(c), nil)
	writeSecondFactor(c, res, err)
}

// NewSecondFactor makes a secret for an app.
//
// @Summary     Make a secret for an authenticator app
// @Description Stores nothing: send the secret back with a code of the app to turn the
// @Description second factor on. Needs a browser session, not a token.
// @ID          new_second_factor
// @Tags        account
// @Produce     json
// @Success     200 {object} operations.NewSecondFactor
// @Failure     403 {object} deniedJSON "called with a token"
// @Failure     409 {object} errorJSON "a server of an older version is still running"
// @Failure     503 {object} errorJSON "the server has no key-encryption key"
// @Security    BearerAuth
// @Router      /api/v1/account/second-factor/new [post]
func (h *AuthHandler) NewSecondFactor(c *gin.Context) {
	res, err := h.ops.NewSecondFactor.Do(c.Request.Context(), restCaller(c), &operations.NewSecondFactorRequest{Host: hostName(c.Request)})
	writeSecondFactor(c, res, err)
}

// SetSecondFactor turns the second factor on or changes the app.
//
// @Summary     Turn your second factor on, or change the app
// @Description Signs out all other sessions of the caller; tokens stay. Answers new recovery
// @Description codes, only once. Needs a browser session, not a token.
// @ID          set_second_factor
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body setSecondFactorRequest true "The secret, a code of the new app, the password and, for another app, a current code"
// @Success     200 {object} operations.RecoveryCodes
// @Failure     400 {object} secondFactorJSON "invalid body, or the code of the new app is wrong"
// @Failure     403 {object} secondFactorJSON "confirmation_required, or called with a token"
// @Failure     409 {object} errorJSON "a server of an older version is still running"
// @Failure     429 {object} errorJSON "too many wrong codes or passwords; Retry-After says how long to wait"
// @Failure     503 {object} errorJSON "the server has no key-encryption key"
// @Security    BearerAuth
// @Router      /api/v1/account/second-factor [put]
func (h *AuthHandler) SetSecondFactor(c *gin.Context) {
	var req setSecondFactorRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.SetSecondFactor.Check(c.Request.Context(), restCaller(c), &operations.SetSecondFactorRequest{}), "%s", err)
		return
	}
	res, err := h.ops.SetSecondFactor.Do(c.Request.Context(), restCaller(c), &operations.SetSecondFactorRequest{
		Secret: req.Secret, Code: req.Code, Proof: operations.Proof{AccountPassword: req.AccountPassword, Code: req.CurrentCode, Passkey: req.Passkey},
	})
	writeSecondFactor(c, res, err)
}

// NewRecoveryCodes replaces the recovery codes.
//
// @Summary     Make new recovery codes
// @Description The old ones stop working. Answers the new ones, only once. Needs a browser
// @Description session, not a token.
// @ID          new_recovery_codes
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body proofBody true "The password of the account and a current code"
// @Success     200 {object} operations.RecoveryCodes
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} secondFactorJSON "confirmation_required, or called with a token"
// @Failure     409 {object} errorJSON "there is no second factor"
// @Failure     429 {object} secondFactorJSON "too many wrong codes; Retry-After says how long to wait"
// @Security    BearerAuth
// @x-example   {"account_password": "correct-horse-battery-staple", "code": "123456"}
// @Router      /api/v1/account/second-factor/recovery-codes [post]
func (h *AuthHandler) NewRecoveryCodes(c *gin.Context) {
	req, ok := bindFactorChange(c, h.ops.NewRecoveryCodes)
	if !ok {
		return
	}
	res, err := h.ops.NewRecoveryCodes.Do(c.Request.Context(), restCaller(c), req)
	writeSecondFactor(c, res, err)
}

// TurnOffSecondFactor turns the second factor off.
//
// @Summary     Turn your second factor off
// @Description Refused while the server requires one. Needs a browser session, not a token.
// @ID          turn_off_second_factor
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body proofBody true "The password of the account and a current code"
// @Success     204
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} secondFactorJSON "confirmation_required, or called with a token"
// @Failure     409 {object} errorJSON "there is none, or the server requires it"
// @Failure     429 {object} secondFactorJSON "too many wrong codes; Retry-After says how long to wait"
// @Security    BearerAuth
// @x-example   {"account_password": "correct-horse-battery-staple", "code": "123456"}
// @Router      /api/v1/account/second-factor/remove [post]
func (h *AuthHandler) TurnOffSecondFactor(c *gin.Context) {
	req, ok := bindFactorChange(c, h.ops.TurnOffSecondFactor)
	if !ok {
		return
	}
	_, err := h.ops.TurnOffSecondFactor.Do(c.Request.Context(), restCaller(c), req)
	writeDone(c, err)
}

// RemoveSecondFactor removes the second factor of another user.
//
// @Summary     Remove the second factor of a user
// @Description For somebody who lost the phone. Signs them out everywhere; tokens stay. The
// @Description caller must hold every permission that the user has. Needs admin:users and a
// @Description signed-in session, for an administrator with account_password (and code). For anybody
// @Description else it answers confirmation_required without the header X-Platypus-Confirmation: see
// @Description confirm_identity.
// @ID          remove_second_factor
// @Tags        users
// @Accept      json
// @Produce     json
// @Param       id path string true "User ID"
// @Param       body body proofBody true "Empty but for an administrator"
// @Success     204
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "confirmation_required, missing admin:users or a permission of the user, or not a session"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "the caller's own"
// @Security    BearerAuth
// @x-example   {}
// @Router      /api/v1/users/{id}/second-factor/remove [post]
func (h *UsersHandler) RemoveSecondFactor(c *gin.Context) {
	var body proofBody
	req := &operations.RemoveSecondFactorRequest{UserID: c.Param("id")}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.RemoveSecondFactor.Check(c.Request.Context(), restCaller(c), req), "%s", err)
		return
	}
	req.Proof = body.proof()
	_, err := h.ops.RemoveSecondFactor.Do(c.Request.Context(), restCaller(c), req)
	writeDone(c, err)
}

func bindFactorChange[Res any](c *gin.Context, op *operations.Op[operations.ChangeSecondFactorRequest, Res]) (*operations.ChangeSecondFactorRequest, bool) {
	var body proofBody
	req := &operations.ChangeSecondFactorRequest{}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, op.Check(c.Request.Context(), restCaller(c), req), "%s", err)
		return nil, false
	}
	req.Proof = body.proof()
	return req, true
}

func writeSecondFactor(c *gin.Context, res any, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store") // a secret or recovery codes
	c.JSON(http.StatusOK, res)
}

// hostName is the name the browser used for this server, without the port.
func hostName(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.Host); err == nil {
		return host
	}
	return r.Host
}
