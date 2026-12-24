package access

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/hardwareid"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// A restored server asks for the second factor as before, and knows a machine
// again by its hardware.
func TestRestoredServerKnowsPeopleAndMachines(t *testing.T) {
	open := func(cfg *config.Options) *storage.DB {
		db, err := storage.Open(cfg.DBPath())
		must(t, err)
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	kek := strings.Repeat("ab", 32)
	was, is := &config.Options{DataDir: t.TempDir(), CAKEK: kek}, &config.Options{DataDir: t.TempDir(), CAKEK: kek}
	u := newFactorUserOn(t, newAccessServerOn(t, open(was), was.DataDir, &config.Options{}))
	u.turnOn()
	on := func(agent string, at time.Time) *storage.Host {
		h, err := u.db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
			ProjectID: u.here.id, MachineID: agent, Fingerprint: agent, Hostname: agent, OS: "linux", AgentID: agent,
			SeenAt: at, InitialApproval: storage.HostApprovalApproved,
			Hardware: hardwareid.Values{UUID: "11112222-3333-4444-5555-666677778888"},
		})
		must(t, err)
		return h
	}
	before := on("before", time.Now().Add(-24*time.Hour))

	var file bytes.Buffer
	_, err := backup.Create(t.Context(), was, backup.CreateOptions{Password: "correct horse"}, &file)
	must(t, err)
	_, err = backup.Restore(t.Context(), is, backup.RestoreOptions{Password: func() (string, error) { return "correct horse", nil }}, &file)
	must(t, err)
	u.db = open(is)
	u.run(t, is.DataDir, &config.Options{})

	if a := u.login(""); a.SessionToken != "" || a.Status != http.StatusUnauthorized {
		t.Errorf("without a code: %v", a)
	}
	for _, code := range []string{u.code(0), u.recovery[0]} {
		if a := u.login(code); a.Status != http.StatusOK || a.SessionToken == "" {
			t.Errorf("with a code: %v", a)
		}
	}
	if again := on("again", time.Now()); again.ConflictHostID != before.ID {
		t.Errorf("the machine installed again is marked with %q, want %q", again.ConflictHostID, before.ID)
	}
}
