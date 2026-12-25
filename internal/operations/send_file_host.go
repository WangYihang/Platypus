package operations

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The kinds that send a file to hosts. Their stored request is a sentFile, a
// host's result a FileChange.
const (
	bulkKindFileSend    = "file_send"
	bulkKindFileRestore = "file_restore"
)

// Codes of a host that got no file, besides those of the agent's upload.
const (
	bulkCodeNeedsUpgrade  = "needs_agent_upgrade"
	bulkCodeNoFolder      = "no_folder"
	bulkCodeNotAFile      = "not_a_file"
	bulkCodeNoOwner       = "no_owner"
	bulkCodeOpenFolder    = "open_folder"
	bulkCodeNoCopy        = "no_copy"
	bulkCodeCopiesBlocked = storage.BulkCodeCopiesBlocked
	bulkCodeTargetChanged = "target_changed"
	bulkCodeCopyLost      = "copy_lost"
)

const (
	// sendFileLimit is for the largest file over a slow line.
	sendFileLimit = 30 * time.Minute
	// sendScriptLimit is for reading a large old file.
	sendScriptLimit = 5 * time.Minute
	// sendUndoLimit is for leaving nothing behind after a failure.
	sendUndoLimit = 30 * time.Second
	// sendKeepSeconds is for the parts of a server that stopped; it does not go
	// on with them. The agent adds a day before it deletes them.
	sendKeepSeconds = 600
)

//go:embed send_file.sh
var sendFileScript string

// sentFile is the stored request of a task that sends a file.
type sentFile struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Owner  string `json:"owner,omitempty"`
	Mode   string `json:"mode,omitempty"`
	// Of is the task to undo.
	Of string `json:"of,omitempty"`
}

// FileChange is what a task that sends a file did on a host.
type FileChange struct {
	// State is replaced, new (there was none), same (nothing was changed) or
	// restored.
	State string `json:"state" enums:"replaced,new,same,restored"`
	// Path is the file itself, where the path that was asked for is a link.
	Path string `json:"path"`
	// Copy is the old file.
	Copy string `json:"copy,omitempty"`
	// SHA256 is of the file that is there now, OldSHA256 of the copy.
	SHA256    string `json:"sha256"`
	OldSHA256 string `json:"old_sha256,omitempty"`
}

func fileChangeOf(h *storage.BulkTaskHost) *FileChange {
	var c FileChange
	if h.Result == "" || json.Unmarshal([]byte(h.Result), &c) != nil {
		return nil
	}
	return &c
}

// with is o with what was done on the host.
func (o bulkOutcome) with(c *FileChange) bulkOutcome {
	if raw, err := json.Marshal(c); err == nil {
		o.result = string(raw)
	}
	return o
}

func (b *BulkTasks) fileKind() bulkKind {
	return bulkKind{
		action: authz.FilesWrite, category: storage.CategoryFile,
		prepare: func(ctx context.Context, t *storage.BulkTask, _ string) (*bulkWork, error) {
			var task sentFile
			if err := json.Unmarshal([]byte(t.Request), &task); err != nil {
				return nil, errors.New("bad file request")
			}
			if t.Kind == bulkKindFileRestore {
				return b.restoreWork(ctx, &task)
			}
			return &bulkWork{
				timeout: sendFileLimit + 2*sendUndoLimit,
				run: func(ctx context.Context, h *storage.Host, _ authz.HostUser, progress func(string)) bulkOutcome {
					return b.sendTo(ctx, &hostSend{b: b, task: &task, key: t.BuildKey, host: h, id: uuid.NewString(), progress: progress})
				},
			}, nil
		},
	}
}

