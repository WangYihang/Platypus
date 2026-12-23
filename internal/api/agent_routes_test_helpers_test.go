package api

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// agentRouteFixture has an admin, a project and a host with the given agent
// id, as RequireAgentInProject needs. fixture.URL("/fs/list?path=/tmp")
// returns the URL of a route of that agent.
type agentRouteFixture struct {
	DB        *storage.DB
	RBAC      *RBAC
	Token     string
	ProjectID string
	AgentID   string
	prefix    string
}

// newAgentRouteFixture wires the RBAC dependencies and seeds the
// minimum DB rows. It does NOT register the agent in the link service —
// callers do that separately because the test helpers in each file
// build paired link.Sessions on the way in.
func newAgentRouteFixture(t *testing.T, agentID string) *agentRouteFixture {
	t.Helper()

	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	cache := optoken.NewCache(64, 30*time.Second)
	verifier := NewTokenVerifier(db, cache)

	admin := seedUserForAPITest(t, db, "agent-route-admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "agent-route-prod", admin)

	if _, err := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID:   proj.ID,
		MachineID:   "m-" + agentID,
		Fingerprint: "fp-" + agentID,
		Hostname:    "host-" + agentID,
		OS:          "linux",
		SeenAt:      time.Now().UTC(),
		AgentID:     agentID,
	}); err != nil {
		t.Fatalf("seed host: %v", err)
	}

	tok := mintSessionForTest(t, db, admin)

	return &agentRouteFixture{
		DB:        db,
		RBAC:      NewRBAC(db, verifier),
		Token:     tok,
		ProjectID: proj.ID,
		AgentID:   agentID,
		prefix:    "/api/v1/projects/" + proj.ID + "/agents/" + agentID,
	}
}

// HostID is the id of the host row seeded for the fixture's agent.
func (f *agentRouteFixture) HostID(t *testing.T) string {
	t.Helper()
	h, err := f.DB.Hosts().GetByAgentID(context.Background(), f.AgentID)
	if err != nil {
		t.Fatalf("host of %s: %v", f.AgentID, err)
	}
	return h.ID
}

// URL composes a path under the fixture's project-scoped agent prefix.
// suffix should start with a "/", e.g. "/fs/list?path=/tmp".
func (f *agentRouteFixture) URL(suffix string) string {
	return f.prefix + suffix
}
