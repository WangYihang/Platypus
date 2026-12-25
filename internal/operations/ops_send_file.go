package operations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// sendFileHosts and sendFileFailures: a wrong file reaches few hosts.
	sendFileHosts    = 5
	sendFileFailures = 1
	maxTargetPath    = 4096
)

// SendFileRequest writes a kept file to the same path on hosts.
type SendFileRequest struct {
	BulkRequest
	// FileID is a HeldFile of the caller.
	FileID string
	// Name is what the file is called where it comes from.
	Name string
	Path string
	// Owner (user or user:group) and Mode, when empty, stay as they are; a new
	// file is root's, 0644.
	Owner   string
	Mode    string
	RetryOf string
	// held is the file of the task to retry, instead of FileID.
	held string
}

func (s *Service) registerSendFile() {
	s.SendFile = define(s, Spec{
		Name: "files_send", Action: authz.FilesWrite, Reach: ReachHost, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryFile, Action: "file.send", Target: TargetProject},
	}, s.sendFile)
}

var (
	fileOwner = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._@\\-]{0,255}\$?(:[A-Za-z0-9._][A-Za-z0-9._@\\-]{0,255}\$?)?$`)
	fileMode  = regexp.MustCompile(`^0?[0-7]{3}$`)
)

func (r *SendFileRequest) check() error {
	bad := func(s string) bool { return strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) }
	switch {
	case r.Name == "" || len(r.Name) > maxUploadName || bad(r.Name) || strings.Contains(r.Name, "/"):
		return Errorf(apierror.CodeInvalidArgument, "name must be that of a file")
	case !strings.HasPrefix(r.Path, "/") || strings.HasSuffix(r.Path, "/") || len(r.Path) > maxTargetPath || bad(r.Path) || path.Clean(r.Path) == "/":
		return Errorf(apierror.CodeInvalidArgument, "path must be the full path of the file on the hosts")
	case r.Owner != "" && !fileOwner.MatchString(r.Owner):
		return Errorf(apierror.CodeInvalidArgument, "owner must be a user or user:group")
	case r.Mode != "" && !fileMode.MatchString(r.Mode):
		return Errorf(apierror.CodeInvalidArgument, "mode must be three octal digits, such as 0640")
	}
	return nil
}

func (s *Service) sendFile(ctx context.Context, c *Call, req *SendFileRequest) (*BulkTaskView, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	if err := req.check(); err != nil {
		return nil, err
	}
	task := sentFile{Name: req.Name, Path: path.Clean(req.Path), Owner: req.Owner}
	if task.Mode = req.Mode; len(req.Mode) == 3 {
		task.Mode = "0" + req.Mode
	}
	key, err := s.measureHeld(ctx, c, req, &task)
	if err != nil {
		return nil, err
	}
	hosts, unfit := linuxHosts(c, "only Linux hosts"), 0
	for _, h := range hosts {
		i := slices.IndexFunc(c.Hosts, func(v *storage.Host) bool { return v.ID == h.HostID })
		if h.State == "" && !takesParts(c.Hosts[i]) {
			h.State, h.Code, h.Error = storage.BulkFailed, bulkCodeNeedsUpgrade, sendNeedsUpgrade
		}
		if h.State != "" {
			unfit++
		}
	}
	c.setMeta("agents", len(hosts))
	c.setMeta("name", task.Name)
	c.setMeta("path", task.Path)
	c.setMeta("size", task.Size)
	c.setMeta("sha256", task.SHA256)
	req.MaxConcurrency = sendFileHosts
	return s.startStoredTask(ctx, c, &req.BulkRequest, &storage.BulkTask{
		Kind: bulkKindFileSend, Title: task.title(), BuildKey: key, RetryOf: req.RetryOf,
		// Those that cannot take it count as failed already, and stop nobody.
		StopAfter: sendFileFailures + unfit,
	}, task, hosts)
}

// TakesFiles reports whether SendFile can write to h.
func TakesFiles(h *storage.Host) bool { return h.OS == "linux" && takesParts(h) }

const sendNeedsUpgrade = plugincompat.NeedsUpgradePrefix + "missing feature " + plugincompat.FeatureFileUploadExact

func takesParts(h *storage.Host) bool {
	return plugincompat.Resolve(h.AgentSupport).HasFeature(plugincompat.FeatureFileUploadExact)
}

// measureHeld finds the file to send and fills its size and checksum in.
func (s *Service) measureHeld(ctx context.Context, c *Call, req *SendFileRequest, task *sentFile) (string, error) {
	gone := func(err error) error { return Errorf(apierror.CodeConflict, "%s; send it again", err) }
	if s.bulk == nil || s.bulk.Builds == nil {
		return "", Errorf(apierror.CodeNotConfigured, "the server has nowhere to keep files")
	}
	key := req.held
	if key == "" {
		id, err := uuid.Parse(req.FileID)
		if err != nil {
			return "", Errorf(apierror.CodeInvalidArgument, "file_id must be the id of a file that was given to the server")
		}
		key = heldKey(c.Resource.ProjectID, id.String())
		at, err := s.bulk.Builds.Stat(ctx, key)
		if err == nil && time.Since(at.ModTime) > heldUnused-heldMargin {
			// A task that took it keeps it for its own retries only.
			err = objstore.ErrNotExist
		}
		if errors.Is(err, objstore.ErrNotExist) {
			return "", gone(errHeldGone)
		}
	}
	file, by, err := s.bulk.openHeld(ctx, key)
	if err == nil {
		defer func() { _ = file.Close() }()
		if req.held == "" && by != c.Caller.UserID {
			return "", gone(errHeldGone)
		}
		h := sha256.New()
		task.Size, err = io.Copy(h, file)
		task.SHA256 = hex.EncodeToString(h.Sum(nil))
	}
	switch {
	case errors.Is(err, errHeldGone):
		return "", gone(err)
	case err != nil:
		return "", &Error{Kind: apierror.CodeUnavailable, Msg: "the kept file cannot be read now", Err: err}
	}
	return key, nil
}

// restoreFiles starts a task that puts back what of replaced.
func (s *Service) restoreFiles(ctx context.Context, c *Call, of *storage.BulkTask, req *RestoreBulkTaskRequest) (*BulkTaskView, error) {
	var task sentFile
	if json.Unmarshal([]byte(of.Request), &task) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read")
	}
	hosts, err := s.hostsToRestore(ctx, c.visible(), of, req.Agents, func(h *storage.BulkTaskHost) bool {
		f := fileChangeOf(h)
		return f != nil && f.Copy != ""
	})
	if err != nil {
		return nil, err
	}
	task.Of = of.ID
	c.setMeta("agents", len(hosts))
	c.setMeta("path", task.Path)
	return s.startStoredTask(ctx, c, &BulkRequest{Selector: of.Selector, MaxConcurrency: sendFileHosts},
		&storage.BulkTask{Kind: bulkKindFileRestore, Title: task.title(), RetryOf: req.RetryOf}, task, hosts)
}

func (s *Service) retryFileTask(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var task sentFile
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &task) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	if t.Kind == bulkKindFileRestore {
		return s.RestoreBulkTask.Do(ctx, caller, &RestoreBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: t.ProjectID, ID: task.Of}, Agents: agents, RetryOf: t.ID})
	}
	if time.Now().After(heldUntil(t)) {
		return nil, Errorf(apierror.CodeConflict, "%s; send it again", errHeldGone)
	}
	return s.SendFile.Do(ctx, caller, &SendFileRequest{
		BulkRequest: BulkRequest{Project: t.ProjectID, Agents: agents, Selector: t.Selector},
		Name:        task.Name, Path: task.Path, Owner: task.Owner, Mode: task.Mode, RetryOf: t.ID, held: t.BuildKey,
	})
}

func (f *sentFile) title() string { return fmt.Sprintf("%s → %s", f.Name, f.Path) }
