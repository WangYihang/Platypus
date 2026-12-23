package docs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/swaggo/swag"
)

type swaggerSpec struct {
	Paths map[string]map[string]struct {
		Responses map[string]json.RawMessage `json:"responses"`
	} `json:"paths"`
	Definitions map[string]struct {
		Properties map[string]json.RawMessage `json:"properties"`
	} `json:"definitions"`
}

func loadSpec(t *testing.T) swaggerSpec {
	t.Helper()
	raw, err := swag.ReadDoc()
	if err != nil {
		t.Fatalf("read swagger.json: %v", err)
	}
	var spec swaggerSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		t.Fatalf("parse swagger.json: %v", err)
	}
	return spec
}

// The routes #411 found missing from the generated spec, with the
// responses that matter to clients. `task lint -- docs` checks the spec
// matches the annotations; this checks the annotations cover them.
func TestSwagger_DocumentsRoutes(t *testing.T) {
	spec := loadSpec(t)
	want := []struct {
		path, method string
		responses    []string
	}{
		{"/api/v1/projects/{pid}/agents/bulk/plugin_call", "post", []string{"200"}},
		{"/api/v1/projects/{pid}/agents/bulk/exec", "post", []string{"200", "202"}},
		{"/api/v1/projects/{pid}/agents/bulk/install_plugin", "post", []string{"200", "202", "409"}},
		{"/api/v1/projects/{pid}/agents/bulk/upgrade_plugin", "post", []string{"200", "202", "409"}},
		{"/api/v1/projects/{pid}/hosts/summary", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/hosts/filters", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/hosts/bulk/tags", "post", []string{"200"}},
		{"/api/v1/projects/{pid}/security-findings/summary", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/bulk_tasks", "get", []string{"200", "400"}},
		{"/api/v1/projects/{pid}/bulk_tasks/{id}", "get", []string{"200", "404"}},
		{"/api/v1/projects/{pid}/bulk_tasks/{id}/hosts", "get", []string{"200", "404"}},
		{"/api/v1/projects/{pid}/bulk_tasks/{id}/hosts/{seq}", "get", []string{"200", "404"}},
		{"/api/v1/projects/{pid}/bulk_tasks/{id}/cancel", "post", []string{"200", "404"}},
		{"/api/v1/projects/{pid}/bulk_tasks/{id}/retry", "post", []string{"202", "409"}},
		{"/api/v1/projects/{pid}/agents/{agent_id}/plugin_compat", "get", []string{"200"}},
		{"/api/v1/projects/{pid}/resumable-jobs", "post", []string{"201", "409"}},
		{"/api/v1/projects/{pid}/resumable-jobs", "get", []string{"200"}},
		{"/api/v1/projects/{pid}/resumable-jobs/{jid}", "get", []string{"200"}},
		{"/api/v1/projects/{pid}/resumable-jobs/{jid}/cancel", "post", []string{"200", "409"}},
		{"/api/v1/projects/{pid}/resumable-job-schedules", "post", []string{"201"}},
		{"/api/v1/projects/{pid}/resumable-job-schedules", "get", []string{"200"}},
		{"/api/v1/projects/{pid}/resumable-job-schedules/{sid}", "delete", []string{"204"}},
		{"/api/v1/projects/{pid}/agents/{agent_id}/plugins", "post", []string{"200", "409"}},
		{"/api/v1/projects/{pid}/agents/{agent_id}/plugins/install_marketplace", "post", []string{"200", "409"}},
		{"/api/v1/projects/{pid}/agents/{agent_id}/plugins/install_system", "post", []string{"200", "409"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/logs", "get", []string{"200"}},
		{"/api/v1/projects/{pid}/activities", "get", []string{"200"}},
		{"/api/v1/activities", "get", []string{"200"}},
		{"/api/v1/install/trust", "get", []string{"200"}},
	}
	for _, w := range want {
		op, ok := spec.Paths[w.path][w.method]
		if !ok {
			t.Errorf("%s %s missing from swagger.json", w.method, w.path)
			continue
		}
		for _, code := range w.responses {
			if _, ok := op.Responses[code]; !ok {
				t.Errorf("%s %s: no %s response", w.method, w.path, code)
			}
		}
	}
}

// Activity rows carry the coalescing fields (#427).
func TestSwagger_ActivityItemFields(t *testing.T) {
	props := loadSpec(t).Definitions["github_com_WangYihang_Platypus_internal_operations.ActivityView"].Properties
	for _, f := range []string{"count", "first_at", "last_at"} {
		if _, ok := props[f]; !ok {
			t.Errorf("ActivityView lacks %s", f)
		}
	}
}

// Host inventory endpoints and their fleet-wide search/export are
// documented, with the error responses clients branch on (#482). The
// policy routes are mounted at both project and host scope.
func TestSwagger_InventoryRoutes(t *testing.T) {
	spec := loadSpec(t)
	want := []struct {
		path, method string
		responses    []string
	}{
		{"/api/v1/projects/{pid}/hosts/{hid}/env", "get", []string{"200", "403", "404"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/env/refresh", "post", []string{"200", "403", "429"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/command-history", "get", []string{"200", "403", "404"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/command-history/refresh", "post", []string{"200", "403", "429"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/inventory/status", "get", []string{"200", "403", "404"}},
		{"/api/v1/projects/{pid}/inventory/policy", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/inventory/policy", "put", []string{"200", "400", "403"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/inventory/policy", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/inventory/policy", "put", []string{"200", "400", "403"}},
		{"/api/v1/projects/{pid}/inventory/env/search", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/inventory/env/export", "get", []string{"200", "400", "403", "429"}},
		{"/api/v1/projects/{pid}/inventory/command-history/search", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/inventory/command-history/export", "get", []string{"200", "400", "403", "429"}},
	}
	for _, w := range want {
		op, ok := spec.Paths[w.path][w.method]
		if !ok {
			t.Errorf("%s %s missing from swagger.json", w.method, w.path)
			continue
		}
		for _, code := range w.responses {
			if _, ok := op.Responses[code]; !ok {
				t.Errorf("%s %s: no %s response", w.method, w.path, code)
			}
		}
	}
}

// Host note and tag endpoints are documented (#487), and the host list
// with its tag filter (#503).
func TestSwagger_HostAnnotationRoutes(t *testing.T) {
	spec := loadSpec(t)
	want := []struct {
		path, method string
		responses    []string
	}{
		{"/api/v1/projects/{pid}/hosts/{hid}/annotations", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/note", "put", []string{"200", "400", "403"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/tags", "post", []string{"200", "400", "403"}},
		{"/api/v1/projects/{pid}/hosts/{hid}/tags", "delete", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/hosts/by-tag", "get", []string{"200", "403"}},
		{"/api/v1/projects/{pid}/hosts", "get", []string{"200", "304", "400", "403"}},
	}
	for _, w := range want {
		op, ok := spec.Paths[w.path][w.method]
		if !ok {
			t.Errorf("%s %s missing from swagger.json", w.method, w.path)
			continue
		}
		for _, code := range w.responses {
			if _, ok := op.Responses[code]; !ok {
				t.Errorf("%s %s: no %s response", w.method, w.path, code)
			}
		}
	}
}

// The inventory result schemas carry the redaction fields that tell a
// client how much a value was masked (#482).
func TestSwagger_InventoryRedactionFields(t *testing.T) {
	defs := loadSpec(t).Definitions
	for _, c := range []struct {
		def, field string
	}{
		{"github_com_WangYihang_Platypus_internal_operations.HostEnvironmentResult", "redaction"},
		{"github_com_WangYihang_Platypus_internal_operations.CommandHistoryResult", "redaction"},
		{"github_com_WangYihang_Platypus_internal_operations.EnvSearchResult", "redaction"},
		{"github_com_WangYihang_Platypus_internal_operations.HistorySearchResult", "redaction"},
		{"github_com_WangYihang_Platypus_internal_operations.InventoryPolicyView", "inherited"},
	} {
		if _, ok := defs[c.def].Properties[c.field]; !ok {
			t.Errorf("%s lacks %s", c.def, c.field)
		}
	}
}

// The host list's rows carry their tags (#503).
func TestSwagger_HostListTags(t *testing.T) {
	if _, ok := loadSpec(t).Definitions["internal_api.hostResponse"].Properties["tags"]; !ok {
		t.Error("hostResponse lacks tags")
	}
}

// Every error a client may get has the one shape, {error, code}, with
// the list of codes (#547).
func TestSwagger_ErrorsHaveOneShape(t *testing.T) {
	spec := loadSpec(t)
	const codes = "github_com_WangYihang_Platypus_internal_apierror.Code"
	if _, ok := spec.Definitions[codes]; !ok {
		t.Fatalf("no definition of %s", codes)
	}
	for path, methods := range spec.Paths {
		for method, op := range methods {
			for status, raw := range op.Responses {
				if status < "400" {
					continue
				}
				var r struct {
					Schema struct {
						Ref string `json:"$ref"`
					} `json:"schema"`
				}
				if err := json.Unmarshal(raw, &r); err != nil {
					t.Fatal(err)
				}
				props := spec.Definitions[strings.TrimPrefix(r.Schema.Ref, "#/definitions/")].Properties
				if props["error"] == nil || !strings.Contains(string(props["code"]), codes) {
					t.Errorf("%s %s: %s has no error and code: use errorJSON, or a type that embeds apierror.Body", method, path, status)
				}
			}
		}
	}
}
