package api

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/user"
)

type createInvitationRequest struct {
	// Recipient says whom it is for. Only the list and the activity log show it.
	Recipient string            `json:"recipient" binding:"required" example:"Alice"`
	Role      string            `json:"role" binding:"required" example:"operator"`
	Projects  []userProjectRole `json:"projects,omitempty"`
}

// newLinkJSON is a link just made.
type newLinkJSON struct {
	ID string `json:"id"`
	// Secret is shown only here. The link is the address of the server with
	// /link# and the secret.
	Secret    string    `json:"secret"`
	ExpiresAt time.Time `json:"expires_at"`
}

// linkPurpose is what a link gives.
type linkPurpose struct {
	Kind string `json:"kind" enums:"invitation,password"`
	// Username is the user who gets a new password.
	Username string `json:"username,omitempty"`
	// MadeBy is empty when that user was deleted.
	MadeBy    string        `json:"made_by"`
	Role      user.Role     `json:"role,omitempty" swaggertype:"string"`
	Projects  []userProject `json:"projects"`
	ExpiresAt time.Time     `json:"expires_at"`
}

// openLinkJSON is a link that was not used yet.
type openLinkJSON struct {
	linkPurpose
	ID            string    `json:"id"`
	Recipient     string    `json:"recipient,omitempty"`
	OtherProjects int       `json:"other_projects"` // that the caller cannot see
	CreatedAt     time.Time `json:"created_at"`
	// Refused says why the link would not work now: maker, who made it may not
	// give this any more; changed, a role, project or user in it is not what it was.
	Refused string `json:"refused,omitempty" enums:"maker,changed"`
	// RemovePasskeys: using the link removes the passkeys of the user.
	RemovePasskeys bool `json:"remove_passkeys,omitempty"`
}

type passwordLinkRequest struct {
	// RemovePasskeys removes all passkeys of the user when the link is used.
	RemovePasskeys bool `json:"remove_passkeys,omitempty"`
	proofBody
}

type linkRequest struct {
	Secret string `json:"secret" binding:"required" example:"the-part-of-the-link-after-the-hash"`
}

type linkAccountRequest struct {
	Secret   string `json:"secret" binding:"required" example:"the-part-of-the-link-after-the-hash"`
	Username string `json:"username" binding:"required" example:"alice"`
	Password string `json:"password" binding:"required" minLength:"8" example:"correct-horse-battery-staple"`
}

type linkPasswordRequest struct {
	Secret   string `json:"secret" binding:"required" example:"the-part-of-the-link-after-the-hash"`
	Password string `json:"password" binding:"required" minLength:"8" example:"correct-horse-battery-staple"`
}

func toLinkPurpose(v *operations.AccountLinkView) linkPurpose {
	out := linkPurpose{
		Kind: "invitation", Username: v.Username, MadeBy: v.MadeBy, Role: user.Role(v.Link.Role),
		Projects: make([]userProject, 0, len(v.Projects)), ExpiresAt: v.Link.ExpiresAt,
	}
	if v.Link.UserID != "" {
		out.Kind = "password"
	}
	for _, p := range v.Projects {
		out.Projects = append(out.Projects, userProject{ID: p.ProjectID, Name: p.Name, Role: user.Role(p.Role), EndsAt: endsAt(p.EndsAt), memberHosts: hostsOfMember(p.Hosts)})
	}
	return out
}

func writeNewLink(c *gin.Context, l *operations.NewAccountLink) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, newLinkJSON{ID: l.Link.ID, Secret: l.Secret, ExpiresAt: l.Link.ExpiresAt})
}

func toProjectRoles(in []userProjectRole) []operations.ProjectRole {
	out := make([]operations.ProjectRole, 0, len(in))
	for _, p := range in {
		out = append(out, operations.ProjectRole{Project: p.ProjectID, Role: p.Role, EndsAt: memberEnd(p.EndsAt), HostTags: p.HostTags})
	}
	return out
}

// ListLinks handles GET /account-links.
//
// @Summary     List the open links for new users and new passwords
// @Description Who used a link, and when, is in the activity log. Needs admin:users.
// @ID          list_account_links
// @Tags        users
// @Produce     json
// @Success     200 {object} object{links=[]openLinkJSON}
// @Failure     403 {object} deniedJSON "missing admin:users"
// @Security    BearerAuth
// @Router      /api/v1/account-links [get]
func (h *UsersHandler) ListLinks(c *gin.Context) {
	res, err := h.ops.ListAccountLinks.Do(c.Request.Context(), restCaller(c), &operations.ListUsersRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]openLinkJSON, 0, len(res.Links))
	for _, v := range res.Links {
		out = append(out, openLinkJSON{
			linkPurpose: toLinkPurpose(v), ID: v.Link.ID, Recipient: v.Link.Recipient,
			OtherProjects: v.OtherProjects, CreatedAt: v.Link.CreatedAt, Refused: v.Broken, RemovePasskeys: v.Link.RemovePasskeys,
		})
	}
	c.JSON(http.StatusOK, gin.H{"links": out})
}

