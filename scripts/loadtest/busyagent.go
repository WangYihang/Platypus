package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const busyContainer = "platypus-perf-busy"

// busyKinds are what the server collects by itself, by the name in the API.
var busyKinds = []string{
	"env", "command-history", "ssh-audit", "auth-events", "autostart", "containers", "credential-files",
	"network-security", "package-audit", "hardware", "developer-tools", "git-repositories",
}

// start runs the host's programs, and returns what puts the agent among them.
func (b busyHost) start(ctx context.Context, image string) ([]string, error) {
	_ = docker(ctx, nil, "rm", "-f", busyContainer)
	run := append([]string{"run", "-d", "--name", busyContainer, "--pids-limit", "-1", "-e", "PROCESSES=" + strconv.Itoa(busyProcesses)}, b.mounts()...)
	if err := docker(ctx, nil, append(run, "--entrypoint", "bash", image, "-c", processes)...); err != nil {
		return nil, err
	}
	for {
		var logs string
		if err := docker(ctx, &logs, "logs", busyContainer); err != nil {
			return nil, err
		}
		if strings.Contains(logs, "started") {
			// Without this capability root in a container cannot read the
			// environment of another user's program, which root on a host can.
			return append(b.mounts(), "--pid", "container:"+busyContainer, "--cap-add", "SYS_PTRACE"), nil
		}
		if !pause(ctx, time.Second) {
			return nil, ctx.Err()
		}
	}
}

func (a *realAgent) hostNote() string {
	if a.busy {
		return "The host has 2,000 processes, 50 users, 200,000 files in one home and 4 GB of logs, with 1.2 million failed logins a day."
	}
	return "The container has few processes, users and logs: collecting from a real host costs more."
}

// collectEach collects every kind of a busy host alone and says what each cost.
func (a *realAgent) collectEach(ctx context.Context) error {
	if !a.busy {
		return nil
	}
	say("each kind is collected alone")
	for _, kind := range busyKinds {
		if err := os.WriteFile(fmt.Sprintf("/proc/%d/clear_refs", a.pid), []byte("5"), 0); err != nil {
			return fmt.Errorf("reset the highest memory (needs root): %w", err)
		}
		read := bytesRead(a.pid)
		u, err := a.spend(func() error {
			err := a.person.do(ctx, http.MethodPost, a.path("hosts/{h}/"+kind+"/refresh"), nil, nil)
			if err != nil && ctx.Err() == nil {
				a.res.Notes = append(a.res.Notes, kind+": "+err.Error())
				return nil
			}
			return err
		})
		if err != nil {
			return err
		}
		a.add(kind, u)
		a.res.add(kind+": read", "MB", float64(bytesRead(a.pid)-read)/mega, 0)
		a.res.add(kind+": memory, highest", "MB", memoryMB(a.pid, memoryHighest), agentMemoryMB)
	}
	return nil
}

// bytesRead is what a process read so far, from disk or cache.
func bytesRead(pid int) int64 {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/io", pid))
	if err != nil {
		return 0
	}
	first, _, _ := strings.Cut(string(raw), "\n")
	n, _ := strconv.ParseInt(strings.TrimPrefix(first, "rchar: "), 10, 64)
	return n
}

var errNoAgent = errors.New("the agent was not collected from within 5 minutes")
