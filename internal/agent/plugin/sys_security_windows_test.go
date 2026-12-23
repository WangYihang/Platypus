package plugin_test

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestSysSecurityWindows_ScansThisMachine runs every check against the Windows
// of this machine, through the bridge that the server's scan takes.
func TestSysSecurityWindows_ScansThisMachine(t *testing.T) {
	reg := installSourceInventoryPluginCaps(t, "sys-security-windows", "com.platypus.sys-security-windows", "sys_security_windows.wasm", []pluginbundle.CapabilityID{"exec"})
	ctx := context.Background()
	listed := bridge.ListSecurityChecks(reg)(ctx, &v2pb.ListSecurityChecksRequest{})
	if listed.GetError() != "" || len(listed.GetChecks()) == 0 {
		t.Fatalf("checks: %v", listed)
	}
	scan := bridge.SecurityScan(reg)(ctx, &v2pb.SecurityScanRequest{})
	if scan.GetError() != "" || len(scan.GetChecks()) != len(listed.GetChecks()) {
		t.Fatalf("scan: %v", scan)
	}
	t.Logf("%d ms", scan.GetElapsedMs())
	for _, c := range scan.GetChecks() {
		t.Logf("%s: %s %s, %d findings", c.GetId(), c.GetStatus(), c.GetError(), c.GetFindingCount())
		// Defender may be off, as another antivirus may be there.
		if c.GetStatus() == "error" && c.GetId() != "windows.defender" {
			t.Errorf("%s could not be read: %s", c.GetId(), c.GetError())
		}
	}
	for _, f := range scan.GetFindings() {
		t.Logf("%s %s: %s", f.GetSeverity(), f.GetId(), f.GetEvidence())
	}
}