// Invite handles POST /account-links.
//
// @Summary     Invite somebody with a link
// @Description Whoever opens the link chooses a user name and a password. It works once, for
// @Description seven days, and only while the caller may still give what is in it. The rights
// @Description needed are those of create_user. It cannot make an administrator. A signed-in session
// @Description answers confirmation_required without the header X-Platypus-Confirmation: see
// @Description confirm_identity.
// @ID          create_invitation
// @Tags        users
// @Accept      json
// @Produce     json
// @Param       body body createInvitationRequest true "Whom it is for, and what they get"
// @Success     201 {object} newLinkJSON
// @Failure     400 {object} errorJSON "invalid body or role, or the role of an administrator"
// @Failure     403 {object} deniedJSON "confirmation_required, or missing admin:users"
// @Failure     409 {object} errorJSON "too many open links"
// @Security    BearerAuth
// @Router      /api/v1/account-links [post]
func (h *UsersHandler) Invite(c *gin.Context) {
	var req createInvitationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.CreateInvitation.Check(c.Request.Context(), restCaller(c), nil), "%s", err)
		return
	}
	res, err := h.ops.CreateInvitation.Do(c.Request.Context(), restCaller(c), &operations.CreateInvitationRequest{
		Recipient: req.Recipient, Role: req.Role, Projects: toProjectRoles(req.Projects),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeNewLink(c, res)
}

// PasswordLink handles POST /users/{id}/password-link.
//
// @Summary     Let a user set a new password with a link
// @Description It works once, for 24 hours, and replaces an earlier one. Nothing changes until it
// @Description is used; then the user is signed out everywhere and their tokens are revoked. A
// @Description second factor stays. The rights needed are those of a new password by update_user;
// @Description for an administrator it takes a signed-in session, with account_password (and code).
// @Description So does remove_passkeys. For anybody else, a signed-in session answers
// @Description confirmation_required without the header X-Platypus-Confirmation: see confirm_identity.
// @ID          create_password_link
// @Tags        users
// @Accept      json
// @Produce     json
// @Param       id path string true "User ID"
// @Param       body body passwordLinkRequest false "For an administrator, or to remove the passkeys"
// @Success     201 {object} newLinkJSON
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "confirmation_required, session_required, or missing admin:users"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "the caller, or too many open links"
// @Security    BearerAuth
// @Router      /api/v1/users/{id}/password-link [post]
func (h *UsersHandler) PasswordLink(c *gin.Context) {
	var body passwordLinkRequest
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) { // empty for most
		writeUnparsed(c, h.ops.CreatePasswordLink.Check(c.Request.Context(), restCaller(c), &operations.CreatePasswordLinkRequest{UserID: c.Param("id")}), "%s", err)
		return
	}
	res, err := h.ops.CreatePasswordLink.Do(c.Request.Context(), restCaller(c), &operations.CreatePasswordLinkRequest{
		UserID: c.Param("id"), RemovePasskeys: body.RemovePasskeys, Proof: body.proof(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeNewLink(c, res)
}

// DeleteLink handles DELETE /account-links/{id}.
//
// @Summary     Take back a link
// @Description Needs admin:users.
// @ID          delete_account_link
// @Tags        users
// @Param       id path string true "Link ID"
// @Success     204
// @Failure     403 {object} deniedJSON "missing admin:users"
// @Failure     404 {object} errorJSON "no open link has this ID"
// @Security    BearerAuth
// @Router      /api/v1/account-links/{id} [delete]
func (h *UsersHandler) DeleteLink(c *gin.Context) {
	if _, err := h.ops.DeleteAccountLink.Do(c.Request.Context(), restCaller(c), &operations.AccountLinkRequest{ID: c.Param("id")}); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// LookAtLink handles POST /auth/link. It is a POST so that the secret is in no
// address.
//
// @Summary     See what a link is for
// @Description That does not use it up. The secret is the credential.
// @ID          look_at_account_link
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body linkRequest true "The secret of the link"
// @Success     200 {object} linkPurpose
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     404 {object} errorJSON "the link does not work: wrong, used, taken back, too old or refused"
// @Failure     429 {object} errorJSON "too many wrong links; Retry-After says how long to wait"
// @Router      /api/v1/auth/link [post]
func (h *AuthHandler) LookAtLink(c *gin.Context) {
	var req linkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.LookAtLink.Do(c.Request.Context(), publicCaller(c), &operations.LookAtLinkRequest{Secret: req.Secret})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, toLinkPurpose(res))
}

// UseInvitation handles POST /auth/link/account.
//
// @Summary     Create your account with an invitation
// @Description Uses the link up, and gives no session: sign in afterwards.
// @ID          use_invitation
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body linkAccountRequest true "The secret of the link, and the name and password you choose"
// @Success     201 {object} userBody
// @Failure     400 {object} errorJSON "invalid body, name or password; the link still works"
// @Failure     404 {object} errorJSON "the link does not work"
// @Failure     409 {object} errorJSON "the user name is taken; the link still works"
// @Failure     429 {object} errorJSON "too many wrong links or taken names; Retry-After says how long to wait"
// @Router      /api/v1/auth/link/account [post]
func (h *AuthHandler) UseInvitation(c *gin.Context) {
	var req linkAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.UseInvitation.Do(c.Request.Context(), publicCaller(c), &operations.UseInvitationRequest{
		Secret: req.Secret, Username: req.Username, Password: req.Password,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toUserBody(res.User))
}

// UsePasswordLink handles POST /auth/link/password.
//
// @Summary     Set your new password with a link
// @Description Uses the link up, signs you out everywhere and revokes your tokens. It gives no
// @Description session: sign in afterwards, with the code if you have a second factor.
// @ID          use_password_link
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body linkPasswordRequest true "The secret of the link and the new password"
// @Success     200 {object} userBody
// @Failure     400 {object} errorJSON "invalid body or password; the link still works"
// @Failure     404 {object} errorJSON "the link does not work"
// @Failure     429 {object} errorJSON "too many wrong links; Retry-After says how long to wait"
// @Router      /api/v1/auth/link/password [post]
func (h *AuthHandler) UsePasswordLink(c *gin.Context) {
	var req linkPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.UsePasswordLink.Do(c.Request.Context(), publicCaller(c), &operations.UsePasswordLinkRequest{Secret: req.Secret, Password: req.Password})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toUserBody(res.User))
}
