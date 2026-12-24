package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/credentialfiles"
	"github.com/WangYihang/Platypus/internal/storage"
)

func seedCredentialFiles(t *testing.T, f *fixture, h *storage.Host, n int) {
	t.Helper()
	audit := &hostaudit.Audit{ItemsTotal: n, Types: map[string]int{"cloud": n}, Users: []string{"ann"}, Counts: map[string]int64{"empty_files": 1}}
	audit.Missing("why")
	for range MaxAuditRows + 3 {
		audit.Warnings = append(audit.Warnings, hostaudit.Warning{Path: "/p", Message: "m"})
	}
	items := make([]*storage.AuditItem, n)
	for i := range items {
		raw := fmt.Sprintf(`{"kind":"cloud","user":"ann","path":"/home/ann/%s/%d","certain":true,"mode":420,"flags":["readable_by_everyone"]}`, strings.Repeat("x", MaxInventoryTextBytes), i)
		var err error
		if items[i], err = credentialfiles.Item(json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	payload, err := json.Marshal(audit)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.HostAudits(storage.InventoryKindCredentialFiles).Save(context.Background(), &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, ContentHash: "h", Payload: payload,
	}, items, credentialfiles.Evaluate(items)); err != nil {
		t.Fatal(err)
	}
}

func TestHostAuditViews(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	target := HostTarget{Host: f.dbA.ID}
	rest, mcp := *f.callers["viewer"], *f.callers["viewer"]
	rest.Origin, mcp.Origin = OriginREST, OriginMCP

	head, err := f.svc.GetHostCredentialFiles.Do(ctx, &rest, &HostAuditRequest{HostTarget: target})
	if err != nil || head.Collected || head.Findings == nil || head.Warnings == nil || head.Types == nil || head.Users == nil || head.Counts == nil {
		t.Fatalf("never collected: %+v, %v", head, err)
	}
	if page, err := f.svc.ListHostCredentialFiles.Do(ctx, &rest, &AuditItemsRequest{HostTarget: target}); err != nil || page.Collected || page.Items == nil {
		t.Fatalf("never collected: %+v, %v", page, err)
	}
	seedCredentialFiles(t, f, f.dbA, 60)
	head, err = f.svc.GetHostCredentialFiles.Do(ctx, &rest, &HostAuditRequest{HostTarget: target})
	if err != nil || !head.Collected || head.CollectedAtUnix != 5 || head.ItemsTotal != 60 || head.Counts["empty_files"] != 1 ||
		len(head.Findings) != 1 || !head.Incomplete || len(head.Warnings) != MaxAuditRows+3 || head.Cut != nil {
		t.Errorf("head = %+v, %v", head, err)
	}
	if head, err = f.svc.GetHostCredentialFiles.Do(ctx, &mcp, &HostAuditRequest{HostTarget: target}); err != nil || head.Cut.Rows["warnings"] != 3 || head.Cut.Values != 1 {
		t.Errorf("MCP head = %+v, %v", head, err)
	}

	page, err := f.svc.ListHostCredentialFiles.Do(ctx, &rest, &AuditItemsRequest{HostTarget: target})
	if err != nil || len(page.Items) != 50 || page.Total != 60 || page.Cut != nil || page.Items[0].Mode != 420 || page.Items[0].Flags[0].Severity != "high" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if page, err = f.svc.ListHostCredentialFiles.Do(ctx, &mcp, &AuditItemsRequest{HostTarget: target, ListPage: ListPage{Cursor: page.NextCursor}}); err != nil ||
		len(page.Items) != 10 || page.NextCursor != "" || page.Cut.Values != 10 || !strings.HasSuffix(page.Items[0].Path, "...[cut]") {
		t.Errorf("page 2 = %+v, %v", page, err)
	}
	for name, req := range map[string]AuditItemsRequest{"type": {Types: []string{"nope"}}, "cursor": {ListPage: ListPage{Cursor: "nope"}}} {
		req.HostTarget = target
		if _, err := f.svc.ListHostCredentialFiles.Do(ctx, &rest, &req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("bad %s: %v", name, err)
		}
	}
}
