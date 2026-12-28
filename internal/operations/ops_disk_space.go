package operations

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What uses the space of a file system (docs/design/ops-plugins.md). A
// search runs only when somebody asks for it; the last one per file system is
// kept.

const (
	// diskSpaceListWait is how long a host may take to name its file systems.
	diskSpaceListWait = 10 * time.Second
	// maxDiskSpaceDepth is deeper than an agent goes.
	maxDiskSpaceDepth = 1024
)

// diskSpaceSilence is how long a searching agent, which reports every second,
// may say nothing.
var diskSpaceSilence = time.Minute

// HostDiskSpaceRequest asks which file systems a host has, or with Mountpoint
// for the last search of one.
type HostDiskSpaceRequest struct {
	HostTarget
	Mountpoint string `json:"mountpoint,omitempty" jsonschema:"Mount point of a file system, for the result of its last search. Omit it for the list of file systems and when each was searched."`
	Path       string `json:"path,omitempty" jsonschema:"With mountpoint: a directory on it whose entries to show in place of those of the mount point."`
}

func (r *HostDiskSpaceRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostDiskSpace has FileSystems, or Result for a request with a mount point.
type HostDiskSpace struct {
	HostID      string            `json:"host_id"`
	FileSystems []FileSystemSpace `json:"file_systems,omitempty" jsonschema:"The file systems of the host, or those searched before while unavailable is set."`
	// Unavailable is why the host could not be asked, and cannot be searched.
	Unavailable *apierror.Body   `json:"unavailable,omitempty" jsonschema:"Why the host cannot be searched now: it is offline, its agent is too old, or its system is not Linux."`
	Result      *DiskSpaceResult `json:"result,omitempty"`
}

// FileSystemSpace is a file system and its last search.
type FileSystemSpace struct {
	DiskSpaceFileSystem
	LastSearch *DiskSpaceSearched `json:"last_search,omitempty" jsonschema:"Absent when it was never searched."`
	Forecast   *DiskForecast      `json:"forecast,omitempty" jsonschema:"When it will be full, about. Absent when it will not be within 14 days, or when that is not known."`
}

// DiskSpaceFileSystem is a file system as the host reported it.
type DiskSpaceFileSystem struct {
	Mountpoint string `json:"mountpoint"`
	Device     string `json:"device"`
	Type       string `json:"type"`
	TotalBytes uint64 `json:"total_bytes"`
	UsedBytes  uint64 `json:"used_bytes" jsonschema:"All that is not free, as in df."`
	Inodes     uint64 `json:"inodes" jsonschema:"How many files it can have; 0 when there is no fixed number."`
	InodesUsed uint64 `json:"inodes_used"`
	// UsedPercent is left out by agents before 2.11.
	UsedPercent float32 `json:"used_percent,omitempty" jsonschema:"As in df: used / (used + available), so without the space kept for root."`
}

// DiskSpaceSearched is when a search ran and how far it came.
type DiskSpaceSearched struct {
	SearchedAtUnix int64  `json:"searched_at_unix"`
	DurationMs     uint32 `json:"duration_ms"`
	StoppedAfter   string `json:"stopped_after,omitempty" enums:"time,directories,hard_links" jsonschema:"The limit that ended the search early: time (10 minutes), directories or hard_links (5 million each). All sizes are then at least what is shown."`
}

// DiskSpaceResult is what a search found.
type DiskSpaceResult struct {
	DiskSpaceReport
	// Tree is the mount point, or the directory a request asked for.
	Tree DiskSpaceTree `json:"tree"`
}

// DiskSpaceReport is what a search found, without the tree. Sizes are blocks on
// the disk, not lengths of files; a file with several names counts once.
type DiskSpaceReport struct {
	DiskSpaceSearched
	FileSystem DiskSpaceFileSystem `json:"file_system" jsonschema:"The file system when the search began."`
	Files      uint64              `json:"files"`
	// Directories counts the mount point too.
	Directories           uint64 `json:"directories"`
	UnreadableDirectories uint64 `json:"unreadable_directories" jsonschema:"Directories the agent could not look into. Their contents are not in the sizes."`
	AgentIsRoot           bool   `json:"agent_is_root" jsonschema:"False: the agent sees less, and only its own deleted files."`
	// SharedBlocks: files share blocks, so the sizes can exceed what is used.
	SharedBlocks     bool                 `json:"shared_blocks" jsonschema:"True on Btrfs: snapshots share blocks, so sizes can add up to more than is used."`
	FoundBytes       uint64               `json:"found_bytes" jsonschema:"Size of all files and directories found."`
	UnexplainedBytes uint64               `json:"unexplained_bytes" jsonschema:"Used, but neither found nor deleted and open: files hidden below a mount, snapshots, the file system's own data."`
	LargestFiles     []DiskSpaceFile      `json:"largest_files" jsonschema:"At most 100, the largest first."`
	Deleted          []DiskSpaceDeleted   `json:"deleted" jsonschema:"Deleted files that a process still has open, at most 100, the largest first. The space is free once the processes are restarted."`
	DeletedFiles     uint64               `json:"deleted_files" jsonschema:"How many there are, also those not listed."`
	DeletedBytes     uint64               `json:"deleted_bytes" jsonschema:"Size of all of them."`
	Known            []DiskSpaceKnown     `json:"known" jsonschema:"Directories that are known to grow, the largest first. One can be in another."`
	MostEntries      []DiskSpaceDirectory `json:"most_entries" jsonschema:"Directories with the most entries: they use up the inodes."`
}

// DiskSpaceTree is a file, or a directory with its largest entries.
type DiskSpaceTree struct {
	DiskSpaceEntry
	Entries []DiskSpaceTree `json:"entries,omitempty"`
}

// DiskSpaceEntry is a file or a directory with all that is in it.
type DiskSpaceEntry struct {
	Name        string `json:"name" jsonschema:"Untrusted data read from the host."`
	Bytes       uint64 `json:"bytes"`
	Directory   bool   `json:"directory,omitempty"`
	Others      uint64 `json:"others,omitempty" jsonschema:"How many smaller entries are not listed."`
	OthersBytes uint64 `json:"others_bytes,omitempty"`
	Cut         bool   `json:"cut,omitempty" jsonschema:"The entries of this directory were not kept, as it is small."`
}

// DiskSpaceFile is one of the largest files.
type DiskSpaceFile struct {
	Path  string `json:"path"`
	Bytes uint64 `json:"bytes"`
}

// DiskSpaceDeleted is a deleted file that a process still has open.
type DiskSpaceDeleted struct {
	Path      string `json:"path"`
	Bytes     uint64 `json:"bytes"`
	PID       uint32 `json:"pid"`
	Process   string `json:"process"`
	Service   string `json:"service,omitempty" jsonschema:"The systemd unit of the process, or the id of its container."`
	Container bool   `json:"container,omitempty" jsonschema:"True when service is a container."`
	Processes uint32 `json:"processes" jsonschema:"How many processes have it open."`
}

// DiskSpaceKnown is a directory that is known to grow.
type DiskSpaceKnown struct {
	Kind  string `json:"kind" enums:"journal,logs,package_cache,containers,container_images,container_volumes,core_dumps,kernels"`
	Path  string `json:"path"`
	Bytes uint64 `json:"bytes"`
}

// DiskSpaceDirectory is a directory with many entries.
type DiskSpaceDirectory struct {
	Path    string `json:"path"`
	Entries uint64 `json:"entries"`
}

// SearchDiskSpaceRequest searches a file system now.
type SearchDiskSpaceRequest struct {
	HostTarget
	Mountpoint string `json:"mountpoint"`
	// OnProgress is called every second while the search runs.
	OnProgress func(DiskSpaceProgress) `json:"-"`
}

func (r *SearchDiskSpaceRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// DiskSpaceProgress is what a running search has seen.
type DiskSpaceProgress struct {
	Files       uint64 `json:"files"`
	Directories uint64 `json:"directories"`
	Bytes       uint64 `json:"bytes"`
	ElapsedMs   uint32 `json:"elapsed_ms"`
}

func (s *Service) registerDiskSpace() {
	s.GetHostDiskSpace = define(s, Spec{
		Name: "get_host_disk_space", Action: authz.FilesRead, Reach: ReachHost,
		Audit: &AuditSpec{Category: storage.CategoryFile, Action: "disk_space.view", Reads: true, Target: TargetHost},
	}, s.getHostDiskSpace)
	s.SearchHostDiskSpace = define(s, Spec{
		Name: "search_host_disk_space", Action: authz.FilesRead, Reach: ReachHost, SideEffect: Additive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryFile, Action: "disk_space.search", Target: TargetHost},
	}, s.searchHostDiskSpace)
}

func (s *Service) getHostDiskSpace(ctx context.Context, c *Call, req *HostDiskSpaceRequest) (*HostDiskSpace, error) {
	out := &HostDiskSpace{HostID: c.Host.ID}
	if req.Mountpoint != "" {
		c.setMeta("mountpoint", TruncateForAudit(req.Mountpoint, 256))
		res, err := s.lastDiskSpace(ctx, c.Host.ID, req)
		if err != nil {
			return nil, err
		}
		out.Result = res
		return out, nil
	}
	if req.Path != "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "path needs a mountpoint")
	}
	stored, err := s.db.DiskSpace().List(ctx, c.Host.ID)
	if err != nil {
		return nil, diskSpaceDBError(err)
	}
	asking, cancel := context.WithTimeout(ctx, diskSpaceListWait)
	defer cancel()
	reply, err := s.askDiskSpace(asking, c, "", nil)
	if err != nil {
		out.Unavailable = &apierror.Body{Error: err.Error(), Code: KindOf(err)}
	}
	for _, fs := range reply.GetFileSystems().GetFileSystems() {
		out.FileSystems = append(out.FileSystems, FileSystemSpace{DiskSpaceFileSystem: diskSpaceFileSystem(fs)})
	}
	if err := addLastSearches(out, stored); err != nil {
		return nil, err
	}
	return out, s.addForecasts(ctx, out)
}

