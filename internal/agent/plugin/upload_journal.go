package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/runas"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	uploadKeepDefault = 7 * 24 * time.Hour
	uploadKeepMax     = 90 * 24 * time.Hour
	// uploadKeepExtra is how much longer than the server the agent keeps
	// an upload, so that the server is the one to say "expired".
	uploadKeepExtra     = 24 * time.Hour
	uploadSweepInterval = time.Hour
)

// upload is one journal entry, <uploads>/<id>.json: what the agent must
// know to go on with an upload, or to clean it up, after a restart.
type upload struct {
	ID       string `json:"id"`
	User     string `json:"user,omitempty"` // of the host who writes; "" is the agent
	Path     string `json:"path"`           // as asked for
	Target   string `json:"target"`
	PartFile string `json:"part_file"`
	PartID   string `json:"part_id,omitempty"` // fileID of PartFile
	Size     int64  `json:"size"`
	PartSize int64  `json:"part_size"`
	Mode     uint32 `json:"mode"`
	KeepSecs int64  `json:"keep_secs"`
	// Exact, SetOwner and SetMode: see FileUploadOpen.
	Exact    bool          `json:"exact,omitempty"`
	SetOwner *fileOwnerIDs `json:"set_owner,omitempty"`
	SetMode  *uint32       `json:"set_mode,omitempty"`
	// Seen is the target the user agreed to create or replace.
	Seen targetInfo `json:"seen"`
	// Checked is the part file whose checksum was right.
	Checked *checkedFile `json:"checked,omitempty"`
	// Renaming is set just before the rename and Done after it.
	Renaming bool `json:"renaming,omitempty"`
	Done     bool `json:"done,omitempty"`
}

type fileOwnerIDs struct {
	UID uint32 `json:"uid"`
	GID uint32 `json:"gid"`
}

// targetInfo tells whether the file under the target's name changed.
type targetInfo struct {
	Exists bool   `json:"exists"`
	Size   int64  `json:"size"`
	MTime  int64  `json:"mtime"`
	ID     string `json:"id,omitempty"`
}

type checkedFile struct {
	Chain []byte `json:"chain"`
	MTime int64  `json:"mtime"`
}

func (t targetInfo) proto() *v2pb.FileUploadTarget {
	return &v2pb.FileUploadTarget{Exists: t.Exists, Size: t.Size, MtimeUnixNano: t.MTime}
}

func (r *Registry) uploadFile(id string) string {
	return filepath.Join(r.paths.UploadsDir(), id+".json")
}

// checkUser refuses to go on with an upload as another user of the host.
func (u *upload) checkUser(ctx context.Context) error {
	if now := userName(ctx); now != u.User {
		return uploadErr("denied", "this upload began as another user of the host")
	}
	return nil
}

func (r *Registry) loadUpload(id string) (*upload, error) {
	var (
		b   []byte
		err error
	)
	runas.AsAgent(func() { b, err = os.ReadFile(r.uploadFile(id)) })
	if errors.Is(err, fs.ErrNotExist) {
		return nil, uploadErr("unknown_upload", "no such upload on this host")
	}
	if err != nil {
		return nil, err
	}
	u := &upload{}
	if err := json.Unmarshal(b, u); err != nil {
		return nil, err
	}
	return u, nil
}

// saveUpload replaces the entry in one step. It is flushed to disk: a
// part file without an entry would never be deleted.
func (r *Registry) saveUpload(u *upload) (err error) {
	runas.AsAgent(func() { err = r.writeUpload(u) })
	return err
}

func (r *Registry) writeUpload(u *upload) error {
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	dir := r.paths.UploadsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), r.uploadFile(u.ID))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	syncDir(dir)
	return nil
}

func (r *Registry) uploads() []*upload {
	var (
		entries []fs.DirEntry
		err     error
	)
	runas.AsAgent(func() { entries, err = os.ReadDir(r.paths.UploadsDir()) })
	if err != nil {
		return nil // none yet
	}
	var out []*upload
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		u, err := r.loadUpload(id)
		if err != nil {
			log.L.Warn("upload.journal_unreadable", "upload_id", id, "error", err.Error())
			continue
		}
		out = append(out, u)
	}
	return out
}

// DropUploads deletes the part files of all unfinished uploads, and returns
// those that it could not delete.
func (r *Registry) DropUploads() (left []string) {
	for _, u := range r.uploads() {
		if err := r.dropUpload(u); err != nil {
			left = append(left, u.PartFile)
		}
	}
	return left
}

// dropUpload deletes the part file, if it is still the agent's own, and
// then the entry. The entry stays when the part file cannot be deleted. It
// stays for the clean-up too while a link is in place of the folder.
func (r *Registry) dropUpload(u *upload) error {
	err := u.removePart()
	if leadsElsewhere(err) {
		if time.Since(r.lastActive(u)) < uploadKeepMax {
			return nil
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	runas.AsAgent(func() { err = os.Remove(r.uploadFile(u.ID)) })
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (u *upload) removePart() error {
	// Its random name tells enough where a folder cannot be checked.
	d, err := openUploadDir(u.PartFile, func(string) bool { return true })
	if err != nil {
		return err
	}
	defer d.Close()
	name := filepath.Base(u.PartFile)
	info, err := d.lstat(name)
	if err != nil || !u.owns(d, info) {
		return err
	}
	return d.remove(name)
}

// owns reports whether info, of a file in d, is the part file the agent
// created.
func (u *upload) owns(d *uploadDir, info fs.FileInfo) bool {
	return info.Mode().IsRegular() && (u.PartID == "" || d.fileID(info) == u.PartID)
}

// lastActive is when the upload last got a part, or its entry changed.
func (r *Registry) lastActive(u *upload) time.Time {
	var last time.Time
	for _, p := range []string{r.uploadFile(u.ID), u.PartFile} {
		if info, err := os.Lstat(p); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

// RunUploadCleanup deletes expired uploads now and every hour until ctx
// ends. It needs no server: the host may have been removed from it.
func (r *Registry) RunUploadCleanup(ctx context.Context) {
	t := time.NewTicker(uploadSweepInterval)
	defer t.Stop()
	for {
		r.cleanUploads(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (r *Registry) cleanUploads(now time.Time) {
	for _, u := range r.uploads() {
		release, free := r.writers.tryAcquire(u.ID)
		if !free {
			continue
		}
		if keep := time.Duration(u.KeepSecs) * time.Second; now.Sub(r.lastActive(u)) > keep+uploadKeepExtra {
			err := r.dropUpload(u)
			log.L.Info("upload.expired", "upload_id", u.ID, "path", u.Target, "error", err)
		}
		release()
	}
}
