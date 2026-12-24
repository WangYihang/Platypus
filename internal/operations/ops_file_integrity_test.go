package operations

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/fileintegrity"
	"github.com/WangYihang/Platypus/internal/storage"
)

// changedFile stores that sudoers of h was changed to the state hash.
func changedFile(t *testing.T, f *fixture, h *storage.Host, hash string) {
	t.Helper()
	ctx := context.Background()
	for _, v := range []*storage.FileVersion{
		{StateHash: "old", Review: storage.FileBaseline},
		{StateHash: hash, Review: storage.FileOpen, Change: storage.ChangeChanged, State: storage.FileState{SHA256: strings.Repeat("c", 64)}},
	} {
		v.HostID, v.ProjectID, v.Path, v.Severity, v.SeenAt, v.State.Type = h.ID, h.ProjectID, "/etc/sudoers", "high", 100, storage.FileTypeFile
		if err := f.db.FileIntegrity().Scan(ctx, h.ID, func(*storage.FileScanTx, *storage.HostSnapshot, []*storage.WatchedFile) (*storage.FileScan, error) {
			return &storage.FileScan{
				Head: &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 100, Payload: []byte("{}"), ContentHash: "h"}, Versions: []*storage.FileVersion{v},
			}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFileGroups(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	changedFile(t, f, f.dbA, "new")
	changedFile(t, f, f.dbB, "new")
	groups := func() *FileGroups {
		t.Helper()
		out, err := f.svc.ListFileGroups.Do(ctx, f.callers["viewer"], &FileGroupsRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := groups()
	if raw, _ := json.Marshal(got); got.Total != 1 || len(got.Groups) != 1 || got.Groups[0].HostsTotal != 1 || got.Groups[0].Hosts[0].HostID != f.dbA.ID || strings.Contains(string(raw), strings.Repeat("c", 16)) {
		t.Fatalf("groups = %s", raw)
	}
	accept := &AcceptFileGroupRequest{Project: "A", Path: "/etc/sudoers", StateHash: "other"}
	if _, err := f.svc.AcceptFileGroup.Do(ctx, f.callers["operator"], accept); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("another state: %v", err)
	}
	accept.StateHash = "new"
	if res, err := f.svc.AcceptFileGroup.Do(ctx, f.callers["operator"], accept); err != nil || res.Accepted != 1 || groups().Total != 0 {
		t.Errorf("accept: %+v, %v", res, err)
	}
	// The host of the other project keeps its change.
	if open, err := f.db.FileIntegrity().Open(ctx, f.dbB.ID); err != nil || len(open) != 1 {
		t.Errorf("open in B: %v, %v", open, err)
	}
}

func TestFileWatch(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	put := func(entries []storage.FileWatchEntry, disabled ...string) (*FileWatchView, error) {
		return f.svc.PutFileWatch.Do(ctx, f.callers["admin"], &PutFileWatchRequest{FileWatchRequest: FileWatchRequest{Project: "A"}, Entries: entries, Disabled: disabled})
	}
	if _, err := put([]storage.FileWatchEntry{{Path: "etc/x", Severity: "high"}}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("a relative path: %v", err)
	}
	v, err := put([]storage.FileWatchEntry{{Path: "/srv/app/*.conf", Severity: "low"}}, "/etc/hosts")
	if err != nil || len(v.Entries) != 1 || len(v.Disabled) != 1 || len(v.Defaults) < 20 || v.UpdatedBy != "a-admin" {
		t.Errorf("watch = %+v, %v", v, err)
	}
	if v, err := f.svc.GetFileWatch.Do(ctx, f.callers["viewer"], &FileWatchRequest{Project: "A"}); err != nil || len(v.Entries) != 1 {
		t.Errorf("a viewer reads %+v, %v", v, err)
	}
}

func TestDiffFileChange_ContentIsGone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	changedFile(t, f, f.dbA, "new")
	if _, err := f.db.ExecContext(ctx, `UPDATE host_file_versions SET content_hash = state_hash`); err != nil {
		t.Fatal(err)
	}
	open, err := f.db.FileIntegrity().Open(ctx, f.dbA.ID)
	if err != nil || len(open) != 1 {
		t.Fatalf("open = %v, %v", open, err)
	}
	got, err := f.svc.DiffFileChange.Do(ctx, f.callers["operator"], &FileDiffRequest{HostTarget: HostTarget{Project: "A", Host: f.dbA.ID}, ID: open[0].ID})
	if err != nil || got.Reason != fileintegrity.NoContentDropped {
		t.Errorf("diff = %+v, %v", got, err)
	}
}
