package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hardwareid"
	"github.com/WangYihang/Platypus/internal/storage"
)

func (w *world) runsOn(uuid string) {
	w.Helper()
	w.now = w.now.Add(25 * time.Hour)
	_, err := w.db.Hosts().Upsert(w.Context(), &storage.HostIdentity{
		ProjectID: w.host.ProjectID, AgentID: w.host.AgentID, MachineID: w.host.MachineID, Fingerprint: w.host.Fingerprint,
		SeenAt: w.now, Hardware: hardwareid.Values{UUID: uuid},
	})
	w.must(err)
	w.poll()
}

func TestMachineChanged(t *testing.T) {
	const a, b = "4c4c4544-0051-3510-8051-b4c04f4a4d32", "11112222-3333-4444-5555-666677778888"
	w := newWorld(t, 1)
	w.runsOn(a)
	w.runsOn(b) // the rule is off
	w.want(w.titles())
	w.enable(storage.AlertMachineChanged, true)
	w.runsOn(b)
	w.want(w.titles())
	w.runsOn(a)
	w.want(w.titles(storage.AlertOpen), "Runs on a different machine")
	if d := w.alerts()[0].Detail; strings.Contains(d, a[:8]) || strings.Contains(d, b[:8]) || !strings.HasPrefix(d, "Its hardware changed between ") {
		t.Fatalf("detail = %q", d)
	}
	p, err := PreviewRule(w.Context(), w.db, *w.rule(storage.AlertMachineChanged), w.now, 0)
	w.must(err)
	if p.Found != 2 || p.Hosts != 1 || p.Examples[0].Title != "Runs on a different machine" {
		t.Fatalf("preview = %+v", p)
	}
}