// addLastSearches notes the last search of each file system. When the host
// could not be asked, the file systems are those searched before.
func addLastSearches(out *HostDiskSpace, stored map[string]*storage.HostSnapshot) error {
	last := map[string]DiskSpaceResult{}
	for mountpoint, snap := range stored {
		var res DiskSpaceResult
		if err := json.Unmarshal(snap.Payload, &res); err != nil {
			return diskSpaceDBError(err)
		}
		last[mountpoint] = res
	}
	if out.Unavailable != nil {
		for _, mountpoint := range slices.Sorted(maps.Keys(last)) {
			out.FileSystems = append(out.FileSystems, FileSystemSpace{DiskSpaceFileSystem: last[mountpoint].FileSystem})
		}
	}
	for i := range out.FileSystems {
		if res, ok := last[out.FileSystems[i].Mountpoint]; ok {
			out.FileSystems[i].LastSearch = &res.DiskSpaceSearched
		}
	}
	return nil
}

// lastDiskSpace loads the last search of a file system.
func (s *Service) lastDiskSpace(ctx context.Context, hostID string, req *HostDiskSpaceRequest) (*DiskSpaceResult, error) {
	snap, err := s.db.DiskSpace().Get(ctx, hostID, req.Mountpoint)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "%s of this host was never searched", req.Mountpoint)
	}
	var res DiskSpaceResult
	if err == nil {
		err = json.Unmarshal(snap.Payload, &res)
	}
	if err != nil {
		return nil, diskSpaceDBError(err)
	}
	if req.Path != "" {
		e := res.Tree.find(req.Mountpoint, req.Path)
		if e == nil {
			return nil, Errorf(apierror.CodeNotFound, "the last search of %s does not list %s", req.Mountpoint, req.Path)
		}
		res.Tree = *e
	}
	return &res, nil
}

