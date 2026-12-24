package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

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
	Raw    bool     `help:"Write the output of one host byte by byte, for output that is no text."`
	jsonFlag
	connection
}

func (*execCmd) Help() string {
	return `The command comes after two dashes:

  platypus-cli exec web-1 -- systemctl status nginx
  platypus-cli exec --tag role=web --shell -- 'df -h | tail -1'

On one host that you name, the exit code is that of the command, or 125 if it could not be run or its output is too long. On several it is 0 if all succeeded and 5 if not.

A command is stopped after 5 minutes. Its output is text, unless you add --raw. One host sends at most 900 KiB of output and 100 KiB of errors, several 16 KiB each; for more, use cp or terminal.`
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
	case c.Raw && (len(c.Hosts) != 1 || c.Detach || c.JSON):
		return usagef("--raw is for the output of one host that you name, without --json and --detach")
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
	run := host.Exec
	if c.Raw {
		run = c.raw(client, host)
	}
	r, err := run(rc, command[0], command[1:]...)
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
	switch {
	case err != nil:
		return err
	case r.Truncated:
		return errOutputCut
	case !c.Raw && strings.ContainsRune(r.Stdout, utf8.RuneError):
		rc.say("Some of the output is no text and was lost. To get every byte, add --raw.")
	}
	if r.ExitCode == 0 {
		return nil
	}
	return &exitError{code: exitOf(r.ExitCode)}
}

// errOutputCut: the output is there, but not all of it, so a script must not
// take the command for done.
var errOutputCut = errors.New("the end of the output is missing: a host sends at most 900 KiB of output and 100 KiB of errors. " +
	"Write it to a file on the host and get that with platypus-cli cp, or use platypus-cli terminal")

// raw is host.Exec with every byte of the output.
func (c *execCmd) raw(client *platypus.Client, host *platypus.Host) func(context.Context, string, ...string) (*platypus.Result, error) {
	return func(ctx context.Context, command string, args ...string) (*platypus.Result, error) {
		project, err := client.ProjectID(ctx)
		if err != nil {
			return nil, err
		}
		r, err := client.API().Exec(ctx, project, host.AgentID, &api.V2RPCExecBody{
			Command: command, Args: args, TimeoutMs: new(int64(execTimeout)), Raw: new(true),
		})
		if err != nil {
			return nil, err
		}
		if r.Error != "" {
			return nil, fmt.Errorf("%s: %w: %s", host.Name, platypus.ErrNotRun, r.Error)
		}
		return &platypus.Result{
			ExitCode: int(r.ExitCode), Stdout: string(r.StdoutBase64), Stderr: string(r.StderrBase64),
			Truncated: r.StdoutTruncated || r.StderrTruncated,
		}, nil
	}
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
		where, err := c.where(rc, client, project)
		if err != nil {
			return err
		}
		if err := rc.confirm(fmt.Sprintf("Run on %s of %s: %s?", count(len(agents), "host"), where, line)); err != nil {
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

// where names the project and its server, so that nobody runs a command in
// another place than they think.
func (c *execCmd) where(ctx context.Context, client *platypus.Client, project string) (string, error) {
	a, err := c.account()
	if err != nil {
		return "", err
	}
	all, err := client.API().ListProjects(ctx) // get_project takes a permission that login does not ask for
	if err != nil {
		return "", err
	}
	name := project
	if i := slices.IndexFunc(all.Projects, func(p api.ProjectResponse) bool { return p.ID == project }); i >= 0 {
		name = all.Projects[i].Name
	}
	return fmt.Sprintf("%s (%s)", name, hostOf(a.server)), nil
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
