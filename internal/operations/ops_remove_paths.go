package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The kinds that take many paths of one host away: for good, or to the trash.
// Two kinds, as they need different permissions.
const (
	bulkKindFileDelete = "file_delete"
	bulkKindFileTrash  = "file_trash"
)

const (
	// bulkCodeSomeLeft: not every path could be taken away.
	bulkCodeSomeLeft = "some_left"
	// bulkCodeConnectionLost: the host was gone before the next path was sent.
	bulkCodeConnectionLost = "connection_lost"
	// bulkCodeServerStopped: the server stopped and the work with it, where it
	// can go on later.
	bulkCodeServerStopped = "server_stopped"
)

const (
	maxRemovedPaths = 1000
	removeLimit     = time.Hour
)

// removeProgressEvery is how often what is done so far is stored.
const removeProgressEvery = time.Second

// RemovePathsRequest deletes paths of a host, or moves them to its trash.
type RemovePathsRequest struct {
	HostTarget
	Paths []string
	// Recursive deletes folders with all that is in them. The trash takes a
	// folder as it is.
	Recursive bool
	RetryOf   string
}

func (r *RemovePathsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// removedPaths is the stored request.
type removedPaths struct {
	Paths     []string `json:"paths"`
	Recursive bool     `json:"recursive,omitempty"`
}

// PathsRemoved is how far a task that takes paths away got. It goes through
// them in order and does not stop at one that stays.
type PathsRemoved struct {
	// Total is how many it was asked to take away, Done how many are gone.
	Total int `json:"total"`
	Done  int `json:"done"`
	// Left is how many could not be taken away.
	Left int `json:"left"`
	// Failures are those, with the reason; on a single host only.
	Failures []PathFailure `json:"failures,omitempty"`
	// Trash is the folder on the host that they went to.
	Trash string `json:"trash,omitempty"`
}

// PathFailure is a path that stayed.
type PathFailure struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

func (s *Service) registerRemovePaths() {
	s.DeletePaths = define(s, Spec{
		Name: "fs_delete_many", Action: authz.FilesDelete, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive,
		RateLimited: true, Audit: fileAudit("file.delete_many"),
	}, func(ctx context.Context, c *Call, req *RemovePathsRequest) (*BulkTaskView, error) {
		return s.removePaths(ctx, c, bulkKindFileDelete, req)
	})
	s.TrashPaths = define(s, Spec{
		Name: "fs_trash", Action: authz.FilesWrite, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive,
		RateLimited: true, Audit: fileAudit("file.trash"),
	}, func(ctx context.Context, c *Call, req *RemovePathsRequest) (*BulkTaskView, error) {
		return s.removePaths(ctx, c, bulkKindFileTrash, req)
	})
}

func (s *Service) removePaths(ctx context.Context, c *Call, kind string, req *RemovePathsRequest) (*BulkTaskView, error) {
	c.setMeta("paths", len(req.Paths))
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	if len(req.Paths) == 0 || len(req.Paths) > maxRemovedPaths {
		return nil, Errorf(apierror.CodeInvalidArgument, "paths must name 1 to %d files or folders", maxRemovedPaths)
	}
	for _, p := range req.Paths {
		if n := baseName(p); n == "" || n == "." || n == ".." {
			return nil, Errorf(apierror.CodeInvalidArgument, "%q names no file or folder", p)
		}
	}
	raw, err := json.Marshal(removedPaths{Paths: req.Paths, Recursive: req.Recursive})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store task", Err: err}
	}
	key := "paths/" + sha256Hex([]byte(c.Caller.UserID+"\n"+string(raw)))
	if req.RetryOf == "" { // A second click gets the task of the first.
		running, err := s.db.BulkTasks().Pushing(ctx, kind, key, c.Host.ID)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "read tasks", Err: err}
		}
		if len(running) > 0 {
			c.setMeta("task_id", running[0])
			return s.bulkTaskNow(ctx, storage.AllHosts(), running[0])
		}
	}
	return s.startStoredTask(ctx, c, &BulkRequest{}, &storage.BulkTask{
		Kind: kind, Title: TruncateForAudit(removalTitle(req.Paths), 256), BuildKey: key, RetryOf: req.RetryOf, RetryOnce: true,
	}, json.RawMessage(raw), taskHosts([]*storage.Host{c.Host}))
}

func (b *BulkTasks) removeKind(kind string) bulkKind {
	k := bulkKind{action: authz.FilesDelete, hostUser: HostUserRuns, category: storage.CategoryFile, cancel: (*Service).stopTask, retryKnown: true}
	if kind == bulkKindFileTrash {
		k.action = authz.FilesWrite
	}
	k.prepare = func(_ context.Context, t *storage.BulkTask, _ string) (*bulkWork, error) {
		var req removedPaths
		if json.Unmarshal([]byte(t.Request), &req) != nil || len(req.Paths) == 0 {
			return nil, errors.New("bad list of paths")
		}
		return &bulkWork{
			timeout: removeLimit,
			run: func(ctx context.Context, h *storage.Host, as authz.HostUser, progress func(string)) bulkOutcome {
				r := &pathRemoval{b: b, task: t, req: &req, host: h, as: as}
				return r.run(ctx, progress)
			},
		}, nil
	}
	return k
}

