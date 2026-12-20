package api

import (
	"encoding/json"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestBuildConfigAuditRows_PersistsCoverage pins the auditors_json shape
// the UI reads: a "truncated" status and the per-auditor coverage block
// (snake_case, zero counters omitted, complete always present).
func TestBuildConfigAuditRows_PersistsCoverage(t *testing.T) {
	resp := &v2pb.ConfigAuditResponse{
		Auditors: []*v2pb.AuditorResult{
			{
				Id: "webapp.config", Category: "webapp", Status: "truncated", LeakCount: 2,
				Coverage: &v2pb.AuditCoverage{
					DerivedDirsFound: 3, DerivedDirsScanned: 2, DerivedDirsUnreadable: 1,
					RootsTotal: 5, RootsScanned: 5, DirsTruncated: 1, Segments: 4,
					Notes: []string{"derived app dirs by source: nginx=2 process=1"},
				},
			},
			{Id: "dotfiles.shell", Category: "dotfiles", Status: "ok"},
		},
	}
	audit, _ := operations.BuildConfigAuditRows("p", "h", resp)

	var rows []map[string]any
	if err := json.Unmarshal([]byte(audit.AuditorsJSON), &rows); err != nil {
		t.Fatalf("auditors_json: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("want 2 rows, got %d", len(rows))
	}
	web := rows[0]
	if web["status"] != "truncated" {
		t.Fatalf("status = %v", web["status"])
	}
	cov, ok := web["coverage"].(map[string]any)
	if !ok {
		t.Fatalf("coverage missing: %v", web)
	}
	for k, want := range map[string]float64{
		"derived_dirs_found": 3, "derived_dirs_scanned": 2, "derived_dirs_unreadable": 1,
		"roots_total": 5, "roots_scanned": 5, "dirs_truncated": 1, "segments": 4,
	} {
		if cov[k] != want {
			t.Errorf("coverage[%s] = %v, want %v", k, cov[k], want)
		}
	}
	if cov["complete"] != false {
		t.Errorf("complete = %v, want false", cov["complete"])
	}
	if _, present := cov["files_scanned"]; present {
		t.Errorf("zero counter files_scanned should be omitted")
	}
	if _, present := rows[1]["coverage"]; present {
		t.Errorf("auditor without coverage should omit the field")
	}
}
