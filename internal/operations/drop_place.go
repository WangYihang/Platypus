package operations

import (
	"cmp"
	"context"
	"strings"
	"time"
	"unicode"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Where files belong that somebody drops on their terminal or desktop
// (docs/design/drop-files.md). The agent finds it out; here is as whom the
// caller may write there.

// dropPlaceTimeout is how long an agent may look.
const dropPlaceTimeout = 15 * time.Second

// Why a place is not sure, beside what an agent says (DropPlaceReply.why).
const (
	// DropOldAgent: the agent cannot tell.
	DropOldAgent = "old_agent"
	// DropContainer: the shell is in a container, the files are for its host.
	DropContainer = "container"
	// DropOtherUser: it is the place of another user of the host than the role
	// names.
	DropOtherUser = "other_user"
)

// DropRequest asks where files belong.
type DropRequest struct {
	HostTarget
	// On is the terminal or desktop, nil for one in a container.
	On *v2pb.DropPlaceRequest
}

func (r *DropRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// DropPlace is a folder, and whom the files in it will belong to.
type DropPlace struct {
	Folder string
	// User is whom files will belong to, "" for the user of the agent when nobody
	// said who that is.
	User string
	// Kind is how the agent has their rights (storage.HostUserAgent, …).
	Kind string
}

// DropPlaces is the answer to a DropRequest.
type DropPlaces struct {
	Host *storage.Host
	DropPlace
	// Sure: nobody has to be asked. Why says why not, and Program what is there
	// instead of a shell.
	Sure         bool
	Why, Program string
	// People are the places of who is signed in, to choose from.
	People []DropPlace
}

func (s *Service) registerDropPlace() {
	s.DropPlace = define(s, Spec{Name: "drop_place", Action: authz.FilesWrite, Reach: ReachHost, HostUser: HostUserRuns}, s.dropPlace)
}

func (s *Service) dropPlace(ctx context.Context, c *Call, req *DropRequest) (*DropPlaces, error) {
	files, err := s.hostFiles(ctx, c, &HostFilesRequest{HostTarget: req.HostTarget})
	if err != nil {
		return nil, err
	}
	role := files.as.Name()
	if role != "" && c.Host.OS != "linux" {
		return nil, &Error{Kind: apierror.CodeHostUser, Msg: "your role works on hosts as the user " + role + ", and files can be written as a user only on Linux"}
	}
	out := &DropPlaces{Host: c.Host}
	if role != "" {
		out.DropPlace = DropPlace{User: role, Kind: storage.HostUserSwitch}
	}
	switch {
	case !plugincompat.Resolve(c.Host.AgentSupport).HasFeature(plugincompat.FeatureDropPlace):
		out.Why = DropOldAgent
		return out, nil
	case req.On == nil:
		out.Why = DropContainer
		return out, nil
	}
	reply, err := askDropPlace(ctx, files, req.On)
	if err != nil {
		return nil, err
	}
	out.fill(reply, req.On.GetDesktop() != nil)
	return out, nil
}

// fill takes the answer of the agent, as far as the role allows.
func (p *DropPlaces) fill(r *v2pb.DropPlaceReply, desktop bool) {
	role := p.User
	place := placeFrom(r.GetPlace())
	p.Sure, p.Why, p.Program = r.GetSure() && place.Folder != "", r.GetWhy(), oneLine(r.GetProgram())
	if !p.Sure {
		p.Why = cmp.Or(p.Why, "folder")
	}
	if role == "" {
		p.DropPlace = place
		for _, one := range r.GetPeople() {
			p.People = append(p.People, placeFrom(one))
		}
		return
	}
	own := place.User == role && place.Kind != storage.HostUserSignedIn
	if own || !desktop {
		p.Folder = place.Folder
	}
	if p.Sure && !own {
		p.Sure, p.Why = false, DropOtherUser
	}
}

func placeFrom(p *v2pb.DropPlace) DropPlace {
	out := DropPlace{Folder: oneLine(p.GetFolder()), User: oneLine(p.GetUser())}
	switch {
	case p.GetAsAgent():
	case out.User == "":
		return DropPlace{} // of nobody
	case p.GetSignedIn():
		out.Kind = storage.HostUserSignedIn
	default:
		out.Kind = storage.HostUserSwitch
	}
	return out
}

// oneLine is s, or "" if it has characters that a name should not have: a path
// without them would be another one.
func oneLine(s string) string {
	if len(s) > 4096 || strings.ContainsFunc(s, unicode.IsControl) {
		return ""
	}
	return s
}

func askDropPlace(ctx context.Context, files *HostFiles, on *v2pb.DropPlaceRequest) (*v2pb.DropPlaceReply, error) {
	ctx, cancel := context.WithTimeout(ctx, dropPlaceTimeout)
	defer cancel()
	meta, err := proto.Marshal(on)
	if err != nil {
		return nil, Errorf(apierror.CodeInternal, "drop place: %s", err)
	}
	// By the agent itself, which only looks: another user could not see it.
	stream, err := core.Streams(files.sess, authz.AsAgent()).OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_DROP_PLACE, meta, "drop-place")
	if err != nil {
		return nil, streamCut(ctx, err)
	}
	defer func() { _ = stream.Close() }()
	defer context.AfterFunc(ctx, func() { endRead(stream) })()
	var reply v2pb.DropPlaceReply
	if err := link.ReadFrame(stream, &reply); err != nil {
		return nil, streamCut(ctx, err)
	}
	switch reply.GetError() {
	case "":
		return &reply, nil
	case "not_found":
		return nil, Errorf(apierror.CodeNotFound, "the terminal has ended")
	}
	return nil, AgentError(cmp.Or(oneLine(reply.GetMessage()), reply.GetError()))
}
