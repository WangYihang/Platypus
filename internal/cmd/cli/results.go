package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// execResult is what came of a command on one host, as --json shows it.
type execResult struct {
	Host   string `json:"host"`
	HostID string `json:"host_id"`
	// State is succeeded, failed, offline, cancelled or unknown.
	State     string `json:"state"`
	ExitCode  int    `json:"exit_code"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Truncated bool   `json:"truncated,omitzero"`
	Error     string `json:"error,omitzero"`
}

func newExecResult(r *platypus.Result) execResult {
	return execResult{
		Host: r.Host, HostID: r.HostID, State: r.State, ExitCode: r.ExitCode,
		Stdout: r.Stdout, Stderr: r.Stderr, Truncated: r.Truncated, Error: r.Error,
	}
}

// startedTasks follows new tasks to their end, or only names them. more are
// the results of hosts that are in none of them.
func startedTasks(rc *runContext, client *platypus.Client, started []*api.BulkTaskView, more []execResult, detach bool) error {
	if !detach {
		tasks := make([]*platypus.Task, len(started))
		for i, t := range started {
			var err error
			if tasks[i], err = client.Task(rc, t.ID); err != nil {
				return err
			}
		}
		return follow(rc, tasks, more)
	}
	for _, t := range started {
		var err error
		if rc.json {
			err = rc.printJSON(t)
		} else {
			_, err = fmt.Fprintln(rc.out, t.ID)
		}
		if err != nil {
			return err
		}
	}
	return notAll(more)
}

// notAll is the error if something is missing on one of the hosts.
func notAll(all []execResult) error {
	if slices.ContainsFunc(all, func(r execResult) bool { return r.State != "succeeded" }) {
		return &exitError{code: exitNotAll}
	}
	return nil
}

// follow shows the results of tasks as they come. Ctrl+C ends only that: a
// command that runs cannot be stopped.
func follow(rc *runContext, tasks []*platypus.Task, more []execResult) error {
	all := slices.Concat([]execResult{}, more)
	missing := false
	for _, task := range tasks {
		got, err := followOne(rc, task)
		if err != nil {
			return err
		}
		missing = missing || len(got) != task.Hosts
		all = append(all, got...)
	}
	left := slices.DeleteFunc(slices.Clone(more), func(r execResult) bool { return r.State == "succeeded" })
	if len(left) > 0 {
		rc.say("%s left out.", count(len(left), "host"))
	}
	if rc.json {
		if err := rc.printJSON(all); err != nil {
			return err
		}
	}
	if missing {
		return &exitError{code: exitNotAll}
	}
	return notAll(all)
}

func followOne(rc *runContext, task *platypus.Task) ([]execResult, error) {
	var all []execResult
	states := map[string]int{}
	for r, err := range task.Results(rc) {
		if err != nil {
			rc.say("The task goes on. To follow it again: platypus-cli task follow %s", task.ID)
			return nil, err
		}
		states[r.State]++
		all = append(all, newExecResult(r))
		if rc.json {
			continue
		}
		if r.State == "succeeded" && strings.HasPrefix(task.Kind, "plugin_") {
			r.Stdout = "installed"
		}
		rc.showResult(r)
	}
	var parts []string
	for _, state := range []string{"succeeded", "failed", "offline", "cancelled", "unknown"} {
		if n := states[state]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, state))
		}
	}
	summary := strings.Join(parts, ", ") + "."
	if states["succeeded"] != task.Hosts {
		summary += " To try the others again: platypus-cli task retry " + task.ID
	}
	rc.say("%s", summary)
	return all, nil
}

// showResult writes the output with the name of the host before each line.
func (rc *runContext) showResult(r *platypus.Result) {
	name := printable(r.Host)
	lines(rc.out, name, r.Stdout)
	lines(rc.errOut, name, r.Stderr)
	var notes []string
	switch r.State {
	case "succeeded":
	case "failed":
		if r.ExitCode != 0 {
			notes = append(notes, fmt.Sprintf("exit code %d", r.ExitCode))
		} else if r.Error == "" {
			notes = append(notes, "failed")
		}
	case "unknown":
		notes = append(notes, "unknown: it may have run")
	default:
		notes = append(notes, r.State+", nothing was sent")
	}
	if r.Truncated {
		notes = append(notes, "the output was longer")
	}
	said := r.Error == fmt.Sprintf("exit status %d", r.ExitCode) || slices.Contains(notes, r.Error)
	if r.Error != "" && !said {
		notes = append(notes, r.Error)
	}
	if len(notes) > 0 {
		lines(rc.errOut, name, strings.Join(notes, "; "))
	}
}

// lines writes text without what would control the terminal: in between the
// lines of other hosts it would change those too.
func lines(w io.Writer, name, text string) {
	for line := range strings.Lines(text) {
		line = strings.Map(func(r rune) rune {
			if r == '\t' || unicode.IsPrint(r) {
				return r
			}
			return -1
		}, line)
		_, _ = fmt.Fprintf(w, "%s | %s\n", name, line)
	}
}
