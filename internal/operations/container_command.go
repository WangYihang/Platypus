package operations

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The commands for one container. Their arguments are fixed here, but for the
// ID, which must be one of the host's inventory; no shell reads them.

// containerEnv is the whole environment of a command, as the collector's
// (sys-containers-linux, runtime.rs): so it reaches the runtime of the list,
// whatever DOCKER_HOST or CONTAINER_HOST the agent has.
var containerEnv = []string{
	"-i", "LC_ALL=C", "TZ=UTC",
	"PATH=/usr/bin:/usr/local/bin:/snap/bin:/usr/sbin:/usr/local/sbin:/sbin:/bin",
	"DOCKER_HOST=unix:///var/run/docker.sock",
}

const containerProgram = "/usr/bin/env"

var containerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// containerArgs are the arguments of containerProgram for what to do with c.
func containerArgs(c *storage.Container, what ...string) []string {
	args := append(append([]string{}, containerEnv...), c.Runtime)
	return append(append(args, what...), c.ID)
}

// containerOf is the container of the call's host with this ID, as last
// collected, if a command can be run for it.
func (s *Service) containerOf(ctx context.Context, c *Call, id string) (*storage.Container, error) {
	if !containerID.MatchString(id) {
		return nil, Errorf(apierror.CodeInvalidArgument, "the ID of a container is 64 hexadecimal digits")
	}
	c.setMeta("container_id", id)
	found, err := s.db.Containers().Find(ctx, c.Host.ID, id)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errContainerGone
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load container", Err: err}
	}
	c.setMeta("container", found.Name)
	c.setMeta("runtime", found.Runtime)
	if found.Runtime != "docker" && found.Runtime != "podman" {
		return nil, Errorf(apierror.CodeConflict, "Kubernetes runs this container: use kubectl")
	}
	return found, nil
}

var errContainerGone = Errorf(apierror.CodeNotFound, "the host has no such container any more: collect the containers again")

// containerError is the error for what a runtime printed when it failed. The
// text can quote the container's command, so secrets are masked for everyone.
func containerError(stderr string) error {
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "no such container") {
		return errContainerGone
	}
	// Docker says why first and ends with "failed to start containers: …",
	// Podman warns first.
	why := ""
	for line := range strings.Lines(stderr) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if why = line; strings.HasPrefix(line, "Error") {
			break
		}
	}
	if why == "" {
		why = "the command failed without a message"
	}
	why = inventory.NewRedactor(inventory.StrictPolicy(nil), true).Command(hostaudit.OneLine(cleanLogText(why)))
	return Errorf(apierror.CodeUpstream, "%s", why)
}
