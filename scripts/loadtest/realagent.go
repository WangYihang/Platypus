package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	agentContainer = "platypus-perf-agent"
	// The targets for one agent in docs/design/performance.md.
	agentCPU       = 0.005
	agentMemoryMB  = 100
	agentTrafficMB = 10
	hoursPerDay    = 24
)

// realAgent is one agent as it is released, in a container so that it does
// not change this machine. Its traffic goes through us, to be counted.
type realAgent struct {
	pid     int
	traffic traffic
	person  *person
	host    string
	agent   string
	busy    bool
	res     *result
}

// used is what the agent used for one thing.
type used struct {
	cpu  time.Duration
	mb   float64
	took time.Duration
}

func measureAgent(ctx context.Context, c config, out string, res *result) error {
	res.Hosts = 1
	dir := filepath.Join(c.dir, modeAgent)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	srv, err := startServer(c.server, dir, "", filepath.Join(out, "server.log"))
	if err != nil {
		return err
	}
	defer func() { _ = srv.stop() }()
	if err := srv.ready(ctx); err != nil {
		return err
	}
	a := &realAgent{res: res}
	if a.person, err = signIn(ctx, webClient(), adminName); err != nil {
		return err
	}
	defer func() { _ = docker(context.WithoutCancel(ctx), nil, "rm", "-f", agentContainer) }()
	var more []string
	if c.database == modeBusy {
		b := busyHost{filepath.Join(c.dir, "busy")}
		if b.dir, err = filepath.Abs(b.dir); err != nil {
			return err
		}
		if err := b.make(); err != nil {
			return err
		}
		defer func() { _ = docker(context.WithoutCancel(ctx), nil, "rm", "-f", busyContainer) }()
		if more, err = b.start(ctx, c.image); err != nil {
			return err
		}
		a.busy = true
	}
	if err := a.install(ctx, c, more); err != nil {
		return err
	}
	return a.measure(ctx, c.quiet)
}

func docker(ctx context.Context, out *string, args ...string) error {
	raw, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput() //nolint:gosec // G204: our own arguments
	if err != nil {
		return fmt.Errorf("docker %s: %w: %s", args[0], err, raw)
	}
	if out != nil {
		*out = strings.TrimSpace(string(raw))
	}
	return nil
}

// install starts the agent for the first time, in a container that shares
// this machine's network.
func (a *realAgent) install(ctx context.Context, c config, more []string) error {
	var t trust
	if err := a.person.do(ctx, http.MethodGet, "/api/v1/install/trust", nil, &t); err != nil {
		return err
	}
	addr, err := a.traffic.forward(ctx, serverAddr)
	if err != nil {
		return err
	}
	binary, err := filepath.Abs(c.agent)
	if err != nil {
		return err
	}
	_ = docker(ctx, nil, "rm", "-f", agentContainer)
	run := append([]string{"run", "-d", "--name", agentContainer, "--network", "host", "-v", binary + ":/platypus-agent:ro",
		"-e", "PLATYPUS_SERVER=" + addr, "-e", "PLATYPUS_INSTALL_TOKEN=" + enrolToken, "-e", "PLATYPUS_SERVER_KEY=" + t.ServerKey,
		"-e", "PLATYPUS_TLS_CA=" + base64.StdEncoding.EncodeToString([]byte(t.TLSCA))}, more...)
	return docker(ctx, nil, append(run, "--entrypoint", "/platypus-agent", c.image, "--no-mesh-discovery")...)
}

// forward passes connections on to addr and counts what they carry.
func (t *traffic) forward(ctx context.Context, addr string) (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	context.AfterFunc(ctx, func() { _ = l.Close() })
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = in.Close() }()
				out, err := t.dial(ctx, "tcp", addr)
				if err != nil {
					return
				}
				go func() { _, _ = io.Copy(out, in); _ = out.Close() }()
				_, _ = io.Copy(in, out)
			}()
		}
	}()
	return l.Addr().String(), nil
}

