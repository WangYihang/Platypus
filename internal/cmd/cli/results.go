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

// startedTask follows a new task to its end, or only names it.
func startedTask(rc *runContext, client *platypus.Client, t *api.BulkTaskView, detach bool) error {
	if !detach {
		task, err := client.Task(rc, t.ID)
		if err != nil {
			return err
		}
		return follow(rc, task)
	}
	if rc.json {
		return rc.printJSON(t)
	}
	_, err := fmt.Fprintln(rc.out, t.ID)
	return err
}

// follow shows the results of a task as they come. Ctrl+C ends only that: a
// command that runs cannot be stopped.
func follow(rc *runContext, task *platypus.Task) error {
	all := []execResult{}
	states := map[string]int{}
	for r, err := range task.Results(rc) {
		if err != nil {
			rc.say("The task goes on. To follow it again: platypus-cli task follow %s", task.ID)
			return err
		}
		states[r.State]++
		if rc.json {
			all = append(all, newExecResult(r))
		} else {
			rc.showResult(r)
		}
	}
	if rc.json {
		if err := rc.printJSON(all); err != nil {
			return err
		}
	}
	good := states["succeeded"]
	var parts []string
	for _, state := range []string{"succeeded", "failed", "offline", "cancelled", "unknown"} {
		if n := states[state]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, state))
		}
	}
	summary := strings.Join(parts, ", ") + "."
	if good == task.Hosts {
		rc.say("%s", summary)
		return nil
	}
	rc.say("%s To try the others again: platypus-cli task retry %s", summary, task.ID)
	return &exitError{code: exitNotAll}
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
