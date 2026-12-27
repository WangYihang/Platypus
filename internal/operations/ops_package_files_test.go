package operations

import (
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A check of the files takes minutes: its result is stored also when who asked
// has left, and a host has only one at a time.
func TestPackageFilesOutliveTheRequest(t *testing.T) {
	f := newFixture(t)
	bg := context.Background()
	ctx, leave := context.WithCancel(bg)
	req := &RefreshRequest{HostTarget: HostTarget{Host: f.dbA.ID}}
	links := newLinks()
	links.Register(f.dbA.AgentID, fakeStreamSession(t, func(_ *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		answerRPC(stream, func(*v2pb.RpcRequest) *v2pb.RpcResponse {
			if _, err := f.svc.CheckHostPackageFiles.Do(bg, f.callers["admin"], req); KindOf(err) != apierror.CodeConflict {
				t.Errorf("a second check: %v", err)
			}
			leave()
			return pluginReply(map[string]any{"manager": "apt", "files": []string{"/usr/bin/tar"}, "files_total": 1})
		})
	}))
	f.svc = New(Deps{DB: f.db, Links: links})
	audits := f.db.HostAudits(storage.InventoryKindPackageAudit)
	payload, err := json.Marshal(&hostaudit.Audit{})
	if err != nil {
		t.Fatal(err)
	}
	if err := audits.Save(bg, &storage.HostSnapshot{HostID: f.dbA.ID, ProjectID: f.dbA.ProjectID, ContentHash: "h", Payload: payload}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CheckHostPackageFiles.Do(ctx, f.callers["admin"], req); KindOf(err) != apierror.CodeConflict {
		t.Fatalf("who has left: %v", err)
	}
	readEnded(t, f, f.dbA)
	if items, _, _, err := audits.List(bg, storage.AuditItemFilter{HostID: f.dbA.ID, Types: []string{packageaudit.TypeChanged}}, storage.PageOpts{Limit: 5}); err != nil || len(items) != 1 {
		t.Errorf("%d changed files are stored, %v; want 1", len(items), err)
	}
}
