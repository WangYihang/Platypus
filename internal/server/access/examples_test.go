package access

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// documented is what this test reads of an operation in docs/swagger.json.
type documented struct {
	ID         string   `json:"operationId"`
	WebUI      bool     `json:"x-web-ui"`
	Consumes   []string `json:"consumes"`
	Example    any      `json:"x-example"`
	Parameters []struct {
		Name     string `json:"name"`
		In       string `json:"in"`
		Required bool   `json:"required"`
		Example  any    `json:"x-example"`
	} `json:"parameters"`
}

// needsMore are the examples that a server refuses because it lacks what they
// name, and what it says.
var needsMore = map[string]string{
	"bulk_task_restore":      "a task of this kind keeps no old files",
	"accept_file_group":      "nothing to accept",
	"add_project_member":     "No user was added",
	"inspect_plugin":         "manifest_b64",
	"install_plugin":         "manifest_b64",
	"issue_install_artifact": "is not a hostname this server answers agents on",
	"open_ssh":               "this is a WebSocket", // which this test does not open
	"replace_role":           "a role keeps its slug",
	"set_second_factor":      "the secret is not one that this server made",
	"trust_plugin_publisher": "pubkey has key id 1fe8b442180f62e7, not ghost",
}

// The server takes the example of each route in the API reference: what it
// refuses is that something is not there, never what was sent. The ids in an
// example are those of objects here.
func TestExamplesAreAccepted(t *testing.T) {
	routes := documentedRoutes(t)
	s := newAccessServer(t)
	rules, refused := parseRules(t, routeRules), maps.Clone(needsMore)
	for _, name := range routeOrder(rules) {
		op, ok := routes[name]
		if !ok || op.WebUI {
			continue
		}
		w := s.example(t, name, op)
		if lacks := needsMore[op.ID]; lacks != "" && w.Code == http.StatusBadRequest && strings.Contains(w.Body.String(), lacks) {
			delete(refused, op.ID)
			continue
		}
		if w.Code == http.StatusBadRequest || w.Code == http.StatusRequestEntityTooLarge || w.Code == http.StatusInternalServerError {
			t.Errorf("%s: its example gets %d %s", op.ID, w.Code, w.Body)
		}
	}
	for id := range refused {
		t.Errorf("%s: its example is not refused: take it out of needsMore", id)
	}
}

// documentedRoutes are the operations of docs/swagger.json by route.
func documentedRoutes(t *testing.T) map[string]documented {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/swagger.json")
	must(t, err)
	var api struct {
		Paths map[string]map[string]documented `json:"paths"`
	}
	must(t, json.Unmarshal(raw, &api))
	routes := map[string]documented{}
	for path, methods := range api.Paths {
		for method, op := range methods {
			routes[strings.ToUpper(method)+" "+strings.NewReplacer("{", ":", "}", "").Replace(path)] = op
		}
	}
	return routes
}

func (s *accessServer) example(t *testing.T, name string, op documented) *httptest.ResponseRecorder {
	t.Helper()
	return s.exampleAs(t, name, op, s.sessionOf(t, s.root.ID))
}

// exampleAs calls a route as its example does, with token.
func (s *accessServer) exampleAs(t *testing.T, name string, op documented, token string) *httptest.ResponseRecorder {
	t.Helper()
	method, _, _ := strings.Cut(name, " ")
	target, body := s.exampleOn(t, name, op, exampleHosts{agent: s.here.host.AgentID, host: s.here.host.ID, other: "ghost"})
	return s.do(method, target, token, body)
}

// exampleHosts are what the hosts in an example become.
type exampleHosts struct {
	agent, host, other string
	// optional: also the parameters that name a host and that a call need not have.
	optional bool
}

// exampleOn is the example of a route on those hosts.
func (s *accessServer) exampleOn(t *testing.T, name string, op documented, on exampleHosts) (target, body string) {
	t.Helper()
	_, route, _ := strings.Cut(name, " ")
	query := url.Values{}
	for _, p := range op.Parameters {
		if p.In != "query" {
			continue
		}
		if namesHost := p.Name == "host" || strings.HasPrefix(p.Name, "host_id"); !p.Required {
			if on.optional && namesHost {
				query.Add(p.Name, on.host)
			}
			continue
		}
		values, isList := p.Example.([]any)
		if !isList {
			values = []any{p.Example}
		}
		for _, v := range values {
			text, isText := v.(string)
			if !isText {
				number, err := json.Marshal(v)
				must(t, err)
				text = string(number)
			}
			query.Add(p.Name, text)
		}
	}
	body = "the bytes of a file"
	if op.Example != nil {
		raw, err := json.Marshal(op.Example)
		must(t, err)
		body = string(raw)
	} else if len(op.Consumes) == 0 || op.Consumes[0] == "application/json" {
		body = ""
	}
	soon := strconv.FormatInt(time.Now().Add(time.Hour).UnixMilli(), 10)
	const agent, host, otherHost = "a81bc81b-dead-4e5d-abff-90865d1e13b1", "3f2b8c1d-5a64-4e0f-9b7a-2d1c6e8f4a53", "b7e2d940-1c5f-4a38-8d06-95f3a2c7e61b"
	ids := strings.NewReplacer(agent, on.agent, host, on.host, otherHost, on.other, "1798790400000", soon)
	target = pathOf(t, route, s.here.id, s.here.objects) + "?" + ids.Replace(query.Encode())
	return target, ids.Replace(body)
}
