package operations

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The files that the server keeps to send them to many hosts. Each is
// encrypted with a key of its own before the first byte is stored; that key is
// at the start of the object, sealed with the key of the server.

const (
	// HeldFilesPrefix is where they are in the object store, by project.
	HeldFilesPrefix = "bulk-files/"
	// MaxHeldFile is the largest file, maxHeldBytes what a project may keep.
	MaxHeldFile  = 64 << 20
	maxHeldBytes = 1 << 30
	// heldAfterTask is how long a file stays after its task has ended, and
	// heldUnused how long one stays that no task took.
	heldAfterTask = 7 * 24 * time.Hour
	heldUnused    = time.Hour
	// heldMargin: a file is not taken any more this long before it is deleted.
	heldMargin = 10 * time.Minute
	// maxHeldHead bounds the first line of an object.
	maxHeldHead = 4 << 10
)

// errHeldGone: the server does not keep the file, or not any longer.
var errHeldGone = errors.New("the server no longer keeps the file")

// heldHead is the sealed start of a kept file.
type heldHead struct {
	Key string `json:"key"` // of the object, so that two cannot be swapped
	By  string `json:"by"`  // the user who sent it
	Age string `json:"age"` // the key of the content
}

// HoldFileRequest gives the server a file to send to hosts.
type HoldFileRequest struct {
	Project string
	Body    UploadBody
	// Size is how long Body is, when that is known.
	Size int64
}

func (r *HoldFileRequest) scope() Scope { return Scope{Project: r.Project} }

// HeldFile is a file that the server keeps.
type HeldFile struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// ExpiresAtMs is when it is deleted unless a task has taken it.
	ExpiresAtMs int64 `json:"expires_at_ms"`
}

func (s *Service) registerHeldFiles() {
	s.HoldFile = define(s, Spec{Name: "files_hold", Action: authz.FilesWrite, Reach: ReachNoHosts, SideEffect: Additive, RateLimited: true, Audit: transferAudit("file.hold")}, s.holdFile)
}

func (s *Service) holdFile(ctx context.Context, c *Call, req *HoldFileRequest) (*HeldFile, error) {
	if s.bulk == nil || s.bulk.Builds == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "the server has nowhere to keep files")
	}
	limit := int64(MaxHeldFile)
	if s.uploads != nil && s.uploads.policy != nil {
		if most := s.uploads.policy.UploadMaxBytes(); most > 0 {
			limit = min(limit, most)
		}
	}
	if req.Size > 0 {
		if req.Size > limit {
			return nil, Errorf(apierror.CodeTooLarge, "the file is larger than %d bytes", limit)
		}
		limit = req.Size
	}
	stored, err := s.bulk.reserveHeld(ctx, c.Resource.ProjectID, limit)
	if err != nil {
		return nil, err
	}
	defer stored()
	f := &HeldFile{ID: uuid.NewString(), ExpiresAtMs: time.Now().Add(heldUnused - heldMargin).UnixMilli()}
	body := &countedBody{r: req.Body, left: limit, limit: limit, h: sha256.New()}
	if err := s.bulk.hold(ctx, heldKey(c.Resource.ProjectID, f.ID), c.Caller.UserID, body, req.Body.Stop); err != nil {
		return nil, holdError(err)
	}
	f.Size, f.SHA256 = limit-body.left, hex.EncodeToString(body.h.Sum(nil))
	return f, nil
}

func holdError(err error) error {
	if known, ok := errors.AsType[*Error](err); ok {
		return known
	}
	if errors.Is(err, cryptobox.ErrKEKMissing) {
		return &Error{Kind: apierror.CodeNotConfigured, Msg: "files are kept encrypted; set " + cryptobox.EnvVar, Err: err}
	}
	return &Error{Kind: apierror.CodeInternal, Msg: "keep the file", Err: err}
}

func heldKey(projectID, id string) string { return HeldFilesPrefix + projectID + "/" + id }

// countedBody refuses more than limit bytes and sums what it read.
type countedBody struct {
	r           io.Reader
	left, limit int64
	h           hash.Hash
}

func (b *countedBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	_, _ = b.h.Write(p[:n])
	if b.left -= int64(n); b.left < 0 {
		return 0, Errorf(apierror.CodeTooLarge, "the file is larger than %d bytes", b.limit)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return n, bodyError(err)
	}
	return n, err
}

// hold stores body as key. When it returns, nothing reads body any more; stop
// ends a Read that waits.
func (b *BulkTasks) hold(ctx context.Context, key, userID string, body io.Reader, stop func()) error {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(heldHead{Key: key, By: userID, Age: id.String()})
	if err != nil {
		return err
	}
	nonce, sealed, err := cryptobox.Seal(raw)
	if err != nil {
		return err
	}
	pr, pw := io.Pipe()
	read := make(chan error, 1)
	go func() {
		err := encryptTo(pw, fmt.Sprintf("%x %x\n", nonce, sealed), id.Recipient(), body)
		read <- err // before Put can fail because of it
		_ = pw.CloseWithError(err)
	}()
	_, err = b.Builds.Put(ctx, key, pr, -1, objstore.PutOptions{ContentType: "application/octet-stream"})
	select {
	case fromBody := <-read:
		return cmp.Or(fromBody, err)
	default:
	}
	// The store gave up first.
	_ = pr.CloseWithError(err)
	stop()
	return cmp.Or(err, <-read)
}

