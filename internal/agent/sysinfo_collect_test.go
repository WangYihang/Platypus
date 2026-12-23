package agent

import (
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Off Linux the sys-info plugin knows only the OS, so what the agent
// collects itself has to show through (#486).
func TestFillGaps(t *testing.T) {
	got := fillGaps(
		&v2pb.SysInfoResponse{Os: "windows", Hostname: "plugin", Error: "e"},
		&v2pb.SysInfoResponse{Os: "x", Hostname: "agent", MachineId: "guid", BootTimeUnix: 7, CurrentUser: `NT AUTHORITY\SYSTEM`},
	)
	if got.Os != "windows" || got.Hostname != "plugin" || got.Error != "e" {
		t.Errorf("what the plugin said is lost: %v", got)
	}
	if got.MachineId != "guid" || got.BootTimeUnix != 7 || got.CurrentUser != `NT AUTHORITY\SYSTEM` {
		t.Errorf("gaps not filled: %v", got)
	}
}
