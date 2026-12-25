package operations

import (
	"cmp"
	"context"
	"io"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The commands of a terminal inside a container (docs/design/container-terminal.md).

// ContainerShellMark begins the line that containerShellScript prints.
const ContainerShellMark = "platypus-shell "

// containerShellScript becomes the first of its arguments that the container
// has, after a line with its process ID and path.
const containerShellScript = `for s in "$@"; do p=$(command -v "$s" 2>/dev/null) && echo "` + ContainerShellMark + `$$ $p" && exec "$s"; done; exit 127`

// containerGuardScript waits for the end of its input and then ends the shell
// $1 and its session, which the runtimes leave running when their client is
// gone. The others go first, so that the shell still reaps them, and twice, as
// one can start another before its turn. As on a host,
// what ignores the hangup (nohup) goes on, and all of it after a normal exit.
const containerGuardScript = `exec 2>/dev/null
read -r _
kill -0 "$1" || exit 0
ignores() {
	while read -r k v; do
		case $k$v in SigIgn:*[13579bdf]) return 0 ;; esac
	done <"/proc/$1/status"
	return 1
}
others() {
	for p in /proc/[0-9]*; do
		p=${p#/proc/}
		[ "$p" != "$1" ] && read -r s <"/proc/$p/stat" || continue
		set -- "$1" "$2" ${s##*) }
		[ "$6" = "$1" ] && ! ignores "$p" && kill "-$2" "$p"
	done
}
others "$1" HUP
sleep 1
kill -HUP "$1" && sleep 1
others "$1" KILL
others "$1" KILL
kill -KILL "$1"`

// Why a container took no terminal. The web UI translates these.
const (
	ContainerHasNoShell   = "the container has no shell"
	ContainerHasNotThat   = "the container does not have this shell"
	ContainerDoesNotRun   = "the container is stopped or paused"
	ContainerIsGone       = "the container is gone"
	ContainerDidNotAnswer = "the container did not answer in time"
)

// OpenContainerShell opens the stream of a shell in the terminal's container.
// Its output begins with the line of ContainerShellMark, or says why there is none.
func (t *Terminal) OpenContainerShell(ctx context.Context, cols, rows uint32) (io.ReadWriteCloser, error) {
	// Docker's own keys would take Ctrl-P, and an empty list means those.
	// Ctrl-\ is the key that is missed the least; pressing it twice sends it.
	keys := `ctrl-\,ctrl-^,ctrl-\`
	if t.Container.Runtime == "podman" {
		keys = "" // none
	}
	return t.openInContainer(ctx, &v2pb.ProcessOpenRequest{Pty: true, Cols: cols, Rows: rows},
		[]string{"--interactive", "--tty", "--env", "TERM=xterm-256color", "--detach-keys=" + keys},
		append([]string{"sh", "-c", containerShellScript, "sh"}, t.Shells...))
}

// OpenContainerGuard opens the stream that ends the shell with this process
// ID when it closes, however it closes.
func (t *Terminal) OpenContainerGuard(ctx context.Context, pid string) (io.ReadWriteCloser, error) {
	return t.openInContainer(ctx, &v2pb.ProcessOpenRequest{}, []string{"--interactive"}, []string{"sh", "-c", containerGuardScript, "sh", pid})
}

func (t *Terminal) openInContainer(ctx context.Context, req *v2pb.ProcessOpenRequest, options, command []string) (io.ReadWriteCloser, error) {
	req.Command = containerProgram
	req.Args = append(containerArgs(t.Container, append([]string{"exec"}, options...)...), command...)
	return t.OpenShell(ctx, req)
}

// ContainerRefusal is why the runtime started no shell, from what it printed.
func (t *Terminal) ContainerRefusal(printed string) string {
	lower := strings.ToLower(printed)
	has := func(texts ...string) bool {
		for _, text := range texts {
			if strings.Contains(lower, text) {
				return true
			}
		}
		return false
	}
	switch {
	case strings.TrimSpace(printed) == "":
		return ContainerHasNotThat
	case has("no such container"):
		return ContainerIsGone
	case has("is not running", "on running containers", "is paused"):
		return ContainerDoesNotRun
	case has(`exec: "sh"`, "`sh`"):
		return ContainerHasNoShell
	}
	return containerError(printed).Error()
}

// containerLabel names the container for people: its name and image.
func containerLabel(c *storage.Container) string {
	label := cmp.Or(c.Name, c.ID[:12])
	if c.Image != "" {
		label += " (" + c.Image + ")"
	}
	return label
}

// RecordingTitle is what the terminal's recording is called: the container.
func (t *Terminal) RecordingTitle() string {
	if t.Container == nil {
		return ""
	}
	return containerLabel(t.Container)
}

// terminalContainer is the container that the caller named by its ID or name.
func (s *Service) terminalContainer(ctx context.Context, c *Call, named string) (*storage.Container, error) {
	id := named
	if !containerID.MatchString(named) {
		c.setMeta("container", named)
		// Who names it did not see the list, and one that was made again has another ID.
		if err := s.collectContainers(ctx, c); err != nil {
			log.L.WarnContext(ctx, "container.collect_failed", "host_id", c.Host.ID, "error", err.Error())
		}
		ids, err := s.db.Containers().IDsByName(ctx, c.Host.ID, named)
		switch {
		case err != nil:
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "load container", Err: err}
		case len(ids) == 0:
			return nil, Errorf(apierror.CodeNotFound, "the host has no container with this name")
		case len(ids) > 1:
			return nil, Errorf(apierror.CodeConflict, "%d containers of the host have this name: use the full ID", len(ids))
		}
		id = ids[0]
	}
	found, err := s.containerOf(ctx, c, id)
	if err != nil {
		return nil, err
	}
	c.setMeta("image", found.Image)
	return found, nil
}
