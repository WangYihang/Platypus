package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
)

// dropPlaceJSON is a folder on the host, and whose the files in it will be.
type dropPlaceJSON struct {
	// Empty if it is not known: ask for it.
	Folder string `json:"folder" example:"/srv/app"`
	// Empty if the files will be of the user of the agent, or of whom the role names.
	User string `json:"user" example:"deploy"`
	// For fs_upload_start: it writes as this user.
	Ticket string `json:"drop_ticket"`
}

// dropPlacesJSON is the answer of find_drop_place.
type dropPlacesJSON struct {
	dropPlaceJSON
	AgentID string `json:"agent_id"`
	OS      string `json:"os" example:"linux"`
	// False: ask the person for the folder.
	Sure bool `json:"sure"`
	// Why it is not sure: program, container, folder, folder_gone, windows,
	// system, server_of_system, signed_out, old_agent, other_user.
	Why string `json:"why,omitempty"`
	// What runs in the terminal instead of a shell.
	Program string `json:"program,omitempty"`
	// Who is signed in at a desktop, to choose from.
	People []dropPlaceJSON `json:"people,omitempty"`
}

// dropPlace tells where dropped files belong.
//
// @Summary     Find where files belong that you drop on your terminal or desktop
// @Description The folder of the shell in front of the terminal, or the download folder of who is
// @Description signed in at the desktop. Only for the sign-in that opened it: guests cannot. Upload with fs_upload_start, with
// @Description folder, name and drop_ticket. Needs files:write.
// @ID          drop_place
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "ID of the terminal or desktop"
// @Success     200 {object} dropPlacesJSON
// @Failure     403 {object} deniedJSON "missing files:write"
// @Failure     404 {object} errorJSON "you have not opened it, or the host is offline"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/shared/{id}/drop [post]
func (h *shareHandler) dropPlace(c *gin.Context) {
	caller := restCaller(c)
	sh := h.owned(c, caller)
	if sh == nil {
		return
	}
	pid := c.Param("pid")
	places, err := h.ops.DropPlace.Do(c.Request.Context(), caller, &operations.DropRequest{
		HostTarget: operations.HostTarget{Project: pid, AgentID: sh.AgentID}, On: sh.Drop,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	ticket := dropTicket{Project: pid, Agent: sh.AgentID, User: caller.UserID, Origin: storage.OriginTerminal}
	if sh.InPictures {
		ticket.Origin = storage.OriginDesktop
	}
	sign := func(p operations.DropPlace) dropPlaceJSON {
		t := ticket
		t.HostUser, t.Kind = p.User, p.Kind
		if !sh.InPictures && places.Host.OS == "linux" {
			t.Exact = p.Folder
		}
		var text string
		if text, err = h.signer.signDrop(t); err != nil {
			return dropPlaceJSON{}
		}
		return dropPlaceJSON{Folder: p.Folder, User: p.User, Ticket: text}
	}
	out := dropPlacesJSON{
		dropPlaceJSON: sign(places.DropPlace), AgentID: sh.AgentID, OS: places.Host.OS,
		Sure: places.Sure, Why: places.Why, Program: places.Program,
	}
	for _, p := range places.People {
		out.People = append(out.People, sign(p))
	}
	if err != nil {
		writeCode(c, apierror.CodeInternal, "drop ticket: %s", err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// owned is the terminal or desktop of the URL if this sign-in opened it; else
// it answers the request. Another sign-in or a token of the same user may do
// less than this one.
func (h *shareHandler) owned(c *gin.Context, caller *operations.Caller) *share.Share {
	if _, err := h.ops.ShareTerminal.Do(c.Request.Context(), caller, &operations.SharedOwnerRequest{ID: c.Param("id")}); err != nil {
		writeError(c, err)
		return nil
	}
	sh := h.hub.Get(c.Param("id"))
	if sh == nil || !sh.OwnedWith(caller.TokenID) {
		writeCode(c, apierror.CodeNotFound, "it is not open with this sign-in")
		return nil
	}
	return sh
}