func (b *BulkTasks) restoreWork(ctx context.Context, task *sentFile) (*bulkWork, error) {
	rows, err := b.db.BulkTasks().Hosts(ctx, storage.AllHosts(), task.Of, storage.BulkHostFilter{})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNotNow, err)
	}
	of := map[string]*FileChange{}
	for _, h := range rows {
		of[h.HostID] = fileChangeOf(h)
	}
	return &bulkWork{
		timeout: sendScriptLimit + time.Minute,
		run: func(ctx context.Context, h *storage.Host, _ authz.HostUser, _ func(string)) bulkOutcome {
			c := of[h.ID]
			if c == nil || c.Copy == "" {
				return updateFailed(bulkCodeCopyLost, "there is no copy to go back to")
			}
			_, failed, err := b.sendScript(ctx, h, "restore", c.Path, c.SHA256, c.Copy, c.OldSHA256)
			switch {
			case err != nil:
				return callFailed(h.AgentID, err)
			case failed != nil:
				return *failed
			}
			return bulkOutcome{state: storage.BulkSucceeded}.with(&FileChange{State: "restored", Path: c.Path, SHA256: c.OldSHA256})
		},
	}, nil
}

// sendFailures are the exit codes of send_file.sh.
var sendFailures = map[int32]bulkOutcome{
	40: {code: bulkCodeNoFolder, err: "the folder does not exist"},
	41: {code: bulkCodeNotAFile, err: "the target is not a file that can be replaced"},
	42: {code: bulkCodeNoOwner, err: "the owner does not exist"},
	43: {code: bulkCodeOpenFolder, err: "owner and mode are not set in a folder that others than root can write"},
	44: {code: bulkCodeNoCopy, err: "the old file could not be kept"},
	45: {code: bulkCodeTargetChanged, err: "the file was changed"},
	47: {code: bulkCodeCopiesBlocked, err: "the folder for the old files cannot be used"},
	46: {code: bulkCodeCopyLost, err: "the copy is gone or was changed"},
	69: {code: bulkCodeUnsupported, err: "a tool is missing on the host"},
	77: {code: bulkCodeNotRoot, err: "the agent does not run as root, so it cannot set the owner"},
}

