package ending

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Kinds of supervisor; the first four are also in agent_end.proto.
const (
	kindContainer   = "container"
	kindSystemd     = "systemd"
	kindSystemdUser = "systemd_user"
	kindLaunchd     = "launchd"
	kindService     = "windows_service"
)

// supervisor is what starts the agent again after it ended; the zero value is
// nobody, as after --detach or in a terminal.
type supervisor struct {
	kind, name string
	// ours: the agent may tell it not to.
	ours bool
}

func (s supervisor) proto() *v2pb.AgentSupervisor {
	if s.kind == "" {
		return nil
	}
	return &v2pb.AgentSupervisor{Kind: s.kind, Name: s.name}
}

func findSupervisor(detached bool) supervisor {
	switch {
	case inService():
		return supervisor{kind: kindService, ours: true}
	case runtime.GOOS == "darwin" && !detached && os.Getppid() == 1:
		return supervisor{kind: kindLaunchd, name: os.Getenv("XPC_SERVICE_NAME")}
	case runtime.GOOS != "linux":
		return supervisor{}
	}
	cgroup, _ := os.ReadFile("/proc/self/cgroup")
	if unit, ofUser := unitOf(string(cgroup)); unit != "" && startedBy(unit, ofUser, detached) {
		if ofUser {
			return supervisor{kind: kindSystemdUser, name: unit}
		}
		return supervisor{kind: kindSystemd, name: unit, ours: os.Geteuid() == 0}
	}
	if os.Getpid() == 1 || !detached && inContainer() {
		return supervisor{kind: kindContainer}
	}
	return supervisor{}
}

// unitOf returns the service of systemd in /proc/self/cgroup.
func unitOf(cgroup string) (unit string, ofUser bool) {
	for line := range strings.Lines(cgroup) {
		f := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(f) < 3 {
			continue
		}
		for p := f[2]; len(p) > 1; p = path.Dir(p) {
			if name := path.Base(p); strings.HasSuffix(name, ".service") && !strings.HasPrefix(name, "user@") {
				return name, strings.Contains(p, "/user@")
			}
		}
	}
	return "", false
}

// startedBy reports whether the agent, or the script that waits for it, is
// what the unit runs. An agent of cron is in the cgroup of cron.
func startedBy(unit string, ofUser, detached bool) bool {
	args := []string{"show", "--property=MainPID", "--value", unit}
	if ofUser {
		args = append([]string{"--user"}, args...)
	}
	out, err := systemctl(args...)
	if err != nil {
		// A normal user may have no way to ask.
		return !detached && os.Getppid() == 1
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	return err == nil && (pid == os.Getpid() || !detached && pid == os.Getppid())
}

func inContainer() bool {
	if _, err := os.Stat("/run/.containerenv"); err == nil || os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return true
	}
	// A container of LXC is a whole system, whose programs run as elsewhere.
	name, yes := agent.DetectContainer("/")
	return yes && name != "lxc"
}

func systemctl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", args...).Output() //nolint:gosec // G204: the arguments are ours, and the name of our unit
	var failed *exec.ExitError
	if errors.As(err, &failed) && len(failed.Stderr) > 0 {
		err = errors.New("systemctl: " + strings.TrimSpace(string(failed.Stderr)))
	}
	return string(out), err
}
