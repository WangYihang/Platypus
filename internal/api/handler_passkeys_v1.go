package api

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Passkeys: signing in with one, those of the caller and, for an administrator,
// of others. See docs/design/passkeys.md.

type passkeyAddressRequest struct {
	// Address is the host in the address bar, with its port.
	Address string `json:"address" binding:"required" example:"platypus.example.com"`
}

type passkeyAnswerRequest struct {
	// Credential is what the browser answered (PublicKeyCredential.toJSON).
	Credential json.RawMessage `json:"credential" binding:"required" swaggertype:"object"`
}

type newPasskeyRequest struct {
	// Address is the host in the address bar, with its port.
	Address string `json:"address" binding:"required" example:"platypus.example.com"`
	proofBody
}

type addPasskeyRequest struct {
	Name string `json:"name" binding:"required" example:"MacBook"`
	// Credential is what the browser answered (PublicKeyCredential.toJSON).
	Credential json.RawMessage `json:"credential" binding:"required" swaggertype:"object"`
}

type renamePasskeyRequest struct {
	Name string `json:"name" binding:"required" example:"MacBook"`
}

func writePasskeyOptions(c *gin.Context, raw json.RawMessage) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, raw)
}

// PasskeySignInOptions makes a challenge for a sign-in.
//
// @Summary     Start signing in with a passkey
// @Description Answers the options for navigator.credentials.get, which work once and for five
// @Description minutes. Send what the browser answers to /auth/passkey.
// @ID          passkey_sign_in_options
// @x-web-ui    true
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body passkeyAddressRequest true "Where the page is"
// @Success     200 {object} object "PublicKeyCredentialRequestOptionsJSON"
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     409 {object} errorJSON "passkeys do not work at this address"
// @Router      /api/v1/auth/passkey/options [post]
func (h *AuthHandler) PasskeySignInOptions(c *gin.Context) {
	var req passkeyAddressRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.SignInOptions.Do(c.Request.Context(), publicCaller(c), &operations.PasskeyAddress{Address: req.Address})
	if err != nil {
		writeError(c, err)
		return
	}
	writePasskeyOptions(c, res.JSON)
}

// SignInWithPasskey signs in with a passkey, without a password or a code.
//
// @Summary     Sign in with a passkey
// @Description Takes the place of the password and the second factor. Only browsers can do
// @Description this; programs use a personal access token.
// @ID          passkey_sign_in
// @x-web-ui    true
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body passkeyAnswerRequest true "The answer of the browser"
// @Success     200 {object} loginResponse
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     401 {object} errorJSON "the passkey does not work here"
// @Failure     429 {object} errorJSON "too many attempts; Retry-After says how long to wait"
// @Router      /api/v1/auth/passkey [post]
func (h *AuthHandler) SignInWithPasskey(c *gin.Context) {
	var req passkeyAnswerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.SignInWithPasskey.Do(c.Request.Context(), publicCaller(c), &operations.PasskeySignInRequest{Answer: req.Credential})
	if err != nil {
		writeError(c, err)
		return
	}
	writeNewSession(c, res)
}

// ListPasskeys lists the caller's.
//
// @Summary     List your passkeys
// @Description Needs a browser session, not a token. unavailable says why none can be added at
// @Description the address.
// @ID          list_passkeys
// @x-web-ui    true
// @Tags        account
// @Produce     json
// @Param       address query string false "The host in the address bar, with its port" example(platypus.example.com)
// @Success     200 {object} operations.OwnPasskeys
// @Failure     403 {object} deniedJSON "called with a token"
// @Security    BearerAuth
// @Router      /api/v1/account/passkeys [get]
func (h *AuthHandler) ListPasskeys(c *gin.Context) {
	// Only a hint for the page: with a proxy, the browser sees its certificate.
	head := c.Request.Header
	direct := head.Get("X-Forwarded-For")+head.Get("X-Forwarded-Proto")+head.Get("Forwarded")+head.Get("Via") == ""
	res, err := h.ops.ListPasskeys.Do(c.Request.Context(), restCaller(c), &operations.ListPasskeysRequest{Address: c.Query("address"), Direct: direct})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// NewPasskey makes a challenge for a new passkey.
//
// @Summary     Start adding a passkey
// @Description Answers the options for navigator.credentials.create, which work once, for five
// @Description minutes and in this session. Send what the browser answers to
// @Description /account/passkeys. Needs a browser session, not a token.
// @ID          new_passkey
// @x-web-ui    true
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body newPasskeyRequest true "Where the page is, and the password of the account and a current code"
// @Success     200 {object} object "PublicKeyCredentialCreationOptionsJSON"
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} secondFactorJSON "confirmation_required, or called with a token"
// @Failure     409 {object} errorJSON "passkeys do not work at this address, or there are too many"
// @Failure     429 {object} secondFactorJSON "too many wrong codes; Retry-After says how long to wait"
// @Security    BearerAuth
// @Router      /api/v1/account/passkeys/new [post]
func (h *AuthHandler) NewPasskey(c *gin.Context) {
	var req newPasskeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.NewPasskey.Check(c.Request.Context(), restCaller(c), &operations.NewPasskeyRequest{}), "%s", err)
		return
	}
	res, err := h.ops.NewPasskey.Do(c.Request.Context(), restCaller(c), &operations.NewPasskeyRequest{Address: req.Address, Proof: req.proof()})
	if err != nil {
		writeError(c, err)
		return
	}
	writePasskeyOptions(c, res.JSON)
}

