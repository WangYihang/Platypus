package platypus

import (
	"iter"
	"os"
	"path/filepath"
	"testing"
)

type callArgs struct {
	Project       *string  `json:"project"`
	Tags          []string `json:"tags"`
	Text          string   `json:"text"`
	Status        string   `json:"status"`
	All           bool     `json:"all"`
	Name          string   `json:"name"`
	Command       []string `json:"command"`
	ID            string   `json:"id"`
	IDs           []string `json:"ids"`
	State         string   `json:"state"`
	Severity      string   `json:"severity"`
	Kind          string   `json:"kind"`
	Host          string   `json:"host"`
	Tag           string   `json:"tag"`
	Path          string   `json:"path"`    // on the host
	Content       *string  `json:"content"` // of the local file for an upload
	Exists        *string  `json:"exists"`  // what is at the target of a download
	Replace       bool     `json:"replace"`
	OS            string   `json:"os"`
	SkipTLSVerify bool     `json:"skip_tls_verify"`
}

func (a callArgs) filter() Filter {
	return Filter{Tags: a.Tags, Text: a.Text, Status: a.Status, All: a.All}
}

func (a callArgs) copyOptions() []CopyOption {
	if a.Replace {
		return []CopyOption{Replace()}
	}
	return nil
}

type fields = map[string]any

// calls has every call of sdk/calls.json, with its result as that file has it.
var calls = map[string]func(t *testing.T, c *Client, a callArgs) (any, error){
	"projects": func(t *testing.T, c *Client, _ callArgs) (any, error) { return c.Projects(t.Context()) },
	"hosts": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return collect(c.Hosts(t.Context(), a.filter()), hostFields)
	},
	"host": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return one(hostFields)(c.Host(t.Context(), a.Name))
	},
	"exec": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return one(taskFields)(c.Exec(t.Context(), a.filter(), a.Command[0], a.Command[1:]...))
	},
	"task": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return one(taskFields)(c.Task(t.Context(), a.ID))
	},
	"tasks": func(t *testing.T, c *Client, _ callArgs) (any, error) {
		return collect(c.Tasks(t.Context()), taskFields)
	},
	"task.results": func(t *testing.T, c *Client, _ callArgs) (any, error) {
		return collect(testTask(c).Results(t.Context()), resultFields)
	},
	"task.cancel": func(t *testing.T, c *Client, _ callArgs) (any, error) {
		return nil, testTask(c).Cancel(t.Context())
	},
	"task.retry": func(t *testing.T, c *Client, _ callArgs) (any, error) {
		return one(taskFields)(testTask(c).Retry(t.Context()))
	},
	"alerts": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return collect(c.Alerts(t.Context(), AlertFilter{State: a.State, Severity: a.Severity, Host: a.Host}), func(x *Alert) fields {
			return fields{"id": x.ID, "kind": x.Kind, "severity": x.Severity, "state": x.State, "host": x.Host, "host_id": x.HostID, "title": x.Title, "count": x.Count}
		})
	},
	"acknowledge": func(t *testing.T, c *Client, a callArgs) (any, error) {
		var alerts []*Alert
		for _, id := range a.IDs {
			alerts = append(alerts, &Alert{ID: id})
		}
		return nil, c.Acknowledge(t.Context(), alerts...)
	},
	"problems": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return collect(c.Problems(t.Context(), ProblemFilter{Kind: a.Kind, Severity: a.Severity, Host: a.Host, Tag: a.Tag}), func(p *Problem) fields {
			return fields{"kind": p.Kind, "severity": p.Severity, "host": p.Host, "host_id": p.HostID, "title": p.Title, "detail": p.Detail, "remedy": p.Remedy}
		})
	},
	"install_command": func(t *testing.T, c *Client, a callArgs) (any, error) {
		if a.SkipTLSVerify {
			return c.InstallCommand(t.Context(), a.OS, SkipTLSVerify())
		}
		return c.InstallCommand(t.Context(), a.OS)
	},
	"host.exec": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return one(resultFields)(testHost(c).Exec(t.Context(), a.Command[0], a.Command[1:]...))
	},
	"host.files": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return collect(testHost(c).Files(t.Context(), a.Path), func(f *File) fields {
			return fields{"name": f.Name, "size": f.Size, "is_dir": f.Mode.IsDir(), "link_to": f.LinkTo}
		})
	},
	"host.read_file": func(t *testing.T, c *Client, a callArgs) (any, error) {
		data, err := testHost(c).ReadFile(t.Context(), a.Path)
		return string(data), err
	},
	"host.upload": func(t *testing.T, c *Client, a callArgs) (any, error) {
		return nil, testHost(c).Upload(t.Context(), localFile(t, a.Content), a.Path, a.copyOptions()...)
	},
	// The result is what is in the local file afterwards.
	"host.download": func(t *testing.T, c *Client, a callArgs) (any, error) {
		local := localFile(t, a.Exists)
		err := testHost(c).Download(t.Context(), a.Path, local, a.copyOptions()...)
		if others, _ := filepath.Glob(local + "?*"); len(others) > 0 {
			t.Errorf("left %v", others)
		}
		data, readErr := os.ReadFile(local)
		if readErr != nil {
			return fields{"missing": true}, err
		}
		return string(data), err
	},
}

func testHost(c *Client) *Host { return &Host{ID: "h1", AgentID: "a1", Name: "web-1", client: c} }
func testTask(c *Client) *Task { return &Task{ID: "t1", Kind: "exec", client: c} }

func hostFields(h *Host) fields {
	return fields{"id": h.ID, "agent_id": h.AgentID, "name": h.Name, "os": h.OS, "address": h.Address, "online": h.Online, "tags": h.Tags}
}

func taskFields(t *Task) fields {
	return fields{"id": t.ID, "kind": t.Kind, "title": t.Title, "finished": t.Finished, "hosts": t.Hosts, "counts": t.Counts}
}

func resultFields(r *Result) fields {
	return fields{
		"host": r.Host, "host_id": r.HostID, "state": r.State, "ok": r.OK, "exit_code": r.ExitCode,
		"stdout": r.Stdout, "stderr": r.Stderr, "truncated": r.Truncated, "error": r.Error,
	}
}

func one[T any](to func(*T) fields) func(*T, error) (any, error) {
	return func(v *T, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		return to(v), nil
	}
}

func collect[T any](rows iter.Seq2[*T, error], to func(*T) fields) (any, error) {
	out := []fields{}
	for row, err := range rows {
		if err != nil {
			return out, err
		}
		out = append(out, to(row))
	}
	return out, nil
}
