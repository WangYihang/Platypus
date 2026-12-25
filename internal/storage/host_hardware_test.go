package storage_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hardwareid"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	uuidA = "4c4c4544-0051-3510-8051-b4c04f4a4d32"
	uuidB = "11112222-3333-4444-5555-666677778888"
	// swappedA is uuidA as firmware with the other byte order gives it.
	swappedA = "44454c4c-5100-1035-8051-b4c04f4a4d32"
)

// agents lets agents report, at hours after a start.
type agents struct {
	*conflictFixture
	*testing.T
	start time.Time
}

func newAgents(t *testing.T) *agents {
	return &agents{newConflictFixture(t), t, time.Now().UTC().Add(-100 * time.Hour).Truncate(time.Second)}
}

func (a *agents) at(hours float64) time.Time {
	return a.start.Add(time.Duration(hours * float64(time.Hour)))
}

func (a *agents) reports(agent, machineID string, hours float64, hw hardwareid.Values) *storage.Host {
	a.Helper()
	h, err := a.db.Hosts().Upsert(a.ctx, &storage.HostIdentity{
		ProjectID: a.proj.ID, AgentID: agent, MachineID: machineID, Fingerprint: "fp-" + agent, Hostname: agent,
		SeenAt: a.at(hours), InitialApproval: storage.HostApprovalApproved, Hardware: hw,
	})
	if err != nil {
		a.Fatalf("%s reports: %v", agent, err)
	}
	return h
}

func (a *agents) marked(h *storage.Host, by *storage.Host, field string) {
	a.Helper()
	id := ""
	if by != nil {
		id = by.ID
	}
	if h.ConflictHostID != id || h.ConflictField != field || h.ApprovalStatus != storage.HostApprovalApproved {
		a.Fatalf("%s: conflict %q/%q, %s; want %q/%q, approved", h.Hostname, h.ConflictHostID, h.ConflictField, h.ApprovalStatus, id, field)
	}
}

func TestHardwareMarksAHostInstalledAgain(t *testing.T) {
	dell := func(serial string) hardwareid.Values {
		return hardwareid.Values{Serial: serial, Model: "PowerEdge R640"}
	}
	for name, c := range map[string]struct {
		old, now  hardwareid.Values
		oldAgain  float64 // when the old agent is seen again
		wantField string
	}{
		"same id":                    {hardwareid.Values{UUID: uuidA}, hardwareid.Values{UUID: uuidA}, 0, storage.ConflictFieldHardwareID},
		"other byte order":           {hardwareid.Values{UUID: uuidA}, hardwareid.Values{UUID: swappedA}, 0, storage.ConflictFieldHardwareID},
		"serial number":              {dell("2Q55JM2"), dell("2Q55JM2"), 0, storage.ConflictFieldSerial},
		"serial number, id once":     {hardwareid.Values{UUID: uuidA, Serial: "S1", Model: "M"}, hardwareid.Values{Serial: "S1", Model: "M"}, 0, storage.ConflictFieldSerial},
		"other id":                   {hardwareid.Values{UUID: uuidA}, hardwareid.Values{UUID: uuidB}, 0, ""},
		"other id, same serial":      {hardwareid.Values{UUID: uuidA, Serial: "S1", Model: "M"}, hardwareid.Values{UUID: uuidB, Serial: "S1", Model: "M"}, 0, ""},
		"no values":                  {hardwareid.Values{}, hardwareid.Values{}, 0, ""},
		"the old agent goes on":      {hardwareid.Values{UUID: uuidA}, hardwareid.Values{UUID: uuidA}, 12, ""},
		"the old agent stopped late": {hardwareid.Values{UUID: uuidA}, hardwareid.Values{UUID: uuidA}, 10.5, storage.ConflictFieldHardwareID},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgents(t)
			old := a.reports("old", "m-old", 1, c.old)
			if c.oldAgain > 0 {
				a.reports("new", "m-new", 10, c.now)
				a.reports("old", "m-old", c.oldAgain, c.old)
			}
			h := a.reports("new", "m-new", 13, c.now)
			if c.wantField == "" {
				old = nil
			}
			if c.oldAgain == 0 {
				h = a.reports("new", "m-new", 14, c.now) // the mark stays
			}
			a.marked(h, old, c.wantField)
		})
	}
}

