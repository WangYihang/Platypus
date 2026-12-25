package inventory

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A server that stops gives up its collections, which is no failure of the
// hosts; one that takes too long is.
func TestCollectOnConnect_GivenUpIsNoFailure(t *testing.T) {
	db, host := newInventoryTestDB(t)
	setAgent(t, db, host, "agent-slow")
	const kind = storage.InventoryKindSSHAudit
	var asked func()
	svc := fakePluginAgent(t, "agent-slow", func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		asked()
		<-t.Context().Done()
		return nil
	})
	host.AgentID = "agent-slow"
	stopping, stop := context.WithCancel(t.Context())
	defer stop()
	late, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	for _, c := range []struct {
		ctx   context.Context
		asked func()
		want  bool
	}{{stopping, stop, false}, {late, func() {}, true}} {
		asked = c.asked
		if err := Refresh(c.ctx, svc, db, host, kind, storage.InventoryTriggerConnect); err == nil {
			t.Fatal("no error")
		}
		st, err := db.InventoryStatuses().ListByHost(t.Context(), host.ID)
		if err != nil || (st[kind] != nil) != c.want {
			t.Errorf("stored: %+v, %v; want a failure: %v", st[kind], err, c.want)
		}
	}
}
