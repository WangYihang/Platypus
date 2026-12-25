package drop

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/WangYihang/Platypus/internal/agent/runas"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// ofTerminal is never sure. Windows does not say what is in front, and the
// folder of the process is that of the prompt only in cmd: Set-Location of
// PowerShell leaves it as it is.
func ofTerminal(ctx context.Context, pid int) *v2pb.DropPlaceReply {
	r := unsure(whyWindows)
	p, err := process.NewProcessWithContext(ctx, int32(pid)) //nolint:gosec // G115: a pid of the system
	if err != nil {
		return r
	}
	name, _ := p.NameWithContext(ctx)
	r.Program = name
	if strings.EqualFold(name, "cmd.exe") {
		if dir, err := p.CwdWithContext(ctx); err == nil {
			r.Place.Folder = filepath.Clean(dir)
		}
	}
	return r
}

// ofDesktop finds the session that shows this connection. The server gave the
// connection a name of its own, which Windows keeps with the session.
func ofDesktop(_ context.Context, d *v2pb.DropDesktop) *v2pb.DropPlaceReply {
	r := unsure(whySignedOut)
	list, err := runas.Sessions()
	if err != nil {
		return r
	}
	var ours []*v2pb.DropPlace
	for _, s := range list {
		dir, err := s.Downloads()
		if err != nil {
			continue
		}
		p := &v2pb.DropPlace{Folder: dir, User: s.User, SignedIn: true}
		r.People = append(r.People, p)
		if d.GetClientName() != "" && strings.EqualFold(s.Client, d.GetClientName()) {
			ours = append(ours, p)
		}
	}
	if len(ours) != 1 {
		return r
	}
	return &v2pb.DropPlaceReply{Sure: true, Place: ours[0]}
}
