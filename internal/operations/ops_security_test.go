package operations

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestMergePartialScan pins the merge behaviour: re-running a single
// check must not nuke findings for the other checks. Also tests the
// degenerate case of a partial scan with no prior (just returns the
// fresh result unchanged).
func TestMergePartialScan(t *testing.T) {
	prior := &storage.SecurityScan{
		ID: "old-scan", ProjectID: "p", HostID: "h",
		StartedAtUnix: 100,
		ChecksJSON: `[
            {"id":"ssh","category":"ssh","status":"ok","elapsed_ms":5,"finding_count":1},
            {"id":"kernel.version","category":"kernel","status":"ok","elapsed_ms":2,"finding_count":1}
        ]`,
	}
	priorFindings := []*storage.SecurityFinding{
		{
			ID: "old-f1", ScanID: "old-scan", HostID: "h", ProjectID: "p",
			FindingID: "ssh.permitrootlogin", CheckID: "ssh", Category: "ssh",
			Severity: "high", Title: "old ssh", Description: "x",
			ReferencesJSON: "[]",
		},
		{
			ID: "old-f2", ScanID: "old-scan", HostID: "h", ProjectID: "p",
			FindingID: "kernel.version.outdated", CheckID: "kernel.version", Category: "kernel",
			Severity: "high", Title: "old kernel", Description: "x",
			ReferencesJSON: "[]",
		},
	}
	freshScan := &storage.SecurityScan{
		ID: "new-scan", ProjectID: "p", HostID: "h",
		StartedAtUnix: 200,
		ChecksJSON: `[
            {"id":"ssh","category":"ssh","status":"ok","elapsed_ms":3,"finding_count":0}
        ]`,
	}
	// No fresh ssh findings — operator just fixed the box.
	freshFindings := []*storage.SecurityFinding{}
	respProto := &v2pb.SecurityScanResponse{
		Checks: []*v2pb.CheckResult{
			{Id: "ssh", Category: "ssh", Status: "ok"},
		},
	}

	scan, findings := mergePartialScan(freshScan, freshFindings, prior, priorFindings, respProto)

	// Targeted check (ssh) had its 1 prior finding dropped; non-targeted
	// (kernel.version) carried over. Total = 1.
	if len(findings) != 1 {
		t.Fatalf("merged findings count = %d; want 1 (kernel kept, ssh refreshed clean)", len(findings))
	}
	if findings[0].CheckID != "kernel.version" {
		t.Fatalf("wrong finding survived: %+v", findings[0])
	}
	// Carried finding must point at the new scan id, not the old one.
	if findings[0].ScanID != freshScan.ID {
		t.Fatalf("carried finding stuck on old scan_id %q (want %q)", findings[0].ScanID, freshScan.ID)
	}
	// And get a fresh row id so storage.Save's PK doesn't collide.
	if findings[0].ID == "old-f2" {
		t.Fatalf("carried finding kept old row id; PK collision incoming")
	}
	// Merged checks_json must contain BOTH ssh (fresh) and kernel.version (prior).
	if !strings.Contains(scan.ChecksJSON, "ssh") || !strings.Contains(scan.ChecksJSON, "kernel.version") {
		t.Fatalf("merged checks_json missing entries: %s", scan.ChecksJSON)
	}
}

func TestMergePartialScan_NoPrior(t *testing.T) {
	freshScan := &storage.SecurityScan{ID: "new", ProjectID: "p", HostID: "h"}
	freshFindings := []*storage.SecurityFinding{
		{ID: "f1", ScanID: "new", FindingID: "ssh.x", CheckID: "ssh"},
	}
	respProto := &v2pb.SecurityScanResponse{
		Checks: []*v2pb.CheckResult{{Id: "ssh"}},
	}
	scan, findings := mergePartialScan(freshScan, freshFindings, nil, nil, respProto)
	if scan != freshScan || len(findings) != 1 {
		t.Fatalf("nil prior should pass-through fresh data: %+v %+v", scan, findings)
	}
}

// TestBuildStorageRows pins the proto→storage adapter so the UI's
// finding/check shape can't drift from the agent's wire format.
func TestBuildStorageRows(t *testing.T) {
	src := &v2pb.SecurityScanResponse{
		StartedAtUnix: 12345,
		ElapsedMs:     7,
		Findings: []*v2pb.SecurityFinding{
			{
				Id: "ssh.permitrootlogin", CheckId: "ssh", Category: "ssh",
				Severity: "high", Title: "Root login", Description: "d",
				Evidence: "e", Remediation: "r",
				References: []string{"CVE-2021-0000"},
			},
		},
		Checks: []*v2pb.CheckResult{
			{Id: "ssh.config", Category: "ssh", Status: "ok", ElapsedMs: 3, FindingCount: 1},
		},
	}
	scan, findings := buildStorageRows("p1", "h1", src)
	if scan.StartedAtUnix != 12345 || scan.ElapsedMs != 7 || scan.HostID != "h1" || scan.ProjectID != "p1" {
		t.Fatalf("scan adapter wrong: %+v", scan)
	}
	if scan.ChecksJSON == "" || scan.ChecksJSON == "[]" {
		t.Fatalf("checks_json empty; want serialised array")
	}
	if len(findings) != 1 {
		t.Fatalf("findings count: got %d", len(findings))
	}
	f := findings[0]
	if f.FindingID != "ssh.permitrootlogin" || f.Severity != "high" {
		t.Fatalf("finding adapter wrong: %+v", f)
	}
	if f.ReferencesJSON != `["CVE-2021-0000"]` {
		t.Fatalf("references_json wrong: %q", f.ReferencesJSON)
	}
	// Each row gets a fresh id so two concurrent scans on the same
	// host can't collide on the primary key.
	if f.ID == "" || scan.ID == "" {
		t.Fatalf("ids not generated")
	}
}