func (a *realAgent) measure(ctx context.Context, quiet time.Duration) error {
	say("a new agent connects; the server installs its plugins and collects")
	first, err := a.until(ctx, time.Now(), 0)
	if err != nil {
		return err
	}
	a.add("first connect, with the plugins", first)
	firstPeak := memoryMB(a.pid, memoryHighest)
	say("the agent restarts")
	begin := time.Now()
	bytes := a.traffic.bytes.Load()
	if err := docker(ctx, nil, "restart", "-t", "5", agentContainer); err != nil {
		return err
	}
	again, err := a.until(ctx, begin, bytes)
	if err != nil {
		return err
	}
	a.add("connect, everything collected", again)
	hourly, err := a.spend(func() error {
		for _, kind := range []string{"ssh-audit", "auth-events"} {
			if err := a.person.do(ctx, http.MethodPost, a.path("hosts/{h}/"+kind+"/refresh"), nil, nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.add("SSH keys and logins, collected every hour", hourly)
	quiet = max(quiet, unloaded)
	if err := a.collectEach(ctx); err != nil {
		return err
	}
	say("the agent is left alone for %s", quiet)
	idle, err := a.spend(func() error {
		if !pause(ctx, quiet) {
			return ctx.Err()
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.res.add("quiet: CPU", "% of a core", 100*idle.cpu.Seconds()/idle.took.Seconds(), 0)
	perDay := hostDay / idle.took.Seconds()
	cpu := idle.cpu.Seconds()*perDay + hoursPerDay*hourly.cpu.Seconds() + again.cpu.Seconds()
	a.res.add("in a day: CPU", "% of a core", 100*cpu/hostDay, 100*agentCPU)
	a.res.add("in a day: traffic", "MB", idle.mb*perDay+hoursPerDay*hourly.mb+again.mb, agentTrafficMB)
	a.res.add("memory, quiet", "MB", memoryMB(a.pid, memoryNow), 0)
	say("someone opens the pages of the host")
	if err := a.openPages(ctx); err != nil {
		return err
	}
	a.res.add("memory, highest", "MB", max(firstPeak, memoryMB(a.pid, memoryHighest)), agentMemoryMB)
	a.res.Notes = append(a.res.Notes, "A day is the quiet use, 24 hourly collections and one of everything. "+a.hostNote())
	return nil
}

func (a *realAgent) add(what string, u used) {
	a.res.add(what+": CPU time", "s", u.cpu.Seconds(), 0)
	a.res.add(what+": traffic", "MB", u.mb, 0)
	a.res.add(what+": took", "s", u.took.Seconds(), 0)
}

// until waits for the agent, started at begin, to be collected from, and
// returns what that took since.
func (a *realAgent) until(ctx context.Context, begin time.Time, bytes int64) (used, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	for {
		done, err := a.collectedSince(ctx, begin)
		if err != nil {
			return used{}, err
		}
		if done {
			break
		}
		if !pause(ctx, 500*time.Millisecond) {
			return used{}, errNoAgent
		}
	}
	var pid string
	if err := docker(ctx, &pid, "inspect", "-f", "{{.State.Pid}}", agentContainer); err != nil {
		return used{}, err
	}
	var err error
	if a.pid, err = strconv.Atoi(pid); err != nil {
		return used{}, err
	}
	now, err := processCPU(a.pid)
	return used{cpu: now, mb: float64(a.traffic.bytes.Load()-bytes) / mega, took: time.Since(begin)}, err
}

// collectedSince says whether the last kind of data the server collects
// after a connect was collected after begin.
func (a *realAgent) collectedSince(ctx context.Context, begin time.Time) (bool, error) {
	if a.host == "" {
		var list struct {
			Hosts []struct {
				ID    string `json:"id"`
				Agent string `json:"agent_id"`
			} `json:"hosts"`
		}
		if err := a.person.do(ctx, http.MethodGet, "/api/v1/projects/default/hosts", nil, &list); err != nil || len(list.Hosts) == 0 {
			return false, err
		}
		a.host, a.agent = list.Hosts[0].ID, list.Hosts[0].Agent
	}
	var status struct {
		Kinds []struct {
			Kind string `json:"kind"`
			Last int64  `json:"last_success_unix"`
			// The server was not built with the plugin for this kind.
			Attempt int64 `json:"last_attempt_unix"`
			Missing bool  `json:"collector_missing"`
		} `json:"kinds"`
	}
	if err := a.person.do(ctx, http.MethodGet, a.path("hosts/{h}/inventory/status"), nil, &status); err != nil {
		return false, err
	}
	for _, k := range status.Kinds {
		if k.Missing && k.Attempt > begin.Unix() {
			continue
		}
		if a.busy && k.Attempt > begin.Unix() {
			continue // what failed shows when each is collected alone
		}
		if k.Last <= begin.Unix() {
			return false, nil
		}
	}
	return len(status.Kinds) > 0, nil
}

func (a *realAgent) spend(do func() error) (used, error) {
	begin, bytes := time.Now(), a.traffic.bytes.Load()
	before, err := processCPU(a.pid)
	if err != nil {
		return used{}, err
	}
	if err := do(); err != nil {
		return used{}, err
	}
	after, err := processCPU(a.pid)
	return used{cpu: after - before, mb: float64(a.traffic.bytes.Load()-bytes) / mega, took: time.Since(begin)}, err
}

// path is a path below the project, for this agent.
func (a *realAgent) path(p string) string {
	return "/api/v1/projects/default/" + strings.NewReplacer("{h}", a.host, "{a}", a.agent).Replace(p)
}