// find returns the entry at path in the tree of mountpoint, or nil.
func (e *DiskSpaceTree) find(mountpoint, path string) *DiskSpaceTree {
	rest, ok := strings.CutPrefix(path, mountpoint)
	if !ok {
		return nil
	}
	for name := range strings.SplitSeq(rest, "/") {
		if name == "" {
			continue
		}
		i := slices.IndexFunc(e.Entries, func(c DiskSpaceTree) bool { return c.Name == name })
		if i < 0 {
			return nil
		}
		e = &e.Entries[i]
	}
	return e
}

func diskSpaceDBError(err error) error {
	return &Error{Kind: apierror.CodeInternal, Msg: "load disk space", Err: err}
}

// searchHostDiskSpace searches a file system and stores what it finds. The
// search ends with ctx, and once the caller may no longer read files there.
func (s *Service) searchHostDiskSpace(ctx context.Context, c *Call, req *SearchDiskSpaceRequest) (*DiskSpaceResult, error) {
	if req.Mountpoint == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "mountpoint is required")
	}
	c.setMeta("mountpoint", TruncateForAudit(req.Mountpoint, 256))
	ctx, stop := s.newHostAccess(c, "").WatchAccess(ctx)
	defer stop()
	start := s.now()
	reply, err := s.askDiskSpace(ctx, c, req.Mountpoint, req.OnProgress)
	if err != nil {
		return nil, err
	}
	if reply.GetResult().GetTree() == nil {
		return nil, Errorf(apierror.CodeUpstream, "the agent sent no result")
	}
	CleanReported(reply)
	res := diskSpaceResult(reply.GetResult())
	res.SearchedAtUnix = start.Unix()
	payload, err := json.Marshal(res)
	if err != nil {
		return nil, diskSpaceDBError(err)
	}
	// Somebody waited for it, so it is kept also when they just left.
	err = s.db.DiskSpace().Save(context.WithoutCancel(ctx), req.Mountpoint, &storage.HostSnapshot{
		HostID: c.Host.ID, ProjectID: c.Host.ProjectID, CollectedAtUnix: start.Unix(), UpdatedAtUnix: s.now().Unix(), Payload: payload,
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store disk space", Err: err}
	}
	return res, nil
}

