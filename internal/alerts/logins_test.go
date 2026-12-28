package alerts

import (
	"fmt"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A host that takes only keys has one line for each name without an account.
func TestFailedLogins_UnknownNames(t *testing.T) {
	w := newWorld(t, 1)
	w.enable(storage.AlertLoginFailures, true)
	w.logins()
	w.now = w.now.Add(time.Hour)
	var events []*storage.AuthEvent
	for i := range 60 {
		events = append(events, &storage.AuthEvent{
			EventKey: fmt.Sprint(i), Source: storage.AuthSourceJournal, Kind: storage.AuthKindInvalidUser,
			TsUs: w.now.Add(-time.Duration(i) * time.Second).UnixMicro(), User: fmt.Sprint("name", i), RemoteIP: "203.0.113.7", PID: int64(100 + i),
		})
	}
	if _, err := w.db.AuthEvents().Insert(w.Context(), w.host.ID, w.host.ProjectID, events, w.now.Unix()); err != nil {
		t.Fatal(err)
	}
	w.recorded(storage.InventoryKindAuthEvents)
	w.poll()
	w.want(w.titles(storage.AlertOpen), "60 failed logins within 10 minutes")
}