// sendScript runs a step of send_file.sh and returns the fields it answered;
// an outcome when it refused, an error when there was no answer.
func (b *BulkTasks) sendScript(ctx context.Context, h *storage.Host, args ...string) ([]string, *bulkOutcome, error) {
	// The kind refuses whom a role gives a user of the hosts.
	ex, err := b.shell(ctx, authz.AsAgent(), h.AgentID, sendScriptLimit, append([]string{sendFileScript, "platypus-file"}, args...)...)
	if refused, ok := errors.AsType[*agentRefusal](err); ok {
		out := updateFailed(bulkCodeAgentError, refused.Error())
		return nil, &out, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if ex.ExitCode == 0 {
		return append(strings.Split(strings.TrimRight(string(ex.Stdout), "\n"), "\t"), "", "", "", ""), nil, nil
	}
	wrote := TruncateForAudit(strings.ToValidUTF8(strings.TrimSpace(string(ex.Stderr)), "?"), 300)
	out := updateFailed(bulkCodeExitNonzero, fmt.Sprintf("exit status %d: %s", ex.ExitCode, wrote))
	if known, ok := sendFailures[ex.ExitCode]; ok {
		out = updateFailed(known.code, strings.TrimSuffix(known.err+": "+wrote, ": "))
	}
	return nil, &out, nil
}

// hostSend is a file on its way to one host.
type hostSend struct {
	b     *BulkTasks
	task  *sentFile
	key   string
	host  *storage.Host
	files *HostFiles
	// id is of the upload.
	id string
	// at is what is there.
	at fileThere
	// owner is the one to set, nil for that of the old file.
	owner    *v2pb.FileUploadOwner
	progress func(result string)
}

// fileThere is what the script found: the file itself, the owner to set, and
// the checksum, owner and mode of the old file, "" when there is none.
type fileThere struct{ path, owner, sum, ownerNow, modeNow string }

// sendTo replaces the file on a host, or leaves everything as it was.
func (b *BulkTasks) sendTo(ctx context.Context, s *hostSend) bulkOutcome {
	if s.files = uploadsTo(b.links, s.host); s.files == nil {
		return callFailed(s.host.AgentID, &core.ErrAgentNotConnected{AgentID: s.host.AgentID})
	}
	if !takesParts(s.host) {
		return updateFailed(bulkCodeNeedsUpgrade, sendNeedsUpgrade)
	}
	sending, cancel := context.WithTimeout(ctx, sendFileLimit)
	defer cancel()
	if out := s.look(sending); out != nil {
		return *out
	}
	done := &FileChange{State: "same", Path: s.at.path, SHA256: s.task.SHA256}
	if s.same() {
		return bulkOutcome{state: storage.BulkSucceeded}.with(done)
	}
	chain, err := s.upload(sending)
	if err != nil {
		s.undo(ctx, "")
		return s.notChanged(err)
	}
	done.State = "new"
	if s.at.sum != "" {
		var out *bulkOutcome
		if done.Copy, out = s.keep(sending); out != nil {
			s.undo(ctx, done.Copy)
			return *out
		}
		done.State, done.OldSHA256 = "replaced", s.at.sum
		// Should the server stop now, the way back is known.
		s.progress(bulkOutcome{}.with(done).result)
	}
	if out := s.finish(ctx, sending, chain, done); out != nil {
		return *out
	}
	return bulkOutcome{state: storage.BulkSucceeded}.with(done)
}

func (s *hostSend) look(ctx context.Context) *bulkOutcome {
	f, failed, err := s.b.sendScript(ctx, s.host, "look", s.task.Path, s.task.Owner, s.task.Mode)
	switch {
	case failed != nil:
		return failed
	case err != nil:
		out := s.notChanged(err)
		return &out
	case !utf8.ValidString(f[1]) || !strings.HasPrefix(f[1], "/"):
		out := updateFailed(bulkCodeNotAFile, "the name of the file cannot be read")
		return &out
	}
	s.at = fileThere{path: f[1], owner: f[2], sum: f[3]}
	s.at.ownerNow, s.at.modeNow, _ = strings.Cut(f[4], " ")
	if s.at.owner == "" {
		return nil
	}
	uid, gid, _ := strings.Cut(s.at.owner, ":")
	u, err1 := strconv.ParseUint(uid, 10, 32)
	g, err2 := strconv.ParseUint(gid, 10, 32)
	// The highest number means "leave it" to the system.
	if err1 != nil || err2 != nil || max(u, g) == math.MaxUint32 {
		out := updateFailed(bulkCodeNoOwner, "there is no owner "+s.at.owner)
		return &out
	}
	s.owner = &v2pb.FileUploadOwner{Uid: uint32(u), Gid: uint32(g)}
	return nil
}

func (s *hostSend) same() bool {
	mode := func(m string) string { return strings.TrimLeft(m, "0") }
	return s.at.sum == s.task.SHA256 &&
		(s.at.owner == "" || s.at.owner == s.at.ownerNow) &&
		(s.task.Mode == "" || mode(s.task.Mode) == mode(s.at.modeNow))
}

// keptBody is a kept file. Its reads end with the context it was opened with.
type keptBody struct{ r io.Reader }

func (b keptBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = &Error{Kind: apierror.CodeUnavailable, Msg: "the kept file cannot be read now: " + err.Error(), Err: err}
	}
	return n, err
}

func (keptBody) Stop() {}