// askDiskSpace sends the host's agent a request and returns its last answer.
func (s *Service) askDiskSpace(ctx context.Context, c *Call, mountpoint string, onProgress func(DiskSpaceProgress)) (*v2pb.DiskSpaceReply, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	sess, ok := s.links.Get(agentID)
	if !ok {
		return nil, Errorf(apierror.CodeOffline, "agent %s not connected", agentID)
	}
	if !plugincompat.Resolve(c.Host.AgentSupport).HasFeature(plugincompat.FeatureDiskSpace) {
		return nil, diskSpaceNeedsUpgrade()
	}
	meta, err := proto.Marshal(&v2pb.DiskSpaceRequest{Mountpoint: mountpoint})
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "mountpoint: %s", err)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	silent := time.AfterFunc(diskSpaceSilence, func() { cancel(context.DeadlineExceeded) })
	defer silent.Stop()
	stream, err := core.Streams(sess, c.hostAs()).OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_DISK_SPACE, meta, "disk-space")
	if err != nil {
		return nil, streamCut(ctx, err)
	}
	defer func() { _ = stream.Close() }()
	for {
		var reply v2pb.DiskSpaceReply
		if err := link.ReadFrame(stream, &reply); err != nil {
			return nil, streamCut(ctx, err)
		}
		silent.Reset(diskSpaceSilence)
		p := reply.GetProgress()
		if p == nil {
			return &reply, diskSpaceRefused(&reply)
		}
		if onProgress != nil {
			onProgress(DiskSpaceProgress{Files: p.Files, Directories: p.Directories, Bytes: p.Bytes, ElapsedMs: p.ElapsedMs})
		}
	}
}

func diskSpaceNeedsUpgrade() *Error {
	return Errorf(apierror.CodeNeedsAgentUpgrade, "the agent on this host is too old to search what uses the space: upgrade the agent")
}

// streamCut is the error for an agent's stream that broke off.
func streamCut(ctx context.Context, err error) error {
	switch cause := context.Cause(ctx); {
	case cause == nil:
		if refused := refusal(err); refused != nil {
			return refused
		}
		return &Error{Kind: apierror.CodeUpstream, Msg: "the connection to the agent broke off: " + err.Error(), Err: err}
	case errors.Is(cause, context.DeadlineExceeded):
		return &Error{Kind: apierror.CodeTimeout, Msg: "the agent did not answer in time", Err: cause}
	case errors.Is(cause, ErrAccessEnded):
		return &Error{Kind: apierror.CodeCanceled, Msg: cause.Error(), Err: cause}
	default:
		return &Error{Kind: apierror.CodeCanceled, Msg: "cancelled", Err: cause}
	}
}

