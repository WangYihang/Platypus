package storage_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

type uploadFixture struct {
	db    *storage.DB
	repo  *storage.FileUploadsRepo
	pid   string
	uid   string
	start time.Time
}

func newUploadFixture(t *testing.T) *uploadFixture {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	return &uploadFixture{db: db, repo: db.FileUploads(), pid: proj.ID, uid: admin.ID, start: time.UnixMilli(1_800_000_000_000).UTC()}
}

func (f *uploadFixture) create(t *testing.T, id string, maxOpen int) (*storage.FileTransfer, *storage.FileUpload, error) {
	t.Helper()
	ft := newRunningTransfer(f.pid, "h", f.uid)
	ft.ID, ft.Direction, ft.TotalBytes = id, storage.TransferDirectionUpload, 20
	u := &storage.FileUpload{FileName: "a.iso", PartSize: 10, Chain: "00", Keep: time.Hour}
	return ft, u, f.repo.Create(context.Background(), ft, u, maxOpen, f.start)
}

func (f *uploadFixture) mustCreate(t *testing.T, id string) (*storage.FileTransfer, *storage.FileUpload) {
	t.Helper()
	ft, u, err := f.create(t, id, 100)
	if err != nil {
		t.Fatal(err)
	}
	return ft, u
}

func want(t *testing.T, what string, got bool, err error, want bool) {
	t.Helper()
	if err != nil || got != want {
		t.Fatalf("%s = %v, %v; want %v", what, got, err, want)
	}
}

func TestFileUploads_Life(t *testing.T) {
	f, ctx := newUploadFixture(t), context.Background()
	ft, u := f.mustCreate(t, "u1")

	got, err := f.repo.Get(ctx, "u1")
	if err != nil || *got != *u {
		t.Fatalf("got %+v, %v; want %+v", got, err, u)
	}
	at := f.start.Add(time.Minute)
	ok, err := f.repo.Advance(ctx, u, 10, "aa", at)
	want(t, "advance", ok, err, true)
	ok, err = f.repo.Advance(ctx, u, 10, "aa", at)
	want(t, "the same part again", ok, err, false)
	u, _ = f.repo.Get(ctx, "u1")
	if u.Received != 10 || u.Chain != "aa" || u.LastActiveMs != at.UnixMilli() || u.ExpiresMs != at.Add(time.Hour).UnixMilli() {
		t.Fatalf("after a part: %+v", u)
	}
	if row, _ := f.db.FileTransfers().Get(ctx, "u1"); row.BytesTransferred != 10 || row.WireBytes != 10 {
		t.Fatalf("transfer row: %+v", row)
	}

	ok, err = f.repo.BeginFinish(ctx, u, at, at.Add(-15*time.Second))
	want(t, "finish", ok, err, true)
	ok, err = f.repo.BeginFinish(ctx, u, at, at.Add(-15*time.Second))
	want(t, "finish while one runs", ok, err, false)
	ok, err = f.repo.Advance(ctx, u, 20, "bb", at)
	want(t, "a part while finishing", ok, err, false)
	ok, err = f.repo.Touch(ctx, u, at.Add(10*time.Second))
	want(t, "touch", ok, err, true)
	ok, err = f.repo.BeginFinish(ctx, u, at, at.Add(5*time.Second))
	want(t, "finish while one lives", ok, err, false)
	ok, err = f.repo.BeginFinish(ctx, u, at.Add(time.Minute), at.Add(45*time.Second))
	want(t, "finish after one died", ok, err, true)

	u.State, u.TargetSize, u.TargetMTimeMs = storage.UploadTargetChanged, 5, 6
	ok, err = f.repo.Settle(ctx, u)
	want(t, "settle", ok, err, true)
	ok, err = f.repo.Settle(ctx, u)
	want(t, "settle twice", ok, err, false)
	ok, err = f.repo.Touch(ctx, u, at)
	want(t, "touch after settle", ok, err, false)
	m, err := f.repo.ByTransfers(ctx, []string{"other", "u1"})
	if err != nil || len(m) != 1 || m["u1"].State != storage.UploadTargetChanged || m["u1"].TargetSize != 5 || m["u1"].TargetMTimeMs != 6 {
		t.Fatalf("by transfers: %+v, %v", m, err)
	}

	end := at.Add(time.Hour)
	ft.Status, ft.BytesTransferred, ft.WireBytes, ft.FinishedAt = storage.TransferStatusDone, 20, 20, &end
	ok, err = f.repo.End(ctx, ft)
	want(t, "end", ok, err, true)
	ft.Status = storage.TransferStatusCanceled
	ok, err = f.repo.End(ctx, ft)
	want(t, "end twice", ok, err, false)
	row, err := f.db.FileTransfers().Get(ctx, "u1")
	if err != nil || row.Status != storage.TransferStatusDone || row.BytesTransferred != 20 || row.FinishedAt == nil {
		t.Fatalf("transfer row: %+v, %v", row, err)
	}
	if _, err := f.repo.Get(ctx, "u1"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("after the end: %v", err)
	}
}

// Of parts that arrive at once, on any replica, one moves the upload.
func TestFileUploads_OnePartWins(t *testing.T) {
	f := newUploadFixture(t)
	_, u := f.mustCreate(t, "u1")
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			ok, err := f.repo.Advance(context.Background(), u, 10, "aa", f.start)
			if err != nil {
				t.Error(err)
			}
			if ok {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d parts moved it, want 1", won.Load())
	}
}

func TestFileUploads_LimitAndExpiry(t *testing.T) {
	f, ctx := newUploadFixture(t), context.Background()
	for _, id := range []string{"u1", "u2"} {
		if _, _, err := f.create(t, id, 2); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := f.create(t, "u3", 2); !errors.Is(err, storage.ErrTooManyUploads) {
		t.Fatalf("third upload: %v", err)
	}
	if _, err := f.db.FileTransfers().Get(ctx, "u3"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("the refused upload left a transfer: %v", err)
	}
	if n, err := f.repo.CountOpen(ctx, f.uid); err != nil || n != 2 {
		t.Fatalf("open: %d, %v", n, err)
	}

	u, _ := f.repo.Get(ctx, "u2")
	ok, err := f.repo.Advance(ctx, u, 10, "aa", f.start.Add(time.Minute))
	want(t, "advance", ok, err, true)
	for _, c := range []struct {
		after time.Duration
		want  int
	}{{time.Hour - time.Millisecond, 0}, {time.Hour, 1}, {2 * time.Hour, 2}} {
		if ids, err := f.repo.Expired(ctx, f.start.Add(c.after)); err != nil || len(ids) != c.want {
			t.Fatalf("expired after %v: %v, %v; want %d", c.after, ids, err, c.want)
		}
	}
}
