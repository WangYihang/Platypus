//go:build !linux && !darwin && !windows && !freebsd && !openbsd && !netbsd

package agent

import (
	"context"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func readHardware(context.Context) *v2pb.MachineHardware { return &v2pb.MachineHardware{} }

func jailed() bool { return false }