func TestHardwareOfHostsThatDoNotCount(t *testing.T) {
	hw := hardwareid.Values{UUID: uuidA}
	a := newAgents(t)
	old := a.reports("old", "m-old", 1, hw)
	// Removed: no certificate is left to come back with.
	if err := a.db.Hosts().Archive(a.ctx, old.ID, a.admin.ID, "", a.at(2)); err != nil {
		t.Fatal(err)
	}
	a.marked(a.reports("new", "m-new", 3, hw), nil, "")
	// Rejected: its values go.
	if err := a.db.Hosts().Reject(a.ctx, old.ID, a.admin.ID, "", a.at(4)); err != nil {
		t.Fatal(err)
	}
	if h, err := a.db.Hosts().GetByID(a.ctx, old.ID); err != nil || h.Hardware != (hardwareid.Values{}) {
		t.Fatalf("hardware of a rejected host = %+v, %v", h.Hardware, err)
	}
}

func TestKeptBothAsksNoMore(t *testing.T) {
	hw := hardwareid.Values{UUID: uuidA}
	a := newAgents(t)
	old := a.reports("old", "m-old", 1, hw)
	h := a.reports("new", "m-new", 3, hw)
	a.marked(h, old, storage.ConflictFieldHardwareID)
	if err := a.db.Hosts().Approve(a.ctx, h.ID, a.admin.ID, "", a.at(4)); err != nil {
		t.Fatal(err)
	}
	h = a.reports("new", "m-new", 5, hw)
	a.marked(h, nil, "")
	if h.ConflictKeptHostID != old.ID || h.MachineIDHolder() != "" {
		t.Fatalf("kept %q, machine id of %q", h.ConflictKeptHostID, h.MachineIDHolder())
	}
}

// An agent that asks for its machine id later: the hardware says whether the host
// with that id is this one or only what it was cloned from.
func TestHardwareDecidesOverTheMachineID(t *testing.T) {
	for name, c := range map[string]struct {
		hw         hardwareid.Values
		field      string
		wantHolder bool
	}{
		"another machine":  {hardwareid.Values{UUID: uuidB}, "", true},
		"the same machine": {hardwareid.Values{UUID: uuidA}, storage.ConflictFieldMachineID, true},
		"not known":        {hardwareid.Values{}, storage.ConflictFieldMachineID, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgents(t)
			old := a.reports("old", "m-old", 1, hardwareid.Values{UUID: uuidA})
			a.reports("new", "", 3, hardwareid.Values{})
			h := a.reports("new", "m-old", 4, c.hw)
			want := old
			if c.field == "" {
				want = nil
			}
			a.marked(h, want, c.field)
			if h.MachineIDHolder() != old.ID {
				t.Fatalf("machine id of %q, want %s", h.MachineIDHolder(), old.ID)
			}
		})
	}
	t.Run("a third host", func(t *testing.T) {
		a := newAgents(t)
		a.reports("original", "m-old", 1, hardwareid.Values{UUID: uuidA})
		same := a.reports("same", "m-same", 1, hardwareid.Values{UUID: uuidB})
		a.reports("new", "", 3, hardwareid.Values{})
		a.marked(a.reports("new", "m-old", 4, hardwareid.Values{UUID: uuidB}), same, storage.ConflictFieldHardwareID)
	})
}

