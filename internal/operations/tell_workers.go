package operations

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Who has a terminal open is told what somebody else does to its host
// (docs/design/share-terminal.md).

// HostAct is something that a terminal on the host may notice.
type HostAct struct {
	ProjectID string `json:"project_id"`
	HostID    string `json:"host_id"`
	UserID    string `json:"user_id"`
	Username  string `json:"username"`
	Action    string `json:"action"`
	Target    string `json:"target,omitempty"` // a service or container
	AtMs      int64  `json:"at"`
	// End is how it ended, in a second message with the same time, or "".
	End string `json:"end,omitempty"`
}

// How a HostAct can end.
const (
	ActDone    = "done"
	ActFailed  = "failed"
	ActUnknown = "unknown" // the host did not say
)

// What a HostAct can be.
const (
	ActRestartService   = "restart_service"
	ActStopService      = "stop_service"
	ActRestartContainer = "restart_container"
	ActStopContainer    = "stop_container"
	ActDeleteContainer  = "delete_container"
	ActInstallUpdates   = "install_updates"
	ActRestartHost      = "restart_host"
	ActUpgradeAgent     = "upgrade_agent"
	ActStopAgent        = "stop_agent"
	ActRemoveHost       = "remove_host"
	ActArchiveHost      = "archive_host"
)

// toldWorkers is who was told of a HostAct, by host.
type toldWorkers struct {
	tell func(HostAct)
	acts map[string]HostAct
}

// ended tells those on the host how it ended.
func (t toldWorkers) ended(hostID, end string) {
	if act, ok := t.acts[hostID]; ok {
		act.End = end
		t.tell(act)
	}
}

// endOf is how it ended by the error of it.
func endOf(err error) string {
	var e *Error
	switch {
	case err == nil:
		return ActDone
	case !errors.As(err, &e), e.Kind == apierror.CodeTimeout:
		return ActUnknown
	case e.Kind == apierror.CodeUpstream && e.Err != nil: // the connection, not what the host said
		return ActUnknown
	}
	return ActFailed
}

// endOfTask is how it ended for a host of a task.
func endOfTask(state string) string {
	switch state {
	case storage.BulkSucceeded:
		return ActDone
	case storage.BulkUnknown:
		return ActUnknown
	}
	return ActFailed
}

// endOfService is how a unit_action of a plugin ended.
func endOfService(r *BulkReply) string {
	var said struct {
		OK           bool
		StillWorking bool `json:"still_working"`
	}
	answer := r.Resp.GetPluginCall()
	switch {
	case r.Resp == nil && strings.HasPrefix(r.Err, offlineReplyPrefix):
		return ActFailed
	case r.Resp == nil:
		return ActUnknown
	case r.Err == "" && json.Unmarshal(answer.GetPayload(), &said) == nil && said.OK:
		return ActDone
	case ranOutOfTime(r), said.StillWorking:
		return ActUnknown // the service may still do it
	}
	return ActFailed
}

// whyServiceFailed is why an action on a service did not end well, or nil.
func whyServiceFailed(r *BulkReply) error {
	var said struct{ Error, Output string }
	answer := r.Resp.GetPluginCall()
	_ = json.Unmarshal(answer.GetPayload(), &said)
	why := cmp.Or(r.Err, answer.GetError(), said.Error, strings.TrimSpace(said.Output), "the service manager refused it")
	switch endOfService(r) {
	case ActDone:
		return nil
	case ActUnknown:
		if why == errStillWorking.Error() {
			return &Error{Kind: apierror.CodeTimeout, Msg: why, Err: errStillWorking}
		}
		return Errorf(apierror.CodeTimeout, "%s", why)
	}
	return errors.New(why)
}

// tellWorkers says that call c is about to do it, where somebody else has a
// terminal or a desktop open.
func (s *Service) tellWorkers(ctx context.Context, c *Call, action, target string) toldWorkers {
	hosts := c.Hosts
	if c.Host != nil {
		hosts = []*storage.Host{c.Host}
	}
	return tellWorkers(ctx, s.db, s.hostActs, HostAct{
		ProjectID: c.Resource.ProjectID, UserID: c.Caller.UserID, Username: c.Caller.Username, Action: action, Target: target,
	}, hosts...)
}

// tellWorkers is that for a task, which its creator does.
func (b *BulkTasks) tellWorkers(ctx context.Context, t *storage.BulkTask, action string, h *storage.Host) toldWorkers {
	return tellWorkers(ctx, b.db, b.HostActs, HostAct{ProjectID: t.ProjectID, UserID: t.CreatedBy, Action: action}, h)
}

// tellWorkers never holds up or fails what is about to be done.
func tellWorkers(ctx context.Context, db *storage.DB, tell func(HostAct), act HostAct, hosts ...*storage.Host) toldWorkers {
	told := toldWorkers{tell: tell, acts: map[string]HostAct{}}
	if tell == nil {
		return told
	}
	ctx, cancel := context.WithTimeout(ctx, workDBTimeout)
	defer cancel()
	others, err := db.HostWork().OthersInSessions(ctx, act.ProjectID, act.UserID)
	if err == nil && len(others) > 0 && act.Username == "" {
		var names map[string]string
		names, err = db.Users().Names(ctx, []string{act.UserID})
		act.Username = names[act.UserID]
	}
	if err != nil {
		log.L.WarnContext(ctx, "host_work.not_told", "error", err.Error())
		return told
	}
	act.AtMs = time.Now().UnixMilli()
	for _, h := range hosts {
		if h != nil && others[h.ID] {
			act.HostID = h.ID
			told.acts[h.ID] = act
			tell(act)
		}
	}
	return told
}

// containerAct is what an action does to a container, or "".
func containerAct(verb string, deletes bool) string {
	switch {
	case verb == "restart":
		return ActRestartContainer
	case verb == "stop" && deletes:
		return ActDeleteContainer
	case verb == "stop":
		return ActStopContainer
	}
	return ""
}

// serviceAction is what a call of a plugin does to a service.
type serviceAction struct{ Name, Action string }

// serviceActionOf is empty for any other call.
func serviceActionOf(req *BulkPluginCallRequest) (a serviceAction) {
	if req.Method != "unit_action" || systemPluginRules[req.PluginID] == nil || json.Unmarshal(req.Payload, &a) != nil {
		return serviceAction{}
	}
	return a
}

// act is what to tell others of it, or "".
func (a serviceAction) act() string {
	switch a.Action {
	case "restart":
		return ActRestartService
	case "stop":
		return ActStopService
	}
	return ""
}
