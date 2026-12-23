package inventory

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What the collector says about its logs is kept in the state of the host,
// which has a size.
func TestCollectAuthEvents_StateHasASize(t *testing.T) {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-logins"
	long := strings.Repeat("x", 20_000)
	pages := 0
	svc := fakePluginAgent(t, host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		pages++
		statuses := make([]item, 300)
		for i := range statuses {
			statuses[i] = item{"source": "journal", "path": fmt.Sprintf("/%d/%d", pages, i), "available": true, "reason": long[:1000]}
		}
		cursor := fmt.Sprint(pages)
		if pages%6 == 0 {
			cursor = long
		}
		return pluginResp(item{"events": []item{}, "errors": []string{}, "sources_status": statuses, "next_cursor": cursor})
	})
	limits := defaultAuthLimits
	limits.pages = 4
	for range 4 {
		if _, err := collectAuthEvents(t.Context(), svc, db, host, limits, time.Unix(1_800_000_000, 0)); err != nil && !strings.Contains(err.Error(), "too long") {
			t.Fatal(err)
		}
	}
	states, err := db.AuthEvents().Sources(t.Context(), host.ID)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range states {
		if len(s.Statuses) > authMaxStatuses {
			t.Errorf("%s: %d statuses", name, len(s.Statuses))
		}
		for _, g := range s.Gaps {
			if len(g.Cursor) > authMaxCursor || len(g.OthersCursor) > authMaxCursor || len(g.Statuses) > authMaxStatuses ||
				len(g.Reason) > 2*hostaudit.MaxEvidenceLine {
				t.Errorf("%s: cursors %d and %d, %d statuses, reason %d", name, len(g.Cursor), len(g.OthersCursor), len(g.Statuses), len(g.Reason))
			}
		}
		if raw, _ := json.Marshal(s); len(raw) > 4<<20 {
			t.Errorf("%s: %d bytes", name, len(raw))
		}
	}
	if len(states[storage.AuthSourceLog].Gaps) == 0 {
		t.Error("no gap to go on with")
	}
}