// diskSpaceRefused is the error for an answer that has none of what was asked
// for, or nil.
func diskSpaceRefused(reply *v2pb.DiskSpaceReply) error {
	msg := cmp.Or(reply.GetMessage(), reply.GetError())
	switch reply.GetError() {
	case "":
		return nil
	case "unsupported_type":
		return diskSpaceNeedsUpgrade()
	case "not_supported":
		return Errorf(apierror.CodeUnsupported, "%s", msg)
	case "busy":
		return Errorf(apierror.CodeAlreadyRunning, "%s", msg)
	case "not_found":
		return Errorf(apierror.CodeNotFound, "%s", msg)
	case "network_file_system":
		return Errorf(apierror.CodeInvalidArgument, "%s", msg)
	}
	return AgentError(msg)
}

func diskSpaceFileSystem(fs *v2pb.DiskSpaceFileSystem) DiskSpaceFileSystem {
	return DiskSpaceFileSystem{
		Mountpoint: fs.GetMountpoint(), Device: fs.GetDevice(), Type: fs.GetType(),
		TotalBytes: fs.GetTotalBytes(), UsedBytes: fs.GetUsedBytes(), Inodes: fs.GetInodes(), InodesUsed: fs.GetInodesUsed(),
		UsedPercent: fs.GetUsedPercent(),
	}
}

func diskSpaceResult(r *v2pb.DiskSpaceResult) *DiskSpaceResult {
	out := &DiskSpaceResult{Tree: diskSpaceTree(r.GetTree(), 0),
		DurationMs: r.GetDurationMs(), StoppedAfter: r.GetStoppedAfter(),
		FileSystem: diskSpaceFileSystem(r.GetFileSystem()),
		Files:      r.GetFiles(), Directories: r.GetDirectories(), UnreadableDirectories: r.GetUnreadableDirectories(),
		AgentIsRoot: r.GetRoot(), SharedBlocks: r.GetFileSystem().GetType() == "btrfs",
		FoundBytes: r.GetTree().GetBytes(), DeletedFiles: r.GetDeletedFiles(), DeletedBytes: r.GetDeletedBytes(),
		LargestFiles: make([]DiskSpaceFile, len(r.GetLargestFiles())), Deleted: make([]DiskSpaceDeleted, len(r.GetDeleted())),
		Known: make([]DiskSpaceKnown, len(r.GetKnown())), MostEntries: make([]DiskSpaceDirectory, len(r.GetMostEntries()))}
	if explained := out.FoundBytes + out.DeletedBytes; out.FileSystem.UsedBytes > explained {
		out.UnexplainedBytes = out.FileSystem.UsedBytes - explained
	}
	for i, f := range r.GetLargestFiles() {
		out.LargestFiles[i] = DiskSpaceFile{Path: f.GetPath(), Bytes: f.GetBytes()}
	}
	for i, f := range r.GetDeleted() {
		out.Deleted[i] = DiskSpaceDeleted{Path: f.GetPath(), Bytes: f.GetBytes(), PID: f.GetPid(), Process: f.GetProcess(),
			Service: f.GetService(), Container: f.GetContainer(), Processes: f.GetProcesses()}
	}
	for i, k := range r.GetKnown() {
		out.Known[i] = DiskSpaceKnown{Kind: k.GetKind(), Path: k.GetPath(), Bytes: k.GetBytes()}
	}
	for i, d := range r.GetMostEntries() {
		out.MostEntries[i] = DiskSpaceDirectory{Path: d.GetPath(), Entries: d.GetEntries()}
	}
	return out
}

func diskSpaceTree(e *v2pb.DiskSpaceEntry, depth int) DiskSpaceTree {
	out := DiskSpaceTree{Name: e.GetName(), Bytes: e.GetBytes(), Directory: e.GetDirectory(),
		Others: e.GetOthers(), OthersBytes: e.GetOthersBytes(), Cut: e.GetCut()}
	if depth < maxDiskSpaceDepth {
		for _, c := range e.GetEntries() {
			out.Entries = append(out.Entries, diskSpaceTree(c, depth+1))
		}
	}
	return out
}
