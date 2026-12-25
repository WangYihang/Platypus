package operations

import (
	"context"
	"encoding/json"
	"time"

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
}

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

// tellWorkers says that call c is about to do it, where somebody else has a
// terminal or a desktop open.
func (s *Service) tellWorkers(ctx context.Context, c *Call, action, target string) {
	hosts := c.Hosts
	if c.Host != nil {
		hosts = []*storage.Host{c.Host}
	}
	tellWorkers(ctx, s.db, s.hostActs, HostAct{
		ProjectID: c.Resource.ProjectID, UserID: c.Caller.UserID, Username: c.Caller.Username, Action: action, Target: target,
	}, hosts...)
}

// tellWorkers is that for a task, which its creator does.
func (b *BulkTasks) tellWorkers(ctx context.Context, t *storage.BulkTask, action string, h *storage.Host) {
	tellWorkers(ctx, b.db, b.HostActs, HostAct{ProjectID: t.ProjectID, UserID: t.CreatedBy, Action: action}, h)
}

// tellWorkers never holds up or fails what is about to be done.
func tellWorkers(ctx context.Context, db *storage.DB, tell func(HostAct), act HostAct, hosts ...*storage.Host) {
	if tell == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, workDBTimeout)
	defer cancel()
	others, err := db.HostWork().OthersInTerminals(ctx, act.ProjectID, act.UserID)
	if err == nil && len(others) > 0 && act.Username == "" {
		u, e := db.Users().GetByID(ctx, act.UserID)
		if err = e; e == nil {
			act.Username = u.Username
		}
	}
	if err != nil {
		log.L.WarnContext(ctx, "host_work.not_told", "error", err.Error())
		return
	}
	act.AtMs = time.Now().UnixMilli()
	for _, h := range hosts {
		if h != nil && others[h.ID] {
			act.HostID = h.ID
			tell(act)
		}
	}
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

// serviceAct is what a call of a plugin does to a service, or "".
func serviceAct(req *BulkPluginCallRequest) (action, name string) {
	if req.Method != "unit_action" || systemPluginRules[req.PluginID] == nil {
		return "", ""
	}
	var p struct{ Name, Action string }
	if json.Unmarshal(req.Payload, &p) != nil {
		return "", ""
	}
	switch p.Action {
	case "restart":
		return ActRestartService, p.Name
	case "stop":
		return ActStopService, p.Name
	}
	return "", ""
}
