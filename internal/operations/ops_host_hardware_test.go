package operations

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/hardwareid"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	uuidA = "4c4c4544-0051-3510-8051-b4c04f4a4d32"
	uuidB = "11112222-3333-4444-5555-666677778888"
)

func (f *fixture) enrollOn(t *testing.T, agentID, machineID, uuid string, approval storage.HostApprovalStatus) *storage.Host {
	t.Helper()
	ctx := context.Background()
	if err := UpsertEnrolledHost(ctx, f.db, &enrollment.RedeemResult{AgentID: agentID, ProjectID: "A", Outcome: "success"},
		&v2pb.EnrollRequest{MachineId: machineID, Hostname: agentID, Hardware: &v2pb.MachineHardware{Uuid: uuid}}, approval); err != nil {
		t.Fatal(err)
	}
	h, err := f.db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (f *fixture) lastSeen(t *testing.T, h *storage.Host, ago time.Duration) {
	t.Helper()
	if _, err := f.db.ExecContext(context.Background(), `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, time.Now().Add(-ago).UTC(), h.ID); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) view(t *testing.T, role string, h *storage.Host) *HostView {
	t.Helper()
	v, err := f.svc.GetHost.Do(context.Background(), f.callers[role], &GetHostRequest{HostTarget: HostTarget{Project: "A", HostID: h.ID}})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A match is a hint for people: the host is approved or waits as it would
// without one, and its agent gets the same welcome.
func TestHardwareMatchChangesNothingForTheAgent(t *testing.T) {
	for _, approval := range []storage.HostApprovalStatus{storage.HostApprovalApproved, storage.HostApprovalPending} {
		t.Run(string(approval), func(t *testing.T) {
			f := newFixture(t)
			old := f.enrollOn(t, "old", "m-old", uuidA, storage.HostApprovalApproved)
			f.lastSeen(t, old, 2*time.Hour)
			same, other := f.enrollOn(t, "same", "m-same", uuidA, approval), f.enrollOn(t, "other", "m-other", uuidB, approval)
			if same.ConflictHostID != old.ID || other.ConflictHostID != "" {
				t.Fatalf("conflicts %q, %q; want %s and none", same.ConflictHostID, other.ConflictHostID, old.ID)
			}
			if same.ApprovalStatus != approval || other.ApprovalStatus != approval {
				t.Fatalf("approval %s, %s; want %s", same.ApprovalStatus, other.ApprovalStatus, approval)
			}
			welcome := func(agent string) *AgentLink {
				l, err := f.svc.AcceptAgentLink.Do(context.Background(), agentCaller(agent, "A"), &AcceptAgentLinkRequest{Project: "A", AgentID: agent})
				if err != nil {
					t.Fatal(err)
				}
				return l
			}
			if a, b := welcome("same"), welcome("other"); !reflect.DeepEqual(a.Welcome, b.Welcome) {
				t.Fatalf("welcome with a match %v, without %v", a.Welcome, b.Welcome)
			}
			if got, err := f.db.Hosts().GetByID(context.Background(), old.ID); err != nil || got.AgentID != "old" || got.ApprovalStatus != storage.HostApprovalApproved {
				t.Fatalf("matched host = %+v, %v", got, err)
			}
		})
	}
}

// Whoever looks sees no hint once the old host is back.
func TestHardwareHintGoesWhenBothAreOnline(t *testing.T) {
	for _, approval := range []storage.HostApprovalStatus{storage.HostApprovalApproved, storage.HostApprovalPending} {
		f := newFixture(t)
		old := f.enrollOn(t, "old", "m-old", uuidA, storage.HostApprovalApproved)
		f.lastSeen(t, old, 2*time.Hour)
		h := f.enrollOn(t, "new", "m-new", uuidA, approval)
		hint := func() string {
			rows, err := f.svc.ListPendingHosts.Do(context.Background(), f.callers["admin"], &ProjectRequest{Project: "A"})
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range rows.Hosts {
				if r.ID == h.ID {
					return r.ConflictHostID
				}
			}
			return f.view(t, "admin", h).Row.ConflictHostID
		}
		if got := hint(); got != old.ID {
			t.Fatalf("%s: hint %q, want %s", approval, got, old.ID)
		}
		f.lastSeen(t, old, 0)
		if got := hint(); got != "" {
			t.Fatalf("%s: hint %q while both are online", approval, got)
		}
	}
}

func TestWhoSeesWhatTellsTheMachine(t *testing.T) {
	f := newFixture(t)
	h := f.enrollOn(t, "a", "m-a", uuidA, storage.HostApprovalApproved)
	clone := f.enrollOn(t, "b", "", uuidB, storage.HostApprovalApproved)
	if _, err := f.db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: "A", AgentID: "b", MachineID: "m-a", Fingerprint: clone.Fingerprint, SeenAt: time.Now(),
		Hardware: hardwareid.Values{UUID: uuidB},
	}); err != nil {
		t.Fatal(err)
	}
	f.callers["secrets"] = f.roleCaller(t, "secrets", authz.HostsRead, authz.InventoryRead, authz.InventorySecrets)
	f.callers["no-secrets"] = f.roleCaller(t, "no-secrets", authz.HostsRead, authz.InventoryRead)
	masked := *f.callers["secrets"]
	masked.MaskInventoryValues = true
	f.callers["masked"] = &masked
	for role, sees := range map[string]bool{"secrets": true, "no-secrets": false, "masked": false} {
		want := HostMachineView{Hidden: true}
		found := 0
		if sees {
			want, found = HostMachineView{HardwareID: uuidA}, 1
		}
		if got := *f.view(t, role, h).Machine; got != want {
			t.Errorf("%s sees %+v, want %+v", role, got, want)
		}
		if v := f.view(t, role, clone); !v.Machine.Clone || v.Row.ConflictHostID != "" {
			t.Errorf("%s: a clone is %+v, conflict %q", role, v.Machine, v.Row.ConflictHostID)
		}
		page, err := f.svc.ListHosts.Do(context.Background(), f.callers[role], &ListHostsRequest{Project: "A", Query: uuidA[:13]})
		if err != nil || len(page.Hosts) != found {
			t.Errorf("%s finds %d hosts by hardware id, want %d (%v)", role, len(page.Hosts), found, err)
		}
		for _, v := range page.Hosts {
			if v.Machine != nil {
				t.Errorf("the list has the machine: %+v", v.Machine)
			}
		}
	}
	if got := f.view(t, "secrets", f.hostA).Machine.Missing; got != "not_reported" {
		t.Errorf("an old agent: missing %q", got)
	}
}

// What the page of a host says when nothing tells its machine: only an agent
// that reports no hardware at all is too old.
func TestWhyNothingTellsTheMachine(t *testing.T) {
	for name, c := range map[string]struct {
		reported *v2pb.MachineHardware
		want     string
	}{
		"old agent":              {nil, ""},
		"values that no one set": {&v2pb.MachineHardware{Uuid: "00000000-0000-0000-0000-000000000000", Serial: "Default string"}, "none"},
		"the serial of a VM":     {&v2pb.MachineHardware{Serial: "ec2-1234", Virtual: true}, "none"},
		"the agent's own reason": {&v2pb.MachineHardware{Missing: "container"}, "container"},
		"an ID":                  {&v2pb.MachineHardware{Uuid: uuidA}, ""},
	} {
		if _, got := reportedHardware(c.reported); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
