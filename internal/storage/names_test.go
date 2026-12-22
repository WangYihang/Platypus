package storage_test

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestNamesOfUsersAndAgents(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	alice := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "names", "Names", alice)
	h := seedHost(t, db, p.ID, "m1")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = 'agent-1' WHERE id = ?`, h.ID); err != nil {
		t.Fatal(err)
	}

	users, err := db.Users().Names(ctx, []string{alice.ID, "deleted"})
	if err != nil || len(users) != 1 || users[alice.ID] != "alice" {
		t.Errorf("users = %v, %v", users, err)
	}
	hosts, err := db.Hosts().NamesByAgent(ctx, []string{"agent-1", "gone"})
	if err != nil || len(hosts) != 1 || hosts[storage.AgentKey(p.ID, "agent-1")] != h.Hostname {
		t.Errorf("agents = %v, %v", hosts, err)
	}
	if none, err := db.Users().Names(ctx, nil); err != nil || len(none) != 0 {
		t.Errorf("no ids = %v, %v", none, err)
	}
}