func TestReplaceAsksForTheHardwareAgain(t *testing.T) {
	hw := hardwareid.Values{UUID: uuidA}
	a := newAgents(t)
	old := a.reports("old", "m-old", 1, hw)
	h := a.reports("new", "m-new", 3, hw)
	replace := func() error {
		_, err := a.db.Hosts().ReplaceWithConflicting(a.ctx, storage.HostReplace{
			ConflictingID: h.ID, TargetID: old.ID, ByUser: a.admin.ID, At: a.at(20), OnlineSince: a.at(19),
		})
		return err
	}
	a.reports("old", "m-old", 9, hw)
	if err := replace(); !errors.Is(err, storage.ErrReplacedOnline) {
		t.Fatalf("replace a host that was online meanwhile: %v", err)
	}
	if _, err := a.db.ExecContext(a.ctx, `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, a.at(1), old.ID); err != nil {
		t.Fatal(err)
	}
	if err := replace(); err != nil {
		t.Fatal(err)
	}
	if got, err := a.db.Hosts().GetByAgentID(a.ctx, "new"); err != nil || got.ID != old.ID || got.Hardware != hw {
		t.Fatalf("replaced host = %+v, %v", got, err)
	}
}

func TestAnotherMachineIsAChange(t *testing.T) {
	a := newAgents(t)
	changes := func() []*storage.InventoryChange {
		t.Helper()
		list, _, err := a.db.InventoryChanges().List(a.ctx, storage.AllHosts(), storage.InventoryChangeFilter{ProjectID: a.proj.ID, Items: []string{storage.ChangeItemMachine}})
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	a.reports("vm", "m", 1, hardwareid.Values{})
	a.reports("vm", "m", 2, hardwareid.Values{UUID: uuidA, Model: "KVM"}) // after an update of the agent
	a.reports("vm", "m", 3, hardwareid.Values{UUID: swappedA, Model: "KVM"})
	h := a.reports("vm", "m", 4, hardwareid.Values{}) // no permission now
	if got := changes(); len(got) != 0 || h.Hardware.UUID == "" {
		t.Fatalf("changes = %+v, hardware %+v", got, h.Hardware)
	}
	h = a.reports("vm", "m", 5, hardwareid.Values{UUID: uuidB, Model: "KVM"})
	got := changes()
	if len(got) != 1 || h.Hardware.UUID != uuidB || got[0].AfterAt != a.at(4).Unix() || got[0].SeenAt != a.at(5).Unix() {
		t.Fatalf("changes = %+v, hardware %+v", got, h.Hardware)
	}
	want := []storage.ChangeDetail{{Field: "hardware_id", Before: swappedA, After: uuidB, Private: true}}
	if !slices.Equal(got[0].Details, want) {
		t.Fatalf("details = %+v, want %+v", got[0].Details, want)
	}
	// Two copies of the agent that take turns.
	a.reports("vm", "m", 6, hardwareid.Values{UUID: uuidA, Model: "KVM"})
	a.reports("vm", "m", 7, hardwareid.Values{UUID: uuidB, Model: "KVM"})
	if got := changes(); len(got) != 1 {
		t.Fatalf("%d changes in a day", len(got))
	}
	a.reports("vm", "m", 40, hardwareid.Values{UUID: uuidA, Model: "KVM"})
	if got := changes(); len(got) != 2 {
		t.Fatalf("%d changes after a day, want 2", len(got))
	}
}

func TestMachinesAreCounted(t *testing.T) {
	a := newAgents(t) // the victim is a host without values
	online := a.at(50)
	for i, h := range []struct {
		hours float64
		hw    hardwareid.Values
	}{
		{1, hardwareid.Values{UUID: uuidA}}, {2, hardwareid.Values{UUID: swappedA}}, {60, hardwareid.Values{UUID: uuidA}}, // one machine
		{60, hardwareid.Values{UUID: uuidB}}, {60, hardwareid.Values{UUID: uuidB}}, // online together: copies
		{1, hardwareid.Values{Serial: "Sn-7", Model: "M"}},
	} {
		n := strconv.Itoa(i)
		a.reports("host"+n, "m"+n, h.hours, h.hw)
	}
	if _, err := a.db.Hosts().Upsert(a.ctx, &storage.HostIdentity{
		ProjectID: a.proj.ID, AgentID: "box", MachineID: "box", Fingerprint: "box", Hostname: "box", SeenAt: a.at(1),
		InitialApproval: storage.HostApprovalApproved, MachineType: "container",
	}); err != nil {
		t.Fatal(err)
	}
	facets, err := a.db.Hosts().Facets(a.ctx, storage.AllHosts(), a.proj.ID, online)
	if err != nil || facets.Machines != 5 || facets.SharedMachine != 3 {
		t.Fatalf("machines %d, sharing %d, %v; want 5 and 3", facets.Machines, facets.SharedMachine, err)
	}
	names := func(o storage.HostListOpts) []string {
		t.Helper()
		o.ProjectIDs, o.OnlineAfter = []string{a.proj.ID}, online
		page, err := a.db.Hosts().ListPage(a.ctx, storage.AllHosts(), o)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range page.Hosts {
			out = append(out, h.Hostname)
		}
		return out
	}
	allowed := []string{a.proj.ID}
	for what, c := range map[string]struct{ got, want []string }{
		"sharing":              {names(storage.HostListOpts{SharedMachine: true}), []string{"host0", "host1", "host2"}},
		"serial number":        {names(storage.HostListOpts{Query: "sn-7", HardwareIn: allowed}), []string{"host5"}},
		"hardware id":          {names(storage.HostListOpts{Query: "11112222-3333", HardwareIn: allowed}), []string{"host3", "host4"}},
		"without the right to": {names(storage.HostListOpts{Query: "sn-7"}), nil},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: %v, want %v", what, c.got, c.want)
		}
	}
}
