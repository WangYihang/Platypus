package agent

import (
	"context"
	"os/exec"

	"golang.org/x/sys/unix"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func readHardware(ctx context.Context) *v2pb.MachineHardware {
	out, _ := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	hw := parseIoreg(string(out))
	hw.Model, _ = unix.Sysctl("hw.model")
	return hw
}

func jailed() bool { return false }