// pathRemoval takes the paths of a task away.
type pathRemoval struct {
	b    *BulkTasks
	task *storage.BulkTask
	req  *removedPaths
	host *storage.Host
	as   authz.HostUser
	did  PathsRemoved
}

func (r *pathRemoval) run(ctx context.Context, progress func(string)) bulkOutcome {
	r.did.Total = len(r.req.Paths)
	var told, asked time.Time
	allowed := time.Now() // admit just did
	for i := range r.req.Paths {
		if stop := r.stop(ctx, &asked, &allowed); stop != nil {
			stop.result = r.result()
			return *stop
		}
		if err := r.takeAway(ctx, i); err != nil {
			return r.broken(err)
		}
		if time.Since(told) >= removeProgressEvery {
			told = time.Now()
			progress(r.result())
		}
	}
	out := bulkOutcome{state: storage.BulkSucceeded, result: r.result()}
	if r.did.Left > 0 {
		out.state, out.code = storage.BulkFailed, bulkCodeSomeLeft
		out.err = fmt.Sprintf("%d of %d stayed: %s: %s", r.did.Left, r.did.Total, r.did.Failures[0].Path, r.did.Failures[0].Error)
	}
	return out
}

// stop is why the rest stays, or nil: the server stops, the time is over,
// somebody cancelled, or who started it may no longer do it. asked and allowed
// are when it last looked. What is done until then is known exactly, so that a
// retry can go on from there.
func (r *pathRemoval) stop(ctx context.Context, asked, allowed *time.Time) *bulkOutcome {
	switch {
	case r.b.Drain.Draining():
		return bulkCancelled(bulkCodeServerStopped, "the server stopped")
	case ctx.Err() != nil:
		return bulkCancelled(bulkCodeTimeout, "it took too long")
	}
	if time.Since(*asked) >= r.b.stopLook {
		*asked = time.Now()
		if yes, err := r.b.db.BulkTasks().AskedToStop(ctx, r.task.ID); err == nil && yes {
			return bulkCancelled(bulkCodeCancelled, "cancelled")
		}
	}
	if time.Since(*allowed) >= r.b.recheck {
		*allowed = time.Now()
		// What could not be looked up is asked again the next time.
		if _, _, no := r.b.admit(ctx, r.task, &storage.BulkTaskHost{HostID: r.host.ID, AgentID: r.host.AgentID}); no != nil && no.state == storage.BulkCancelled {
			return no
		}
	}
	return nil
}

// stopTask has the work of t stop at its next step.
func (s *Service) stopTask(ctx context.Context, t *storage.BulkTask, by string) error {
	return s.db.BulkTasks().AskToStop(ctx, t.ID, by, time.Now())
}

// takeAway asks the host to take the i-th path away and notes what became of
// it; an error when the host could not be asked.
func (r *pathRemoval) takeAway(ctx context.Context, i int) error {
	p, at := r.req.Paths[i], time.Now()
	req := &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Delete{Delete: &v2pb.DeleteRequest{Path: p, Recursive: r.req.Recursive}}}
	row := map[string]any{"path": p, "recursive": r.req.Recursive}
	if r.task.Kind == bulkKindFileTrash {
		to := r.inTrash(ctx, p, at.UnixMilli(), i)
		req = &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Rename{Rename: &v2pb.RenameRequest{From: p, To: to}}}
		row = map[string]any{"from": p, "to": to}
	}
	said, err := r.ask(ctx, req)
	if said != "" && r.task.RetryOf != "" && noSuchFile(said) {
		said = "" // It stayed the first time and is gone now, as was wanted.
	}
	r.record(row, at, said, err)
	switch {
	case err != nil:
		return err
	case said == "":
		r.did.Done++
	default:
		r.did.Left++
		r.did.Failures = append(r.did.Failures, PathFailure{Path: p, Error: TruncateForAudit(said, 300)})
	}
	return nil
}

