package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// An agent reporting the machine id of a host bound to another agent
// shows up in the approval queue marked as conflicting with that host;
// POST .../replace lets it take the host over (admins only).
func TestHostsReplaceRoute(t *testing.T) {
	e := setupHostAuthzEnv(t)
	ctx := context.Background()
	db := e.fixture.DB
	pid := e.fixture.ProjectID
	victim, err := db.Hosts().GetByID(ctx, e.hostID)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: pid, MachineID: victim.MachineID, Fingerprint: victim.Fingerprint, Hostname: "newcomer",
		SeenAt: time.Now().UTC(), AgentID: "hz-reinstalled", InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatal(err)
	}

	status, body := e.call(t, "viewer", "GET", "/api/v1/projects/"+pid+"/hosts/pending", "")
	if status != 200 {
		t.Fatalf("pending: %d %s", status, body)
	}
	var list struct {
		Hosts []hostResponse `json:"hosts"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, h := range list.Hosts {
		found = found || (h.ID == pending.ID && h.ConflictHostID == victim.ID && h.ConflictField == storage.ConflictFieldMachineID)
	}
	if !found {
		t.Fatalf("pending queue lacks the conflicting host: %s", body)
	}

	replace := "/api/v1/projects/" + pid + "/hosts/" + pending.ID + "/replace"
	e.check(t, []routeCase{
		{role: "operator", method: "POST", path: replace, body: `{"replace_host_id":"` + victim.ID + `"}`, status: 403, want: deniedProjectRole},
		{role: "admin", method: "POST", path: replace, body: `{"replace_host_id":"` + e.otherHost + `"}`, status: 404, want: `{"error":"host not found"}`},
		{role: "admin", method: "POST", path: "/api/v1/projects/" + pid + "/hosts/" + victim.ID + "/replace",
			body: `{"replace_host_id":"` + pending.ID + `"}`, status: 409},
	})
	status, body = e.call(t, "admin", "POST", replace, `{"replace_host_id":"`+victim.ID+`","reason":"reinstalled"}`)
	if status != 200 || !strings.Contains(body, `"status":"replaced"`) {
		t.Fatalf("replace: %d %s", status, body)
	}
	h, err := db.Hosts().GetByID(ctx, victim.ID)
	if err != nil || h.AgentID != "hz-reinstalled" || h.ApprovalStatus != storage.HostApprovalApproved {
		t.Fatalf("host after replace = %+v, %v", h, err)
	}
	if _, err := db.Hosts().GetByID(ctx, pending.ID); err == nil {
		t.Fatal("pending row still there")
	}
}
