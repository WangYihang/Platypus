package inventory

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The warnings of a collection have a size too, not only a number, and what
// was left out is named.
func TestWarningsHaveASize(t *testing.T) {
	g := &gathered{cover: &hostaudit.Coverage{}, limits: defaultGatherLimits, what: "items", seen: map[string]bool{}, dropped: map[string]int{}}
	const size = 500_000
	for i := range 12 {
		raw, err := json.Marshal(map[string]any{"item": "warning", "line": i, "message": strings.Repeat("m", size)})
		if err != nil {
			t.Fatal(err)
		}
		if err := g.addPage(&gatherPage{Items: []json.RawMessage{raw}}); err != nil {
			t.Fatal(err)
		}
	}
	g.sumUp(strings.Repeat("s", size))
	if n := len(g.cover.Warnings); n != maxWarningBytes/size {
		t.Errorf("%d warnings kept", n)
	}
	reasons := g.cover.IncompleteReasons
	if len(reasons) != 2 || len(reasons[0]) > 2*hostaudit.MaxEvidenceLine || reasons[1] != "4 warnings left out, over 4 MiB" {
		t.Errorf("reasons: %.600q", reasons)
	}
}

// Why a collection failed is one line, of bounded length.
func TestFailureTextIsOneShortLine(t *testing.T) {
	db, host := newInventoryTestDB(t)
	recordAttempt(db, host, storage.InventoryKindAutostart, storage.InventoryTriggerSchedule, errors.New("no\x1b[2J\n"+strings.Repeat("x", 100_000)), nil)
	st, err := db.InventoryStatuses().ListByHost(t.Context(), host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s := st[storage.InventoryKindAutostart].LastError; len(s) > 2*hostaudit.MaxEvidenceLine || strings.ContainsAny(s, "\x1b\n") || !strings.HasPrefix(s, "no") {
		t.Errorf("last error: %.600q", s)
	}
}

// A collection ends when it got far more than is kept.
func TestGatherEnds(t *testing.T) {
	_, host := newInventoryTestDB(t)
	host.AgentID = "agent-gather"
	pages := 0
	svc := fakePluginAgent(t, host.AgentID, func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		pages++
		return pluginResp(item{"next_cursor": fmt.Sprint(pages), "items": []item{{"item": "hologram", "page": pages, "text": strings.Repeat("x", 1000)}}})
	})
	limits := defaultGatherLimits
	limits.bytes = 10_000
	g := &gathered{cover: &hostaudit.Coverage{}, limits: limits, what: "items", add: func(string, json.RawMessage) error { return nil }}
	if err := g.gather(t.Context(), svc, host.AgentID, "x", "y", nil); err != nil {
		t.Fatal(err)
	}
	if pages < 10 || pages > 20 || len(g.cover.IncompleteReasons) != 1 || !strings.HasPrefix(g.cover.IncompleteReasons[0], "stopped at more than") {
		t.Errorf("%d pages, %q", pages, g.cover.IncompleteReasons)
	}
}

func TestSSHAuditAccountsHaveALimit(t *testing.T) {
	s := &sshCollectState{audit: &sshaudit.Audit{}, limits: defaultSSHAuditLimits, missing: map[string]bool{}}
	for i := range sshMaxAccounts + 10 {
		if err := s.addItem(json.RawMessage(fmt.Sprintf(`{"kind":"user","user":"u%d"}`, i))); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.audit.Accounts) != sshMaxAccounts || !s.audit.Incomplete || len(s.audit.IncompleteReasons) != 1 {
		t.Errorf("%d accounts, incomplete: %v %q", len(s.audit.Accounts), s.audit.Incomplete, s.audit.IncompleteReasons)
	}
}