// upload brings the whole file to the host, under a name of its own.
func (s *hostSend) upload(ctx context.Context) ([]byte, error) {
	file, _, err := s.b.openHeld(ctx, s.key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	var mode *uint32
	if s.task.Mode != "" {
		m, _ := strconv.ParseUint(s.task.Mode, 8, 32) // SendFileRequest.check
		mode = proto.Uint32(uint32(m))
	}
	if _, err := uploadStep(ctx, s.files, &v2pb.FileUploadRequest{UploadId: s.id, Step: &v2pb.FileUploadRequest_Open{Open: &v2pb.FileUploadOpen{
		Path: s.at.path, Size: s.task.Size, PartSize: UploadPartSize, Replace: s.at.sum != "", KeepSeconds: sendKeepSeconds,
		Exact: true, Owner: s.owner, SetMode: mode,
	}}}); err != nil {
		return nil, err
	}
	h, chain := sha256.New(), make([]byte, sha256.Size)
	body := keptBody{io.TeeReader(file, h)}
	for off := int64(0); off < s.task.Size; off += UploadPartSize {
		sum, err := sendUploadPart(ctx, s.files, uploadPart{id: s.id, offset: off, size: min(UploadPartSize, s.task.Size-off)}, body)
		if err != nil {
			return nil, err
		}
		chain = nextChain(chain, sum)
	}
	if hex.EncodeToString(h.Sum(nil)) != s.task.SHA256 {
		return nil, fmt.Errorf("%w: its content changed", errHeldGone)
	}
	return chain, nil
}

// keep gives the old file a second name and returns it.
func (s *hostSend) keep(ctx context.Context) (string, *bulkOutcome) {
	stamp := time.Now().UTC().Format("20060102-150405")
	f, failed, err := s.b.sendScript(ctx, s.host, "keep", s.at.path, s.at.sum, stamp)
	switch {
	case failed != nil:
		return "", failed
	case err != nil:
		// It may have been made: undo takes it away.
		i := strings.LastIndexByte(s.at.path, '/')
		out := s.notChanged(err)
		return fmt.Sprintf("%s/.platypus/%s.%s~", s.at.path[:i], s.at.path[i+1:], stamp), &out
	}
	return f[1], nil
}

// finish gives the new file its name. nil: it has it.
func (s *hostSend) finish(ctx, sending context.Context, chain []byte, done *FileChange) *bulkOutcome {
	_, err := uploadStep(sending, s.files, finishStep(s.id, chain, false))
	if err == nil {
		return nil
	}
	if replyCode(err) == "" {
		// Only the answer may be lost.
		switch gone := abortUpload(ctx, s.files, s.id); {
		case replyCode(gone) == "finished":
			return nil
		case gone != nil:
			out := bulkOutcome{state: storage.BulkUnknown, code: bulkCodeNoReply, err: err.Error()}.with(done)
			return &out
		}
	}
	s.undo(ctx, done.Copy)
	out := s.notChanged(err)
	return &out
}

// undo leaves nothing of an upload that did not finish.
func (s *hostSend) undo(ctx context.Context, copied string) {
	ctx, cancel := context.WithTimeout(ctx, sendUndoLimit)
	defer cancel()
	_ = abortUpload(ctx, s.files, s.id) // the agent deletes it later by itself
	if copied == "" {
		return
	}
	if _, failed, err := s.b.sendScript(ctx, s.host, "drop", s.at.path, copied); failed != nil || err != nil {
		log.L.WarnContext(ctx, "bulk_task.copy_left", "agent_id", s.host.AgentID)
	}
}

// notChanged is the outcome of a failure that left the file as it was.
func (s *hostSend) notChanged(err error) bulkOutcome {
	switch code := replyCode(err); code {
	case "":
	case "unsupported_type":
		return updateFailed(bulkCodeNeedsUpgrade, sendNeedsUpgrade)
	case "target_exists": // made since look
		return updateFailed(bulkCodeTargetChanged, err.Error())
	case "target_unsupported", "broken_link":
		return updateFailed(bulkCodeNotAFile, err.Error())
	default:
		return updateFailed(code, err.Error())
	}
	if errors.Is(err, errHeldGone) {
		return updateFailed("file_gone", err.Error())
	}
	out := callFailed(s.host.AgentID, err)
	if out.state == storage.BulkUnknown {
		out.state = storage.BulkFailed
		out.err = "nothing was changed: " + out.err
	}
	return out
}
