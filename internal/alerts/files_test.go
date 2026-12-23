package alerts

import (
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// scanned stores what a scan of the host's files found, and evaluates it.
func (w *world) scanned(closed map[string]string, versions ...*storage.FileVersion) {
	w.Helper()
	for _, v := range versions {
		v.HostID, v.ProjectID, v.SeenAt, v.AfterAt = w.host.ID, w.host.ProjectID, w.now.Unix(), w.now.Unix()-3600
		v.State.Type = storage.FileTypeFile
	}
	w.must(w.db.FileIntegrity().Scan(w.Context(), w.host.ID, func(*storage.FileScanTx, *storage.HostSnapshot, []*storage.WatchedFile) (*storage.FileScan, error) {
		return &storage.FileScan{Head: w.snapshot(map[string]any{}, w.now.Unix()), Versions: versions, Close: closed}, nil
	}))
	w.recorded(storage.InventoryKindFileIntegrity)
	w.poll()
}

func openChange(path, severity string) *storage.FileVersion {
	return &storage.FileVersion{Path: path, Severity: severity, Change: storage.ChangeChanged, Review: storage.FileOpen, StateHash: "s"}
}

func TestChangedFiles(t *testing.T) {
	w := newWorld(t, 1)
	repo := w.db.FileIntegrity()
	w.scanned(nil, &storage.FileVersion{Path: "/etc/sudoers", Severity: "high", Review: storage.FileBaseline})
	w.want(w.titles())
	delivered := openChange("/etc/pam.d/su", "high")
	delivered.Review, delivered.Package = storage.FilePackage, "login"
	sudoers := openChange("/etc/sudoers", "critical")
	w.scanned(nil, sudoers, openChange("/etc/hosts", "medium"), delivered)
	w.want(w.titles(storage.AlertOpen), "Watched file changed: /etc/sudoers")
	if a := w.alerts()[0]; a.Severity != "critical" || !strings.HasPrefix(a.Detail, "It happened between ") {
		t.Errorf("alert = %+v", a)
	}
	// The same change is no news; the next one of the file is.
	w.scanned(nil)
	again := openChange("/etc/sudoers", "critical")
	w.scanned(map[string]string{sudoers.ID: storage.FileSuperseded}, again)
	if a := w.alerts(storage.AlertOpen); len(a) != 1 || a[0].Count != 2 {
		t.Errorf("alerts = %+v", a)
	}
	// Accepting it ends the alert without waiting for a scan.
	if _, err := repo.Accept(w.Context(), w.host.ProjectID, w.host.ID, []string{again.ID}, storage.FileReview{By: "ann", At: w.now}); err != nil {
		t.Fatal(err)
	}
	w.poll()
	w.want(w.titles(storage.AlertOpen))

	// Many at once are one alert, until the last of them is reviewed.
	var many []*storage.FileVersion
	closed := map[string]string{}
	for i := range 11 {
		many = append(many, openChange(fmt.Sprintf("/etc/pam.d/%02d", i), "high"))
	}
	w.scanned(nil, many...)
	w.want(w.titles(storage.AlertOpen), "11 watched files changed")
	if a := w.alerts(storage.AlertOpen)[0]; a.Detail != "/etc/pam.d/00, /etc/pam.d/01, /etc/pam.d/02 and 8 more." {
		t.Errorf("detail = %q", a.Detail)
	}
	rule := w.rule(storage.AlertFileChanged)
	if p, err := PreviewRule(w.Context(), w.db, *rule, w.now, 0); err != nil || p.Found != 11 || p.Hosts != 1 || len(p.Examples) != 11 {
		t.Errorf("preview = %+v, %v", p, err)
	}
	for _, v := range many[1:] {
		closed[v.ID] = storage.FileUndone
	}
	w.scanned(closed)
	w.want(w.titles(storage.AlertOpen), "11 watched files changed")
	w.scanned(map[string]string{many[0].ID: storage.FileUndone})
	w.want(w.titles(storage.AlertOpen))
}
