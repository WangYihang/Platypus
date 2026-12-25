// Package drop finds out where files belong that somebody drops on a terminal or
// on a desktop of the host (docs/design/drop-files.md). It only looks. What it
// is not sure of it says, and somebody is asked.
package drop

import (
	"context"
	"io"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Why a place is not sure: DropPlaceReply.why.
const (
	whyProgram   = "program"
	whyContainer = "container"
	whyGone      = "folder_gone"
	whyWindows   = "windows"
	whySystem    = "system"
	whyServer    = "server_of_system"
	whySignedOut = "signed_out"
	whyFolder    = "folder"
)

// Finder answers STREAM_TYPE_DROP_PLACE.
type Finder struct {
	// InFront is the process in front of a terminal of the agent.
	InFront func(pid int) (front int, known bool)
}

// Handle answers one question.
func (f Finder) Handle(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.DropPlaceRequest) error {
	defer func() { _ = stream.Close() }()
	return link.WriteFrame(stream, clean(f.find(ctx, req)))
}

func (f Finder) find(ctx context.Context, req *v2pb.DropPlaceRequest) *v2pb.DropPlaceReply {
	switch on := req.GetOn().(type) {
	case *v2pb.DropPlaceRequest_TerminalPid:
		front, known := f.InFront(int(on.TerminalPid))
		if !known {
			return &v2pb.DropPlaceReply{Error: "not_found", Message: "this terminal has ended"}
		}
		return ofTerminal(ctx, front)
	case *v2pb.DropPlaceRequest_Desktop:
		return ofDesktop(ctx, on.Desktop)
	}
	return &v2pb.DropPlaceReply{Error: "failed", Message: "nothing was named"}
}

// clean leaves out folders that cannot be sent: a path on Linux may be no text.
func clean(r *v2pb.DropPlaceReply) *v2pb.DropPlaceReply {
	if p := r.GetPlace(); p != nil && !utf8.ValidString(p.Folder) {
		p.Folder, r.Sure, r.Why = "", false, whyFolder
	}
	for _, p := range r.GetPeople() {
		if !utf8.ValidString(p.Folder) {
			p.Folder = ""
		}
	}
	return r
}

// unsure asks for a folder that the agent writes in as itself.
func unsure(why string) *v2pb.DropPlaceReply {
	return &v2pb.DropPlaceReply{Why: why, Place: &v2pb.DropPlace{User: agentUser(), AsAgent: true}}
}
