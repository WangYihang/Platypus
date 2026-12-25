package storage_test

import (
	"maps"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// A bot that never ran takes the hosts as they are; then it has what it noted.
func TestBotPresence(t *testing.T) {
	db := storagetest.OpenDB(t)
	owner, err := storage.EnsureSystemUser(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.EnsureDefaultProject(t.Context(), db, owner); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0).UTC()
	ids := map[string]string{}
	for name, ago := range map[string]time.Duration{"seen": 0, "before": time.Hour, "away": time.Hour, "pending": 0} {
		approval := storage.HostApprovalApproved
		if name == "pending" {
			approval = storage.HostApprovalPending
		}
		h, err := db.Hosts().Upsert(t.Context(), &storage.HostIdentity{ProjectID: storage.DefaultProjectID, MachineID: name, Fingerprint: name, Hostname: name, AgentID: name, SeenAt: now.Add(-ago), InitialApproval: approval})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = h.ID
	}
	alerts := db.Alerts()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	want := func(want map[string]bool) {
		t.Helper()
		got, err := alerts.BotPresence(t.Context())
		must(err)
		if !maps.Equal(got, want) {
			t.Fatalf("got %v, want %v; hosts %v", got, want, ids)
		}
	}
	must(alerts.NoteHostChanges(t.Context(), []storage.HostChange{{ID: ids["before"], ProjectID: storage.DefaultProjectID, Online: true}}, now))
	want(map[string]bool{})
	must(alerts.StartBotPresence(t.Context(), now.Add(-time.Minute)))
	want(map[string]bool{ids["seen"]: true, ids["before"]: true, ids["away"]: false})
	// A host that was deleted meanwhile is no error.
	must(alerts.NoteBotPresence(t.Context(), map[string]bool{ids["seen"]: false, ids["pending"]: true, "deleted": true}, []string{ids["away"]}))
	want(map[string]bool{ids["seen"]: false, ids["before"]: true, ids["pending"]: true})
}