// AddPasskey stores a new passkey.
//
// @Summary     Add a passkey
// @Description Needs the browser session that asked for the options.
// @ID          add_passkey
// @x-web-ui    true
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body addPasskeyRequest true "Its name and the answer of the browser"
// @Success     201 {object} operations.PasskeyView
// @Failure     400 {object} errorJSON "invalid body, or the answer does not count"
// @Failure     403 {object} deniedJSON "called with a token"
// @Failure     409 {object} errorJSON "it was added already, or there are too many"
// @Security    BearerAuth
// @Router      /api/v1/account/passkeys [post]
func (h *AuthHandler) AddPasskey(c *gin.Context) {
	var req addPasskeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.AddPasskey.Check(c.Request.Context(), restCaller(c), &operations.AddPasskeyRequest{}), "%s", err)
		return
	}
	res, err := h.ops.AddPasskey.Do(c.Request.Context(), restCaller(c), &operations.AddPasskeyRequest{Name: req.Name, Answer: req.Credential})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

// PasskeyConfirmOptions makes a challenge that stands in for the password.
//
// @Summary     Use a passkey in place of the password
// @Description Answers the options for navigator.credentials.get. What the browser answers goes
// @Description as passkey into a request that asks for the password again
// @Description (confirmation_required), once, within five minutes and in this session.
// @ID          passkey_confirm_options
// @x-web-ui    true
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       body body passkeyAddressRequest true "Where the page is"
// @Success     200 {object} object "PublicKeyCredentialRequestOptionsJSON"
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "called with a token"
// @Failure     409 {object} errorJSON "there is no passkey for this address"
// @Security    BearerAuth
// @Router      /api/v1/account/passkeys/confirm [post]
func (h *AuthHandler) PasskeyConfirmOptions(c *gin.Context) {
	var req passkeyAddressRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.ConfirmOptions.Check(c.Request.Context(), restCaller(c), &operations.PasskeyAddress{}), "%s", err)
		return
	}
	res, err := h.ops.ConfirmOptions.Do(c.Request.Context(), restCaller(c), &operations.PasskeyAddress{Address: req.Address})
	if err != nil {
		writeError(c, err)
		return
	}
	writePasskeyOptions(c, res.JSON)
}

// RenamePasskey renames one of the caller.
//
// @Summary     Rename a passkey
// @ID          rename_passkey
// @x-web-ui    true
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       id path string true "Passkey ID"
// @Param       body body renamePasskeyRequest true "The new name"
// @Success     204
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "called with a token"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/account/passkeys/{id} [patch]
func (h *AuthHandler) RenamePasskey(c *gin.Context) {
	req := &operations.RenamePasskeyRequest{ID: c.Param("id")}
	var body renamePasskeyRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.RenamePasskey.Check(c.Request.Context(), restCaller(c), req), "%s", err)
		return
	}
	req.Name = body.Name
	_, err := h.ops.RenamePasskey.Do(c.Request.Context(), restCaller(c), req)
	writeDone(c, err)
}

// RemovePasskey removes one of the caller.
//
// @Summary     Remove a passkey
// @Description Ends the sessions that were signed in with it, but for the one that asks. Needs
// @Description a browser session, not a token.
// @ID          remove_passkey
// @x-web-ui    true
// @Tags        account
// @Accept      json
// @Produce     json
// @Param       id path string true "Passkey ID"
// @Param       body body proofBody true "The password of the account and a current code"
// @Success     204
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} secondFactorJSON "confirmation_required, or called with a token"
// @Failure     404 {object} errorJSON
// @Failure     429 {object} secondFactorJSON "too many wrong codes; Retry-After says how long to wait"
// @Security    BearerAuth
// @Router      /api/v1/account/passkeys/{id}/remove [post]
func (h *AuthHandler) RemovePasskey(c *gin.Context) {
	req := &operations.RemovePasskeyRequest{ID: c.Param("id")}
	var body proofBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.RemovePasskey.Check(c.Request.Context(), restCaller(c), req), "%s", err)
		return
	}
	req.Proof = body.proof()
	_, err := h.ops.RemovePasskey.Do(c.Request.Context(), restCaller(c), req)
	writeDone(c, err)
}

// RemovePasskeys removes all passkeys of another user.
//
// @Summary     Remove the passkeys of a user
// @Description For somebody who lost a device. Signs them out everywhere; tokens stay. The
// @Description caller must hold every permission that the user has. Needs admin:users and a
// @Description signed-in session, for an administrator with account_password (and code). For anybody
// @Description else it answers confirmation_required without the header X-Platypus-Confirmation: see
// @Description confirm_identity.
// @ID          remove_passkeys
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
// @Router      /api/v1/users/{id}/passkeys/remove [post]
func (h *UsersHandler) RemovePasskeys(c *gin.Context) {
	var body proofBody
	req := &operations.RemovePasskeysRequest{UserID: c.Param("id")}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.RemovePasskeys.Check(c.Request.Context(), restCaller(c), req), "%s", err)
		return
	}
	req.Proof = body.proof()
	_, err := h.ops.RemovePasskeys.Do(c.Request.Context(), restCaller(c), req)
	writeDone(c, err)
}
