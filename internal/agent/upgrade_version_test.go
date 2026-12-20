package agent

import (
	"os"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestCheckUpgradeVersion(t *testing.T) {
	cases := []struct {
		running, candidate string
		wantCode           string // "" = allowed
	}{
		{"v2.0.0-rc.1", "v2.0.0-rc.2", ""},
		{"v2.0.0-rc.1", "v2.0.0", ""},
		{"v2.0.0-rc.9", "v2.0.0-rc.10", ""},
		{"v2.0.0", "v2.0.1", ""},
		{"v2.0.0-rc.1+abc", "2.0.0-rc.2", ""},
		{"v2.0.0-rc.2", "v2.0.0-rc.1", "version_not_newer"},
		{"v2.0.0", "v2.0.0-rc.2", "version_not_newer"},
		{"v2.0.0", "v2.0.0", "version_not_newer"},
		{"v2.1.0", "v2.0.9", "version_not_newer"},
		{"v2.0.0", "garbage", "version_invalid"},
		{"unknown", "v2.0.0", "version_invalid"},
		// Dev builds may reinstall the same version (release:dev loop),
		// but still never go backwards.
		{"v0.0.0-dev+abc", "0.0.0-dev", ""},
		{"v0.0.0-dev+abc", "v0.0.0-alpha", "version_not_newer"},
	}
	for _, tc := range cases {
		err := checkUpgradeVersion(tc.running, tc.candidate)
		got := ""
		if err != nil {
			got = err.Code
		}
		if got != tc.wantCode {
			t.Errorf("checkUpgradeVersion(%q, %q) = %q, want %q", tc.running, tc.candidate, got, tc.wantCode)
		}
	}
}

// A replayed, validly signed manifest for an older release must not
// downgrade the agent: the runner refuses before downloading and the
// binary on disk is untouched.
func TestUpgradeRunner_RefusesRollback(t *testing.T) {
	fd, pub, _ := buildFakeRelease(t, "v2.0.0-rc.1")
	progress, binaryPath, exitCode, err := runUpgradeAs(t, fd, pub,
		&v2pb.AgentUpgradeRequest{Channel: "stable"}, "v2.0.0-rc.2")
	if err == nil {
		t.Fatal("Handle: expected an error for an older manifest")
	}
	if exitCode != nil {
		t.Fatalf("ExitFn called on rollback: %v", *exitCode)
	}
	last := progress[len(progress)-1]
	if last.Phase != v2pb.UpgradeProgress_PHASE_FAILED || last.ErrorCode != "version_not_newer" {
		t.Fatalf("terminal frame = %v/%q, want FAILED/version_not_newer", last.Phase, last.ErrorCode)
	}
	for _, p := range progress {
		if p.Phase == v2pb.UpgradeProgress_PHASE_DOWNLOAD {
			t.Fatal("runner downloaded the artifact of a rollback manifest")
		}
	}
	if b, _ := os.ReadFile(binaryPath); string(b) != "OLD" {
		t.Fatalf("binary replaced on rollback: %q", b)
	}
}

func TestUpgradeRunner_AllowsNewerPrerelease(t *testing.T) {
	fd, pub, _ := buildFakeRelease(t, "v2.0.0-rc.2")
	_, _, exitCode, err := runUpgradeAs(t, fd, pub,
		&v2pb.AgentUpgradeRequest{Channel: "stable"}, "v2.0.0-rc.1")
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if exitCode == nil || *exitCode != 75 {
		t.Fatalf("ExitFn not called with 75: %v", exitCode)
	}
}
