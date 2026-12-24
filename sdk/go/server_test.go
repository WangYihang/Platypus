package platypus

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The tests here need a server with one agent: `task test -- python` starts it
// and runs them.
func serverClient(t *testing.T, tokenVariable string, opts ...Option) *Client {
	t.Helper()
	address := os.Getenv("PLATYPUS_URL")
	if address == "" {
		t.Skip("PLATYPUS_URL is not set: task test -- python")
	}
	if len(opts) == 0 {
		ca, err := os.ReadFile(os.Getenv("PLATYPUS_CA"))
		if err != nil {
			t.Fatal(err)
		}
		opts = []Option{WithCA(ca)}
	}
	c, err := New(address, os.Getenv(tokenVariable), opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func theHost(t *testing.T, c *Client) (project string, host HostResponse) {
	t.Helper()
	projects, err := c.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	project = projects.Projects[0].ID
	hosts, err := c.ListHosts(t.Context(), project, &ListHostsQuery{Status: []string{"online"}})
	if err != nil || len(hosts.Hosts) != 1 {
		t.Fatalf("hosts = %+v, %v", hosts, err)
	}
	return project, hosts.Hosts[0]
}

func TestServerCommands(t *testing.T) {
	c := serverClient(t, "PLATYPUS_TOKEN")
	project, host := theHost(t, c)
	done, err := c.Exec(t.Context(), project, host.AgentID, &V2RPCExecBody{Command: "sh", Args: []string{"-c", "echo out; echo err >&2; exit 3"}})
	if err != nil || done.ExitCode != 3 || done.Stdout != "out\n" || done.Stderr != "err\n" {
		t.Errorf("exec = %+v, %v", done, err)
	}
	started, err := c.BulkExec(t.Context(), project, &BulkExecRequest{AgentIDs: []string{host.AgentID}, Command: "true", Async: new(true)})
	if err != nil || started.BulkTaskView == nil {
		t.Fatalf("started = %+v, %v", started, err)
	}
	if task, err := c.WaitForTask(t.Context(), project, started.BulkTaskView.ID); err != nil || task.State != "finished" {
		t.Errorf("task = %+v, %v", task, err)
	}
}

func TestServerErrors(t *testing.T) {
	c := serverClient(t, "PLATYPUS_TOKEN")
	project, _ := theHost(t, c)
	_, err := c.ListUsers(t.Context())
	if e, ok := errors.AsType[*Error](err); !ok || e.Code != CodeForbidden || e.Permission == "" {
		t.Errorf("err = %v, want forbidden with the permission", err)
	}
	if _, err := c.GetHost(t.Context(), project, "nobody"); !IsCode(err, CodeNotFound) {
		t.Errorf("err = %v, want not_found", err)
	}
	if _, err := serverClient(t, "NO_TOKEN").ListProjects(t.Context()); !IsCode(err, CodeUnauthenticated) {
		t.Errorf("err = %v, want unauthenticated", err)
	}
	if _, err := serverClient(t, "PLATYPUS_TOKEN", WithRetries(0)).ListProjects(t.Context()); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("err = %v, want an unknown certificate", err)
	}
}

// Every read that needs no more than a project and a host: an answer that does
// not fit the types is an error.
func TestServerReadsFitTheTypes(t *testing.T) {
	c := serverClient(t, "PLATYPUS_SESSION")
	project, host := theHost(t, c)
	known := map[string]string{"pid": project, "hid": host.ID, "agent_id": host.AgentID}
	fit := 0
	for id, needs := range reads(t) {
		args := []reflect.Value{reflect.ValueOf(t.Context())}
		for _, name := range needs {
			if known[name] != "" {
				args = append(args, reflect.ValueOf(known[name]))
			}
		}
		if len(args) != len(needs)+1 {
			continue
		}
		err := callByID(t, c, id, args)
		if err == nil {
			fit++
		} else if _, refused := errors.AsType[*Error](err); !refused {
			t.Errorf("%s: %v", id, err)
		}
	}
	if fit <= 40 {
		t.Errorf("only %d reads had an answer", fit)
	}
	t.Logf("%d reads fit", fit)
}

// reads are the ids of the GET operations, with the parameters they need.
func reads(t *testing.T) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile("../../docs/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]struct {
			Get *struct {
				ID         string `json:"operationId"`
				WebUI      bool   `json:"x-web-ui"`
				Parameters []struct {
					Name     string `json:"name"`
					Required bool   `json:"required"`
				} `json:"parameters"`
			} `json:"get"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	found := map[string][]string{}
	for _, path := range spec.Paths {
		if path.Get == nil || path.Get.WebUI || path.Get.ID == "open_terminal" { // not in the client
			continue
		}
		found[path.Get.ID] = nil
		for _, p := range path.Get.Parameters {
			if p.Required {
				found[path.Get.ID] = append(found[path.Get.ID], p.Name)
			}
		}
	}
	return found
}

func callByID(t *testing.T, c *Client, id string, args []reflect.Value) error {
	t.Helper()
	v := reflect.ValueOf(c)
	for i := range v.NumMethod() {
		if !strings.EqualFold(v.Type().Method(i).Name, strings.ReplaceAll(id, "_", "")) {
			continue
		}
		if m := v.Method(i).Type(); m.NumIn() > len(args) { // the optional questions
			args = append(args, reflect.Zero(m.In(len(args))))
		}
		out := v.Method(i).Call(args)
		if res, ok := out[0].Interface().(*http.Response); ok && res != nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
		}
		err, _ := out[len(out)-1].Interface().(error)
		return err
	}
	t.Errorf("no method for %s", id)
	return nil
}
