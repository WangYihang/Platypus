package docs

import (
	"encoding/json"
	"os"
	"testing"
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
	raw, err := os.ReadFile("swagger.json")
	if err != nil {
		t.Fatalf("read swagger.json: %v", err)
	}
	var spec swaggerSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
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
	props := loadSpec(t).Definitions["internal_api.activityItem"].Properties
	for _, f := range []string{"count", "first_at", "last_at"} {
		if _, ok := props[f]; !ok {
			t.Errorf("activityItem lacks %s", f)
		}
	}
}
