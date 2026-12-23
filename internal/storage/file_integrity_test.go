package storage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestFileIntegrity(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	hosts := storagetest.SeedFleet(t, db, 1, 3).Hosts[0]
	repo := db.FileIntegrity()
	// Any bytes can be stored, the same ones once, and only what a version has.
	binary := []byte{0, 0xff, 'a', '\n'}
	contents := map[string][]byte{"a1": binary, "a2": {}, "n0": []byte("x"), "unused": []byte("x")}
	scan := func(h *storage.Host, closed map[string]string, versions ...*storage.FileVersion) {
		t.Helper()
		for _, v := range versions {
			v.HostID, v.ProjectID = h.ID, h.ProjectID
			v.State.Type = storage.FileTypeFile
		}
		if err := repo.Scan(ctx, h.ID, func(*storage.FileScanTx, *storage.HostSnapshot, []*storage.WatchedFile) (*storage.FileScan, error) {
			return &storage.FileScan{
				Head:     &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 9, Payload: []byte("{}"), ContentHash: "h"},
				Versions: versions, Close: closed, Contents: contents,
			}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	version := func(path, hash, review, severity string, at int64) *storage.FileVersion {
		return &storage.FileVersion{Path: path, StateHash: hash, ContentHash: hash, Review: review, Severity: severity, SeenAt: at}
	}
	for i, h := range hosts {
		base := version("/etc/a_b", "a1", storage.FileBaseline, "low", 1)
		scan(h, nil, base, version("/etc/axb", "a2", storage.FileBaseline, "low", 1))
		changed := version("/etc/a_b", "a2", storage.FileOpen, []string{"low", "high", "low"}[i], int64(10+i))
		changed.Change, changed.BaseID = storage.ChangeChanged, base.ID
		scan(h, nil, changed)
	}
	h := hosts[0]
	if got, err := repo.Content(ctx, h.ProjectID, "a1"); err != nil || !slices.Equal(got, binary) {
		t.Errorf("content = %v, %v", got, err)
	}
	if known, err := repo.KnownContents(ctx, h.ProjectID, []string{"a1", "a2", "unused"}); err != nil || len(known) != 2 || !known["a1"] {
		t.Errorf("known = %v, %v", known, err)
	}
	if known, err := repo.KnownContents(ctx, "another", []string{"a1"}); err != nil || len(known) != 0 {
		t.Errorf("known in another project = %v, %v", known, err)
	}
	if _, err := repo.Content(ctx, "another", "a1"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("content in another project: %v", err)
	}
	if err := repo.PutWatch(ctx, &storage.FileWatch{ProjectID: h.ProjectID, Disabled: []string{"/etc/x"}}); err != nil {
		t.Fatal(err)
	}
	if w, err := repo.Watch(ctx, h.ProjectID); err != nil || len(w.Disabled) != 1 {
		t.Errorf("watch = %+v, %v", w, err)
	}

	// The state on all hosts is one group with the worst severity; _ is no
	// wildcard.
	groups, total, err := repo.Groups(ctx, h.ProjectID, "A_B", 10)
	if err != nil || total != 1 || len(groups) != 1 || groups[0].Hosts != 3 || groups[0].Severity != "high" || groups[0].First != 10 || groups[0].Last != 12 {
		t.Fatalf("groups = %+v, %d, %v", groups, total, err)
	}
	in, err := repo.InGroup(ctx, h.ProjectID, "/etc/a_b", "a2", 2)
	if err != nil || len(in) != 2 || in[0].Hostname == "" {
		t.Errorf("in the group: %+v, %v", in, err)
	}
	if found, n, on, err := repo.OpenInScope(ctx, h.ProjectID, storage.AlertScope{}, []string{"high"}, 5); err != nil || n != 1 || on != 1 || len(found) != 1 || found[0].HostID != hosts[1].ID {
		t.Errorf("in scope: %+v, %d on %d, %v", found, n, on, err)
	}
	if files, _, err := repo.ListFiles(ctx, h.ID, "a_b", storage.PageOpts{}); err != nil || len(files) != 1 || files[0].StateHash != "a2" || files[0].AcceptedHash != "a1" {
		t.Errorf("files = %+v, %v", files, err)
	}

	for i := range 4 {
		v := version("/etc/n", fmt.Sprint("n", i), storage.FilePackage, "low", int64(20+i))
		v.Change = storage.ChangeChanged
		scan(h, nil, v)
	}
	var seen []int64
	for cursor := ""; ; {
		page, next, err := repo.ListVersions(ctx, storage.FileChangeFilter{HostID: h.ID, Path: "/etc/n", PageOpts: storage.PageOpts{Limit: 3, Cursor: cursor}})
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range page {
			seen = append(seen, v.SeenAt)
		}
		if cursor = next; next == "" {
			break
		}
	}
	if !slices.Equal(seen, []int64{23, 22, 21, 20}) {
		t.Errorf("pages = %v", seen)
	}
	if _, _, err := repo.ListVersions(ctx, storage.FileChangeFilter{HostID: h.ID, PageOpts: storage.PageOpts{Cursor: "nope"}}); !errors.Is(err, storage.ErrInvalidCursor) {
		t.Errorf("a bad cursor: %v", err)
	}

	// Retention keeps what files have now and what was accepted, and the
	// contents of those.
	if n, err := repo.DeleteBefore(ctx, 100, 2); err != nil || n != 3 {
		t.Errorf("%d versions deleted, %v", n, err)
	}
	if n, err := repo.DeleteUnusedContents(ctx); err != nil || n != 1 {
		t.Errorf("%d contents deleted, %v", n, err)
	}
	if _, err := repo.Content(ctx, h.ProjectID, "a1"); err != nil {
		t.Errorf("the accepted content is gone: %v", err)
	}
}