func encryptTo(w io.Writer, head string, to age.Recipient, body io.Reader) error {
	if _, err := io.WriteString(w, head); err != nil {
		return err
	}
	enc, err := age.Encrypt(w, to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(enc, body); err != nil {
		return err
	}
	return enc.Close()
}

// openHeld reads the file kept as key, and who sent it. errHeldGone says that
// it never will.
func (b *BulkTasks) openHeld(ctx context.Context, key string) (io.ReadCloser, string, error) {
	if b.Builds == nil {
		return nil, "", errHeldGone
	}
	obj, _, err := b.Builds.Get(ctx, key, nil)
	switch {
	case errors.Is(err, objstore.ErrNotExist):
		return nil, "", errHeldGone
	case err != nil:
		return nil, "", fmt.Errorf("read the kept file: %w", err)
	}
	plain, by, err := decryptHeld(obj, key)
	if err != nil {
		_ = obj.Close()
		return nil, "", err
	}
	return struct {
		io.Reader
		io.Closer
	}{plain, obj}, by, nil
}

func decryptHeld(obj io.Reader, key string) (io.Reader, string, error) {
	br := bufio.NewReaderSize(obj, maxHeldHead)
	line, err := br.ReadSlice('\n')
	if err != nil {
		return nil, "", fmt.Errorf("read the kept file: %w", err)
	}
	a, c, _ := strings.Cut(strings.TrimSpace(string(line)), " ")
	nonce, err1 := hex.DecodeString(a)
	sealed, err2 := hex.DecodeString(c)
	var head heldHead
	raw, err := cryptobox.Open(nonce, sealed)
	if err := errors.Join(err1, err2, err); err != nil {
		return nil, "", fmt.Errorf("%w: its key cannot be opened", errHeldGone)
	}
	if json.Unmarshal(raw, &head) != nil || head.Key != key {
		return nil, "", fmt.Errorf("%w: it is another one", errHeldGone)
	}
	id, err := age.ParseHybridIdentity(head.Age)
	if err != nil {
		return nil, "", fmt.Errorf("%w: its key is damaged", errHeldGone)
	}
	plain, err := age.Decrypt(br, id)
	if err != nil {
		return nil, "", fmt.Errorf("%w: it is damaged", errHeldGone)
	}
	return plain, head.By, nil
}

// reserveHeld makes room for size bytes until stored is called; from then on
// they count as kept.
func (b *BulkTasks) reserveHeld(ctx context.Context, projectID string, size int64) (stored func(), err error) {
	add := func(n int64) int64 {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.arriving[projectID] += n; b.arriving[projectID] == 0 {
			delete(b.arriving, projectID)
		}
		return b.arriving[projectID]
	}
	// Before the look at what is kept: a file counts twice for a moment, and
	// never not at all.
	arriving := add(size)
	stored = func() { add(-size) }
	kept, err := b.heldBytes(ctx, projectID)
	switch {
	case err != nil:
		err = &Error{Kind: apierror.CodeUnavailable, Msg: "the kept files cannot be read now", Err: err}
	case kept+arriving > maxHeldBytes:
		err = Errorf(apierror.CodeConflict, "a project keeps at most %d MiB of files, and has %d MiB, with those on their way. A file goes %d days after its task ended, or after %d hour if no task took it",
			maxHeldBytes>>20, (kept+arriving-size)>>20, int(heldAfterTask.Hours()/24), int(heldUnused.Hours()))
	default:
		return stored, nil
	}
	stored()
	return nil, err
}

// heldBytes is how much is kept for a project.
func (b *BulkTasks) heldBytes(ctx context.Context, projectID string) (int64, error) {
	var n int64
	err := b.Builds.List(ctx, heldKey(projectID, ""), func(o objstore.Info) error {
		n += o.Size
		return nil
	})
	return n, err
}

// heldUntil is when the file of a finished task cannot be sent again.
func heldUntil(t *storage.BulkTask) time.Time {
	return time.UnixMilli(t.FinishedAt).Add(heldAfterTask - heldMargin)
}

// sweepHeld deletes the files whose time is over.
func (b *BulkTasks) sweepHeld(ctx context.Context, now time.Time) (int, error) {
	var keys []string
	if err := b.Builds.List(ctx, HeldFilesPrefix, func(o objstore.Info) error {
		if o.ModTime.Before(now.Add(-heldUnused)) {
			keys = append(keys, o.Key)
		}
		return nil
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, key := range keys {
		used, err := b.db.BulkTasks().HoldsFile(ctx, key, now.Add(-heldAfterTask))
		if err != nil {
			return n, err
		}
		if used {
			continue
		}
		if err := b.Builds.Delete(ctx, key); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func logSweep(ctx context.Context, what string, n int, err error) {
	if err != nil && ctx.Err() == nil {
		log.L.WarnContext(ctx, "bulk_task.sweep_failed", "what", what, "error", err.Error())
	} else if n > 0 {
		log.L.InfoContext(ctx, "bulk_task.removed", "what", what, "objects", n)
	}
}
