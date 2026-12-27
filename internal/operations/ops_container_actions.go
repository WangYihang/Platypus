package operations

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Starting, stopping and restarting a container of the inventory
// (docs/design/container-actions.md).

// containerActionTimeout is long enough for a container that takes its time
// to stop; most are killed after 10 seconds.
const containerActionTimeout = 2 * time.Minute

// ContainerActionRequest names a container of a host.
type ContainerActionRequest struct {
	HostTarget
	Container string `json:"container" jsonschema:"The full ID, from list_host_containers."`
	// Delete allows a stop that deletes the container.
	Delete bool `json:"delete,omitempty"`
}

func (r *ContainerActionRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ContainerActionResult is what became of the container.
type ContainerActionResult struct {
	// State is the container's, collected after the action. Empty when it is
	// gone, or could not be collected.
	State string `json:"state"`
}

func (s *Service) registerContainerActions() {
	s.StartContainer = s.containerAction("start")
	s.StopContainer = s.containerAction("stop")
	s.RestartContainer = s.containerAction("restart")
	s.ContainerLogs = define(s, Spec{
		Name:        "container_logs",
		Action:      authz.FilesRead,
		Reach:       ReachHost,
		HostUser:    HostUserRuns,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryFile, Action: "container.logs", Target: TargetHost},
	}, s.containerLogs)
}

func (s *Service) containerAction(verb string) *Op[ContainerActionRequest, ContainerActionResult] {
	return define(s, Spec{
		Name:        verb + "_container",
		Action:      authz.HostsExec,
		Reach:       ReachHost,
		HostUser:    HostUserRuns,
		SideEffect:  Destructive,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryCommand, Action: "container." + verb, Target: TargetHost},
	}, func(ctx context.Context, c *Call, req *ContainerActionRequest) (*ContainerActionResult, error) {
		ct, err := s.containerOf(ctx, c, req.Container)
		if err != nil {
			return nil, err
		}
		if verb == "stop" && !req.Delete {
			if err := s.keptWhenStopped(ctx, c, ct); err != nil {
				return nil, err
			}
		}
		res := &ContainerActionResult{}
		err = s.act(ctx, c, []*storage.Host{c.Host}, acted{actOnContainer, ct.ID, ct.Name, verb, containerActionTimeout + execReplyGrace + inventory.Timeout}, func(ctx context.Context) (map[string]error, error) {
			var told toldWorkers
			if act := containerAct(verb, req.Delete); act != "" {
				told = s.tellWorkers(ctx, c, act, ct.Name)
			}
			_, err := s.runContainer(ctx, c, ct, verb)
			told.ended(c.Host.ID, endOf(err))
			// Collected also after a failure, which may have changed the state.
			res.State = s.collectContainerState(ctx, c, ct.ID)
			return nil, err
		})
		if err != nil {
			return nil, err
		}
		return res, nil
	})
}

// keptWhenStopped asks the runtime, as the inventory does not say it.
func (s *Service) keptWhenStopped(ctx context.Context, c *Call, ct *storage.Container) error {
	out, err := s.runContainer(ctx, c, ct, "inspect", "--type", "container", "--format", "{{.HostConfig.AutoRemove}}")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "true" {
		return Errorf(apierror.CodeWouldDelete, "the container was made with --rm: stopping it deletes it")
	}
	return nil
}

// runContainer runs a command for ct on the host and returns its output.
func (s *Service) runContainer(ctx context.Context, c *Call, ct *storage.Container, what ...string) (string, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, containerActionTimeout+execReplyGrace)
	defer cancel()
	resp, err := s.callAgent(ctx, c, agentID, &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{
		Command: containerProgram, Args: containerArgs(ct, what...), TimeoutMs: uint32(containerActionTimeout.Milliseconds()),
	}}}, true)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errContainerSlow
		}
		return "", err
	}
	e, err := execAnswerOf(resp)
	if err != nil {
		return "", err
	}
	if what[0] != "inspect" { // The row is about the action.
		c.setMeta("exit_code", e.GetExitCode())
	}
	switch {
	case e.GetExitCode() == 0:
		return string(e.GetStdout()), nil
	case strings.Contains(string(e.GetStderr()), "timed out after"):
		return "", errContainerSlow
	}
	return "", containerError(string(e.GetStderr()))
}

var errContainerSlow = Errorf(apierror.CodeTimeout, "the container is still not done after 2 minutes")

// collectContainerState collects the host's containers, so that the list is
// true after an action, and returns the state of the one with this ID.
func (s *Service) collectContainerState(ctx context.Context, c *Call, id string) string {
	if err := s.collectContainers(ctx, c); err != nil {
		log.L.WarnContext(ctx, "container.collect_failed", "host_id", c.Host.ID, "error", err.Error())
		return ""
	}
	ct, err := s.db.Containers().Find(ctx, c.Host.ID, id)
	if err != nil {
		return ""
	}
	return ct.State
}

// collectContainers stores what containers the call's host has now.
func (s *Service) collectContainers(ctx context.Context, c *Call) error {
	if err := s.collectTarget(ctx, c); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, inventory.Timeout)
	defer cancel()
	_, _, err := inventory.RefreshContainers(ctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
	return err
}
