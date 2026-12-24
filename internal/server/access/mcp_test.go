package access

import (
	"cmp"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// mcpTool is a tool as tools/list describes it.
type mcpTool struct {
	Name        string
	InputSchema struct {
		Properties map[string]any
		Required   []string
	}
}

// rpc sends one MCP request and returns its result.
func (s *accessServer) rpc(t *testing.T, token, method string, params, result any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	must(t, err)
	w := s.do(http.MethodPost, "/api/v1/mcp", token, string(body))
	var out struct{ Result json.RawMessage }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Result == nil {
		t.Fatalf("%s: %d %s", method, w.Code, w.Body)
	}
	must(t, json.Unmarshal(out.Result, result))
}

// tools returns every tool, whoever asks: a client without a permission
// sees its tools and is refused when it calls one.
func (s *accessServer) tools(t *testing.T) map[string]mcpTool {
	t.Helper()
	var list struct{ Tools []mcpTool }
	s.rpc(t, s.sessionOf(t, s.root.ID), "tools/list", map[string]any{}, &list)
	out := map[string]mcpTool{}
	for _, tl := range list.Tools {
		out[tl.Name] = tl
	}
	return out
}

// toolObjects are the objects that tools name by id.
var toolObjects = map[string]string{
	"get_alert": "alerts/:id", "list_inspection_runs": "inspections/:id", "list_inspection_results": "inspection_runs/:id",
	"list_host_backups": "backups/:cid", "get_host_report": "reports/:rid", "list_backup_check_hosts": "backup-checks/:cid",
}

// callTool calls a tool on host in project, or on what it names of objects,
// and returns its text.
func (s *accessServer) callTool(t *testing.T, tl mcpTool, project, host string, objects map[string]string, token string) string {
	t.Helper()
	object := cmp.Or(objects[toolObjects[tl.Name]], "ghost")
	known := map[string]any{
		"project": project, "host": host, "host_ids": []string{host, s.here.host.ID}, "id": object, "inspection_id": object, "check_id": object, "report_id": object,
		"path": "/", "command": "id", "section": "environment",
	}
	if tl.Name == "read_host_lists" {
		known["section"] = "packages"
	}
	args := map[string]any{}
	for name := range tl.InputSchema.Properties {
		if v := known[name]; v != nil && (name != "path" || slices.Contains(tl.InputSchema.Required, name)) {
			args[name] = v
		}
	}
	for _, name := range tl.InputSchema.Required {
		if args[name] == nil {
			t.Fatalf("%s: give callTool a value for %s", tl.Name, name)
		}
	}
	var out struct {
		Content []struct{ Text string }
		IsError bool
	}
	s.rpc(t, token, "tools/call", map[string]any{"name": tl.Name, "arguments": args}, &out)
	if strings.Contains(out.Content[0].Text, "validating") {
		t.Fatalf("%s: %s", tl.Name, out.Content[0].Text)
	}
	return out.Content[0].Text
}

func TestEveryToolHasARule(t *testing.T) {
	s := newAccessServer(t)
	rules := parseRules(t, toolRules)
	for name := range s.tools(t) {
		if rules[name] == "" {
			t.Errorf("%s has no rule: say in toolRules what a caller needs", name)
		}
		delete(rules, name)
	}
	for name := range rules {
		t.Errorf("%s has a rule and is no tool", name)
	}
}

// TestRoutesNeedTheirPermission for the MCP tools.
func TestToolsNeedTheirPermission(t *testing.T) {
	s := newAccessServer(t)
	rules, tools := parseRules(t, toolRules), s.tools(t)
	callersFor := s.callers(t)
	for _, name := range slices.Sorted(maps.Keys(tools)) {
		need := rules[name]
		for _, c := range callersFor(need) {
			text := s.callTool(t, tools[name], s.here.id, s.here.host.ID, s.here.objects, c.token)
			if refused := strings.HasPrefix(text, "forbidden: "); refused == c.may(need) {
				t.Errorf("%s as %s, needs %s: %s", name, c.name, need, text)
			}
		}
	}
}

// What another project holds reaches nobody through a tool, by id, by name
// or in a list.
func TestToolsStopAtTheProject(t *testing.T) {
	s := newAccessServer(t)
	admin := s.session(t, "neighbour", "viewer", s.here.id, "admin")
	for name, tl := range s.tools(t) {
		objects := s.there.objects
		if name == "list_projects" {
			continue
		}
		for _, host := range []string{s.there.host.ID, s.there.host.Hostname} {
			if _, ok := tl.InputSchema.Properties["host"]; ok {
				text := s.callTool(t, tl, "", host, objects, admin)
				if !strings.HasPrefix(text, "forbidden: ") && !strings.HasPrefix(text, "not found: ") && !strings.HasPrefix(text, "not_found: ") {
					t.Errorf("%s on host %s: %s", name, host, text)
				}
				ghost := s.callTool(t, tl, "", "ghost", objects, admin)
				if strings.ReplaceAll(text, host, "ghost") != ghost {
					t.Errorf("%s tells that host %s is there: %q, for no host %q", name, host, text, ghost)
				}
			}
		}
		if _, ok := tl.InputSchema.Properties["project"]; ok {
			if text := s.callTool(t, tl, s.there.id, s.there.host.ID, objects, admin); !strings.HasPrefix(text, "forbidden: ") {
				t.Errorf("%s on the other project: %s", name, text)
			}
		}
		if toolObjects[name] != "" || slices.Contains(tl.InputSchema.Required, "host_ids") {
			text, ghost := s.callTool(t, tl, s.here.id, s.there.host.ID, objects, admin), s.callTool(t, tl, s.here.id, "ghost", nil, admin)
			if strings.ReplaceAll(text, s.there.host.ID, "ghost") != ghost {
				t.Errorf("%s with ids of the other project: %q, for ids of nothing %q", name, text, ghost)
			}
		}
	}
	var out struct {
		Content []struct{ Text string }
	}
	for _, name := range []string{"list_projects", "list_hosts"} {
		s.rpc(t, admin, "tools/call", map[string]any{"name": name, "arguments": map[string]any{}}, &out)
		for _, c := range out.Content {
			if strings.Contains(c.Text, s.there.id) || strings.Contains(c.Text, s.there.host.Hostname) {
				t.Errorf("%s shows the other project: %s", name, c.Text)
			}
		}
	}
}

// A report comes as a file, not as text that fills the model's context.
func TestReportToolGivesAPDF(t *testing.T) {
	s := newAccessServer(t)
	var out struct {
		Content []struct {
			Type     string
			Resource struct {
				MIMEType string
				Blob     []byte
			}
		}
		StructuredContent struct{ Sections []struct{ State string } }
	}
	s.rpc(t, s.session(t, "reader", "viewer", s.here.id, "admin"), "tools/call", map[string]any{
		"name": "get_host_report", "arguments": map[string]any{"host": s.here.host.ID, "report_id": s.here.objects["reports/:rid"], "lang": "zh-CN"},
	}, &out)
	if len(out.Content) != 3 || len(out.StructuredContent.Sections) != 13 {
		t.Fatalf("answer: %+v", out)
	}
	if f := out.Content[2]; f.Type != "resource" || f.Resource.MIMEType != "application/pdf" || !strings.HasPrefix(string(f.Resource.Blob), "%PDF-") {
		t.Errorf("file: %s %s, %d bytes", f.Type, f.Resource.MIMEType, len(f.Resource.Blob))
	}
}
