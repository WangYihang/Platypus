package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// exitNotRun: Platypus could not run the command on the one host that was
// named. Otherwise exec ends with the exit code of the command.
const exitNotRun = 125

// execTimeout is how long a command may run, the most that the server allows.
const execTimeout = 5 * 60 * 1000 // ms

type execCmd struct {
	Hosts  []string `arg:"" optional:"" name:"host" complete:"host" help:"Names or IDs of the hosts."`
	Tag    tags     `placeholder:"KEY=VALUE" help:"Every host with this tag; KEY alone for any value. Repeatable: a host must have all."`
	All    bool     `help:"Every host of the project."`
	Shell  bool     `help:"The command is a line for the shell of the host: sh, or cmd on Windows."`
	Yes    bool     `short:"y" help:"Do not ask before a command for --tag or --all."`
	Detach bool     `help:"Do not wait for the hosts: print the ID of the task."`
	jsonFlag
	connection
}

func (*execCmd) Help() string {
	return `The command comes after two dashes:

  platypus-cli exec web-1 -- systemctl status nginx
  platypus-cli exec --tag role=web --shell -- 'df -h | tail -1'

On one host that you name, the exit code is that of the command, or 125 if it could not be run. On several it is 0 if all succeeded and 5 if not.

A command is stopped after 5 minutes. Its output is text, and at most 16 KiB from each of several hosts; for files, and all that is no text, use cp.`
}

func (c *execCmd) Run(rc *runContext) error {
	if err := c.check(rc.command); err != nil {
		return err
	}
	if len(c.Hosts) != 1 || c.Detach {
		return c.onMany(rc)
	}
	err := c.onOne(rc)
	if _, ended := errors.AsType[*exitError](err); err == nil || ended || rc.Err() != nil {
		return err
	}
	return &exitError{exitNotRun, err}
}

func (c *execCmd) check(command []string) error {
	chosen := 0
	for _, is := range []bool{len(c.Hosts) > 0, len(c.Tag) > 0, c.All} {
		if is {
			chosen++
		}
	}
	switch {
	case len(command) == 0 || command[0] == "":
		return usagef("no command: write it after two dashes, as in platypus-cli exec web-1 -- uptime")
	case chosen == 0:
		return usagef("no hosts: name them, or use --tag or --all")
	case chosen > 1:
		return usagef("either name hosts, or use --tag, or --all")
	}
	return nil
}

func (c *execCmd) onOne(rc *runContext) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	host, err := client.Host(rc, c.Hosts[0])
	if err != nil {
		return err
	}
	command := rc.command
	if c.Shell {
		shell := []string{"sh", "-c"}
		if host.OS == "windows" {
			shell = []string{"cmd", "/c"}
		}
		command = append(shell, strings.Join(command, " "))
	}
	r, err := host.Exec(rc, command[0], command[1:]...)
	if errors.Is(err, context.Canceled) {
		return &explained{"interrupted; the command may go on, on the host", err}
	}
	if err != nil {
		return err
	}
	if rc.json {
		err = rc.printJSON([]execResult{newExecResult(r)})
	} else {
		_, err = fmt.Fprint(rc.out, r.Stdout)
		_, _ = fmt.Fprint(rc.errOut, r.Stderr)
	}
	if err != nil || r.ExitCode == 0 {
		return err
	}
	return &exitError{code: r.ExitCode & 0xff} // -1, for a command that was stopped, is 255
}

func (c *execCmd) onMany(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	agents, err := c.agents(rc, client, project)
	if err != nil {
		return err
	}
	line := strings.Join(rc.command, " ")
	if len(c.Hosts) == 0 && !c.Yes {
		if err := rc.confirm(fmt.Sprintf("Run on %s: %s?", count(len(agents), "host"), line)); err != nil {
			return err
		}
	}
	req := &api.BulkExecRequest{AgentIDs: agents, Command: rc.command[0], Args: rc.command[1:], Async: new(true), TimeoutMs: new(int64(execTimeout))}
	if c.Shell {
		req.Command, req.Args, req.Shell = line, nil, new(true)
	}
	if len(c.Hosts) == 0 {
		req.Selector = new(platypus.Filter{Tags: c.Tag, All: c.All}.String())
	}
	started, err := client.API().BulkExec(rc, project, req)
	if err != nil {
		return err
	}
	if started.BulkTaskView == nil {
		return fmt.Errorf("%w: no task", api.ErrNotPlatypus)
	}
	return startedTask(rc, client, started.BulkTaskView, c.Detach)
}

// agents are those of the hosts that get the command.
func (c *execCmd) agents(rc *runContext, client *platypus.Client, project string) ([]string, error) {
	var out []string
	for _, name := range c.Hosts {
		h, err := client.Host(rc, name)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, h.AgentID) {
			out = append(out, h.AgentID)
		}
	}
	if len(c.Hosts) > 0 {
		return out, nil
	}
	hosts, err := listHosts(rc, client, project, &api.ListHostsQuery{Tag: c.Tag})
	if err != nil {
		return nil, err
	}
	for _, h := range hosts {
		if h.ApprovalStatus == "approved" && h.AgentID != "" {
			out = append(out, h.AgentID)
		}
	}
	if left := len(hosts) - len(out); left > 0 {
		rc.say("Without %s not approved.", count(left, "host"))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("host: %w: none matches", platypus.ErrNotFound)
	}
	return out, nil
}

func listHosts(ctx context.Context, client *platypus.Client, project string, q *api.ListHostsQuery) ([]api.HostResponse, error) {
	return pages(func(cursor string) (*api.HostListResponse, error) {
		q.Limit, q.Cursor = pageSize, cursor
		return client.API().ListHosts(ctx, project, q)
	}, func(p *api.HostListResponse) []api.HostResponse { return p.Hosts })
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