// inTrash is where p goes, in a folder that is there then. The time and the
// place in the list make it a name of its own.
func (r *pathRemoval) inTrash(ctx context.Context, p string, ms int64, i int) string {
	trash := trashOf(p)
	if r.did.Trash != trash {
		r.did.Trash = trash
		// Should this fail, the move says why.
		_, _ = r.ask(ctx, &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Mkdir{Mkdir: &v2pb.MkdirRequest{Path: trash, Mode: 0o700, Mkdirs: true}}})
	}
	return fmt.Sprintf("%s%s%d-%d-%s", trash, separator(p), ms, i, strings.ReplaceAll(baseName(p), `\`, "_"))
}

// broken is the outcome when the host could not be asked. "Offline" and "not
// sent" would say that nothing was done.
func (r *pathRemoval) broken(err error) bulkOutcome {
	out := callFailed(r.host.AgentID, err)
	if r.did.Done+r.did.Left > 0 {
		if out.state != storage.BulkUnknown {
			_, noPlugin := errors.AsType[*core.PluginMissingError](err)
			if out.state == storage.BulkOffline || out.code == bulkCodeNotSent && !noPlugin {
				out.code, out.err = bulkCodeConnectionLost, "the connection to the host was lost"
			} else {
				out.code, out.err = bulkCodeSomeLeft, err.Error()
			}
			out.state = storage.BulkFailed
		}
		out.result = r.result()
	}
	return out
}

func (r *pathRemoval) result() string {
	raw, _ := json.Marshal(r.did)
	return string(raw)
}

// ask sends req to the host: what the agent has against it, or why there is no
// answer.
func (r *pathRemoval) ask(ctx context.Context, req *v2pb.RpcRequest) (string, error) {
	resp, err := core.CallAgentRPC(ctx, r.b.links, r.as, r.host.AgentID, req)
	if err != nil {
		return "", err
	}
	if resp.GetError() != "" {
		return resp.GetError(), nil
	}
	return resp.GetDelete().GetError() + resp.GetRename().GetError(), nil
}

// record writes the row of one path, as for one that is deleted or renamed
// alone.
func (r *pathRemoval) record(meta map[string]any, at time.Time, said string, err error) {
	dur := time.Since(at).Milliseconds()
	in := activity.Input{
		Category: storage.CategoryFile, Action: "file.delete", ProjectID: &r.task.ProjectID,
		TargetType: "agent", TargetID: r.host.AgentID, DurationMs: &dur, At: at.UTC(),
		Outcome: storage.OutcomeSuccess, Error: TruncateForAudit(said, shortTextBytes),
	}
	if r.task.Kind == bulkKindFileTrash {
		in.Action = "file.rename"
	}
	if err != nil {
		in.Error = err.Error()
	}
	if in.Error != "" {
		in.Outcome = storage.OutcomeError
	}
	setActor(&in, taskCreator(r.task))
	meta["task_id"] = r.task.ID
	in.Meta = meta
	activity.Record(in)
}

// driveOf is the drive of a path on Windows, such as "C:", or "".
func driveOf(p string) string {
	if len(p) > 1 && p[1] == ':' && (p[0]|0x20) >= 'a' && (p[0]|0x20) <= 'z' {
		return p[:2]
	}
	return ""
}

func separator(p string) string {
	if driveOf(p) != "" {
		return `\`
	}
	return "/"
}

// trashOf is the folder that p is moved to. The agent has no trash of its own,
// and a move does not leave a drive.
func trashOf(p string) string {
	if d := driveOf(p); d != "" {
		return d + `\.platypus-trash`
	}
	return "/tmp/.platypus-trash"
}

// baseName is the last part of a path of a host.
func baseName(p string) string {
	seps := "/"
	if d := driveOf(p); d != "" {
		p, seps = p[len(d):], `/\`
	}
	p = strings.TrimRight(p, seps)
	return p[strings.LastIndexAny(p, seps)+1:]
}

// removalTitle is the only path, or how many there are and the folder that all
// of them are in, such as "100 in /srv/uploads/".
func removalTitle(paths []string) string {
	common := paths[0]
	if len(paths) == 1 {
		return common
	}
	for _, p := range paths[1:] {
		n := 0
		for n < min(len(common), len(p)) && common[n] == p[n] {
			n++
		}
		common = common[:n]
	}
	return fmt.Sprintf("%d in %s", len(paths), common[:strings.LastIndex(common, separator(common))+1])
}

func pathsRemovedOf(h *storage.BulkTaskHost) *PathsRemoved {
	var r PathsRemoved
	if h.Result == "" || json.Unmarshal([]byte(h.Result), &r) != nil {
		return nil
	}
	return &r
}

// retryRemoval starts a task for the paths that t left: those that stayed, and
// those that it did not get to.
func (s *Service) retryRemoval(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var task removedPaths
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &task) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	hosts, err := s.db.BulkTasks().Hosts(ctx, storage.AllHosts(), t.ID, storage.BulkHostFilter{})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read task", Err: err}
	}
	if hosts[0].State == storage.BulkUnknown {
		// Another file may have the name of one that is gone.
		return nil, Errorf(apierror.CodeConflict, "it is not known which files are gone; choose again in their folder what is left")
	}
	paths := task.Paths
	if did := pathsRemovedOf(hosts[0]); did != nil {
		paths = nil
		for _, f := range did.Failures {
			paths = append(paths, f.Path)
		}
		paths = append(paths, task.Paths[min(did.Done+did.Left, len(task.Paths)):]...)
	}
	op := s.DeletePaths
	if t.Kind == bulkKindFileTrash {
		op = s.TrashPaths
	}
	return op.Do(ctx, caller, &RemovePathsRequest{
		HostTarget: HostTarget{Project: t.ProjectID, AgentID: agents[0]}, Paths: paths, Recursive: task.Recursive, RetryOf: t.ID,
	})
}
