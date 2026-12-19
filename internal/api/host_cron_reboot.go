package api

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	SysCronRebootPluginID = "com.platypus.sys-cron-reboot-linux"
	sysCronRebootMethod   = "install_reboot"

	cronRebootTimeout = 15 * time.Second
)

type pluginCronRebootResponse struct {
	Status     string `json:"status"`
	Path       string `json:"path"`
	CommandLen int    `json:"command_len"`
	Error      string `json:"error"`
}

// installCronRebootForAgent is the post-connect best-effort hook that
// asks the Linux cron-reboot plugin to refresh /etc/cron.d/platypus-agent
// from the bootstrap command persisted by the agent. Hosts without a
// reboot-command file (non-bootstrap installs) are skipped by the plugin.
func (h *AgentLinkHandler) installCronRebootForAgent(agentID, projectID string) {
	lookupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	host, err := h.db.Hosts().GetByAgentID(lookupCtx, agentID)
	cancel()
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.L.Debug("cron reboot: host lookup failed",
				"agent_id", agentID, "error", err.Error())
		}
		return
	}
	if host.ProjectID != projectID || host.OS != "linux" {
		return
	}
	ctx, stop := context.WithTimeout(context.Background(), cronRebootTimeout)
	defer stop()
	var out pluginCronRebootResponse
	if err := callPluginJSON(ctx, h.svc, agentID, SysCronRebootPluginID, sysCronRebootMethod, struct{}{}, &out); err != nil {
		if !pluginUnavailable(err) {
			log.L.Warn("cron reboot: plugin call failed",
				"host_id", host.ID, "agent_id", agentID, "error", err.Error())
		}
		return
	}
	if out.Error != "" {
		log.L.Warn("cron reboot: plugin reported error",
			"host_id", host.ID, "agent_id", agentID, "error", out.Error)
		return
	}
	if out.Status == "written" {
		log.L.Info("cron reboot: @reboot job written",
			"host_id", host.ID, "agent_id", agentID, "path", out.Path)
	}
}
