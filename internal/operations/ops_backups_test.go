package operations

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostbackups"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestBackupChecks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin, viewer := f.callers["admin"], f.callers["viewer"]
	req := func(change func(*SaveBackupCheckRequest)) *SaveBackupCheckRequest {
		r := &SaveBackupCheckRequest{Project: "A", Name: "Dump", Path: "/backup/*", MaxAgeSec: 86400}
		if change != nil {
			change(r)
		}
		return r
	}
	for name, bad := range map[string]*SaveBackupCheckRequest{
		"no name":  req(func(r *SaveBackupCheckRequest) { r.Name = " " }),
		"path":     req(func(r *SaveBackupCheckRequest) { r.Path = "~/x" }),
		"both":     req(func(r *SaveBackupCheckRequest) { r.Unit = "b.timer" }),
		"tag":      req(func(r *SaveBackupCheckRequest) { r.Tag = "=x" }),
		"max age":  req(func(r *SaveBackupCheckRequest) { r.MaxAgeSec = 1 }),
		"min size": req(func(r *SaveBackupCheckRequest) { r.MinSize = -1 }),
	} {
		if _, err := f.svc.CreateBackupCheck.Do(ctx, admin, bad); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.svc.CreateBackupCheck.Do(ctx, viewer, req(nil)); err == nil {
		t.Error("a viewer added a check")
	}
	check, err := f.svc.CreateBackupCheck.Do(ctx, admin, req(nil))
	if err != nil || check.ID == "" || check.UpdatedBy != "a-admin" {
		t.Fatalf("check = %+v, %v", check, err)
	}

	bad := hostbackups.New(check, time.Now().Unix()).OfFiles(&hostbackups.NewestFiles{Status: hostbackups.NewestOK, Files: []hostbackups.NewestFile{
		{Path: "/backup/a.gz", MtimeUnix: time.Now().Unix() - 3600},
	}}, nil)
	bad.Judge(nil)
	if err := f.db.HostAudits(storage.InventoryKindBackups).Save(ctx, &storage.HostSnapshot{
		HostID: f.dbA.ID, ProjectID: "A", CollectedAtUnix: time.Now().Unix(), Payload: []byte(`{}`), ContentHash: "1",
	}, []*storage.AuditItem{bad.Item()}, nil); err != nil {
		t.Fatal(err)
	}

	list := func(c *Caller) *BackupChecks {
		t.Helper()
		got, err := f.svc.ListBackupChecks.Do(ctx, c, &BackupChecksRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := list(viewer)
	if len(got.Checks) != 1 || got.CanEdit || got.MaxChecks != 50 || got.Checks[0].Hosts != 2 || got.Checks[0].States["problem"] != 1 || got.Checks[0].States["none"] != 1 {
		t.Errorf("checks = %+v", got)
	}
	if raw, _ := json.Marshal(got); !strings.Contains(string(raw), `"name":"Dump"`) || !list(admin).CanEdit {
		t.Errorf("checks = %s", raw)
	}
	hosts, err := f.svc.ListBackupCheckHosts.Do(ctx, viewer, &BackupCheckHostsRequest{Project: "A", ID: check.ID})
	if err != nil || len(hosts.Hosts) != 2 || hosts.Hosts[0].HostID != f.dbA.ID || hosts.Hosts[0].Result.Problem != "backup_empty" || hosts.Hosts[1].Result != nil {
		t.Errorf("hosts = %+v, %v", hosts, err)
	}
	if hosts, err := f.svc.ListBackupCheckHosts.Do(ctx, viewer, &BackupCheckHostsRequest{Project: "A", ID: check.ID, State: "none"}); err != nil || len(hosts.Hosts) != 1 || hosts.Hosts[0].HostID != f.hostA.ID {
		t.Errorf("not looked at = %+v, %v", hosts, err)
	}
	if _, err := f.svc.ListBackupCheckHosts.Do(ctx, viewer, &BackupCheckHostsRequest{Project: "A", ID: check.ID, State: "x"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("an unknown state: %v", err)
	}
	host, err := f.svc.GetHostBackups.Do(ctx, viewer, &HostAuditRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil || !host.Collected || len(host.Backups) != 1 || host.Backups[0].State != "problem" || host.Backups[0].Result.Files[0].Path == "" {
		t.Errorf("host = %+v, %v", host, err)
	}
	if host, err := f.svc.GetHostBackups.Do(ctx, viewer, &HostAuditRequest{HostTarget: HostTarget{Host: f.hostA.ID}}); err != nil || host.Collected || len(host.Backups) != 1 || host.Backups[0].Result != nil {
		t.Errorf("a host that was not looked at = %+v, %v", host, err)
	}

	if p, err := f.svc.PreviewBackupCheck.Do(ctx, viewer, &PreviewBackupCheckRequest{Project: "A"}); err != nil || p.HostsTotal != 2 || len(p.Hosts) != 2 || p.Hosts[0].Hostname == "" {
		t.Errorf("preview = %+v, %v", p, err)
	}
	if p, err := f.svc.PreviewBackupCheck.Do(ctx, viewer, &PreviewBackupCheckRequest{Project: "A", Tag: "role=db"}); err != nil || p.HostsTotal != 0 {
		t.Errorf("preview of a tag = %+v, %v", p, err)
	}

	// The check of a project is not there for another one.
	other := f.callers["global-admin"]
	if _, err := f.svc.UpdateBackupCheck.Do(ctx, other, &SaveBackupCheckRequest{Project: "B", ID: check.ID, Name: "x", Path: "/x", MaxAgeSec: 3600}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("changed from another project: %v", err)
	}
	if _, err := f.svc.DeleteBackupCheck.Do(ctx, other, &BackupCheckRequest{Project: "B", ID: check.ID}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("deleted from another project: %v", err)
	}
	if _, err := f.svc.ListHostBackups.Do(ctx, other, &BackupFilesRequest{HostTarget: HostTarget{Host: f.dbB.ID}, CheckID: check.ID}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("history of a check of another project: %v", err)
	}
	if err := f.db.Backups().AddFiles(ctx, f.dbA.ID, map[string]storage.BackupFile{check.ID: {Path: "/backup/a", Size: 1, MadeAtUnix: 5}}); err != nil {
		t.Fatal(err)
	}
	if files, err := f.svc.ListHostBackups.Do(ctx, viewer, &BackupFilesRequest{HostTarget: HostTarget{Host: f.dbA.ID}, CheckID: check.ID}); err != nil || len(files.Files) != 1 || files.Check.Name != "Dump" {
		t.Errorf("history = %+v, %v", files, err)
	}
	if _, err := f.svc.DeleteBackupCheck.Do(ctx, admin, &BackupCheckRequest{Project: "A", ID: check.ID}); err != nil || len(list(viewer).Checks) != 0 {
		t.Errorf("delete: %v", err)
	}
}
