package operations

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The file and transfer operations: their actions,
// cross-project denial, transfer ownership and preview grants.

var (
	fileReadOps  = []string{"fs_stat", "fs_download", "fs_archive", "fs_scan", "fs_preview_token", "list_transfers", "get_host_disk_space", "search_host_disk_space"}
	fileWriteOps = []string{"fs_remove", "fs_rename", "fs_mkdir", "fs_chmod", "fs_upload", "cancel_transfer"}
)

func (f *fixture) seedTransfer(t *testing.T, id, project string) {
	t.Helper()
	host := f.dbA
	if project == "B" {
		host = f.dbB
	}
	err := f.db.FileTransfers().Create(context.Background(), &storage.FileTransfer{
		ID: id, ProjectID: project, HostID: host.ID, UserID: "u-global-admin", Direction: storage.TransferDirectionDownload,
		Kind: storage.TransferKindFile, PathsJSON: `["/x"]`, Status: storage.TransferStatusRunning, StartedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fileCall runs file operation name for caller on host h (by agent
// id, as the HTTP routes address hosts) in project pid.
func (f *fixture) fileCall(name string, c *Caller, pid string, h *storage.Host) error {
	ctx := context.Background()
	target := HostTarget{Project: pid, AgentID: h.AgentID}
	files := &HostFilesRequest{HostTarget: target, Path: "/x"}
	var err error
	switch name {
	case "fs_stat":
		_, err = f.svc.FsStat.Do(ctx, c, &FsStatRequest{HostTarget: target, Path: "/x"})
	case "fs_remove":
		_, err = f.svc.FsRemove.Do(ctx, c, &FsRemoveRequest{HostTarget: target, Path: "/x"})
	case "fs_rename":
		_, err = f.svc.FsRename.Do(ctx, c, &FsRenameRequest{HostTarget: target, From: "/x", To: "/y"})
	case "fs_mkdir":
		_, err = f.svc.FsMkdir.Do(ctx, c, &FsMkdirRequest{HostTarget: target, Path: "/x"})
	case "fs_chmod":
		_, err = f.svc.FsChmod.Do(ctx, c, &FsChmodRequest{HostTarget: target, Path: "/x", Mode: "420"})
	case "fs_download":
		_, err = f.svc.FsDownload.Do(ctx, c, files)
	case "fs_archive":
		_, err = f.svc.FsArchive.Do(ctx, c, files)
	case "fs_scan":
		_, err = f.svc.FsScan.Do(ctx, c, files)
	case "fs_upload":
		_, err = f.svc.FsUpload.Do(ctx, c, files)
	case "fs_preview_token":
		_, err = f.svc.FsPreviewToken.Do(ctx, c, files)
	case "list_transfers":
		_, err = f.svc.ListTransfers.Do(ctx, c, &ListTransfersRequest{Project: pid})
	case "get_host_disk_space":
		_, err = f.svc.GetHostDiskSpace.Do(ctx, c, &HostDiskSpaceRequest{HostTarget: target})
	case "search_host_disk_space":
		_, err = f.svc.SearchHostDiskSpace.Do(ctx, c, &SearchDiskSpaceRequest{HostTarget: target, Mountpoint: "/"})
	case "cancel_transfer":
		_, err = f.svc.CancelTransfer.Do(ctx, c, &CancelTransferRequest{Project: pid, Transfer: "ft-" + pid})
	default:
		panic(name)
	}
	return err
}

func TestFileOperationsRoleMatrix(t *testing.T) {
	f := newFixture(t)
	f.seedTransfer(t, "ft-A", "A")
	all := append(slices.Clone(fileReadOps), fileWriteOps...)
	want := map[string][]string{
		"viewer":       nil,
		"operator":     all,
		"admin":        all,
		"global-admin": all,
		"non-member":   nil,
	}
	for role, allowedOps := range want {
		for _, op := range all {
			err := f.fileCall(op, f.callers[role], "A", f.dbA)
			if got, exp := allowed(err), slices.Contains(allowedOps, op); got != exp {
				t.Errorf("%s %s: allowed=%v want %v (err %v)", role, op, got, exp, err)
			}
			if !allowed(err) && (KindOf(err) != apierror.CodeForbidden || !Refused(err)) {
				t.Errorf("%s %s: denial %v (kind %s, refused %v), want a forbidden refusal", role, op, err, KindOf(err), Refused(err))
			}
		}
	}
}

func TestFileOperationsCrossProjectDenied(t *testing.T) {
	f := newFixture(t)
	f.seedTransfer(t, "ft-B", "B")
	for _, op := range append(slices.Clone(fileReadOps), fileWriteOps...) {
		// A member of A naming A but a host of B: the pivot the old
		// RequireAgentInProject closed.
		err := f.fileCall(op, f.callers["operator"], "A", f.dbB)
		if op != "list_transfers" && op != "cancel_transfer" {
			if KindOf(err) != apierror.CodeForbidden || err.Error() != "agent not in project" {
				t.Errorf("%s on A with B's agent: %v, want forbidden agent not in project", op, err)
			}
		}
		// Naming B outright: not a member.
		err = f.fileCall(op, f.callers["operator"], "B", f.dbB)
		if KindOf(err) != apierror.CodeForbidden || err.Error() != "insufficient project role" {
			t.Errorf("%s on B: %v, want insufficient project role", op, err)
		}
	}
	// An unknown agent: forbidden for members, not found for a global
	// admin, as the middleware answered.
	ghost := &storage.Host{AgentID: "ag-ghost"}
	if err := f.fileCall("fs_stat", f.callers["operator"], "A", ghost); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("ghost agent, member: %v", err)
	}
	if err := f.fileCall("fs_stat", f.callers["global-admin"], "A", ghost); KindOf(err) != apierror.CodeNotFound || err.Error() != "agent not found" {
		t.Errorf("ghost agent, global admin: %v", err)
	}
	if err := f.fileCall("fs_stat", f.callers["global-admin"], "nope", f.dbA); KindOf(err) != apierror.CodeNotFound || err.Error() != "project not found" {
		t.Errorf("unknown project, global admin: %v", err)
	}
}

func TestTransferOwnership(t *testing.T) {
	f := newFixture(t)
	f.seedTransfer(t, "ft-A", "A")
	f.seedTransfer(t, "ft-B", "B")
	ctx := context.Background()
	cancel := func(c *Caller, pid, id string) error {
		_, err := f.svc.CancelTransfer.Do(ctx, c, &CancelTransferRequest{Project: pid, Transfer: id})
		return err
	}
	// A transfer of B through project A: not found, for a member of A
	// and for a global admin alike.
	for _, role := range []string{"operator", "global-admin"} {
		err := cancel(f.callers[role], "A", "ft-B")
		if KindOf(err) != apierror.CodeNotFound || err.Error() != "transfer not found" || !Refused(err) {
			t.Errorf("%s cancels B's transfer via A: %v", role, err)
		}
	}
	if err := cancel(f.callers["operator"], "A", "ft-none"); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("unknown transfer: %v", err)
	}
	// The project is checked before the transfer is looked up: a
	// non-member learns nothing about B's transfers.
	if err := cancel(f.callers["operator"], "B", "ft-B"); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("non-member cancels in B: %v", err)
	}
	if err := cancel(f.callers["viewer"], "A", "ft-A"); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("viewer cancels: %v", err)
	}
	// Authorized, but nothing runs it (no canceler wired).
	if err := cancel(f.callers["operator"], "A", "ft-A"); KindOf(err) != apierror.CodeNotConfigured {
		t.Errorf("operator cancels own project's transfer: %v", err)
	}
	f.svc = New(Deps{DB: f.db, Cancels: cancelerFunc(func(id string, inFlight bool) bool { return id == "ft-A" && inFlight })})
	if err := cancel(f.callers["operator"], "A", "ft-A"); err != nil {
		t.Errorf("operator cancels in-flight transfer: %v", err)
	}

	// Lists: a project's rows only; the global list is for admins.
	res, err := f.svc.ListTransfers.Do(ctx, f.callers["operator"], &ListTransfersRequest{Project: "A"})
	if err != nil || len(res.Transfers) != 1 || res.Transfers[0].ID != "ft-A" {
		t.Fatalf("operator lists A: %+v %v", res, err)
	}
	for _, role := range []string{"viewer", "operator", "admin"} {
		_, err := f.svc.ListAllTransfers.Do(ctx, f.callers[role], &ListAllTransfersRequest{})
		if KindOf(err) != apierror.CodeForbidden || err.Error() != "insufficient role" {
			t.Errorf("%s lists every transfer: %v", role, err)
		}
	}
	res, err = f.svc.ListAllTransfers.Do(ctx, f.callers["global-admin"], &ListAllTransfersRequest{})
	if err != nil || len(res.Transfers) != 2 {
		t.Fatalf("global admin lists every transfer: %+v %v", res, err)
	}
}

type cancelerFunc func(id string, inFlight bool) bool

func (f cancelerFunc) CancelAnywhere(id string, inFlight bool) bool { return f(id, inFlight) }

func TestPreviewGrant(t *testing.T) {
	f := newFixture(t)
	grant := &Caller{Origin: OriginREST, Grant: &authz.Grant{
		Action: authz.FilesRead, ProjectID: "A", AgentID: f.dbA.AgentID, Path: "/movie.mp4",
	}}
	ctx := context.Background()
	download := func(pid string, h *storage.Host, path string) error {
		_, err := f.svc.FsDownload.Do(ctx, grant, &HostFilesRequest{Project: pid, AgentID: h.AgentID, Path: path})
		return err
	}
	if err := download("A", f.dbA, "/movie.mp4"); !allowed(err) {
		t.Fatalf("granted path: %v", err)
	}
	cases := map[string]error{
		"other path":    download("A", f.dbA, "/etc/shadow"),
		"other host":    download("A", f.hostA, "/movie.mp4"),
		"other project": download("B", f.dbB, "/movie.mp4"),
	}
	_, cases["upload"] = f.svc.FsUpload.Do(ctx, grant, &HostFilesRequest{Project: "A", AgentID: f.dbA.AgentID, Path: "/movie.mp4"})
	_, cases["list transfers"] = f.svc.ListTransfers.Do(ctx, grant, &ListTransfersRequest{Project: "A"})
	_, cases["global list"] = f.svc.ListAllTransfers.Do(ctx, grant, &ListAllTransfersRequest{})
	for name, err := range cases {
		if KindOf(err) != apierror.CodeForbidden {
			t.Errorf("grant, %s: %v, want forbidden", name, err)
		}
	}
}

func TestRefusedOnlyBeforeRun(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.FsChmod.Do(context.Background(), f.callers["operator"], &FsChmodRequest{
		Project: "A", AgentID: f.dbA.AgentID, Path: "/x", Mode: "rw",
	})
	if KindOf(err) != apierror.CodeInvalidArgument || Refused(err) {
		t.Fatalf("bad mode: %v (refused %v), want an invalid argument from the run", err, Refused(err))
	}
	// The agent cannot set these bits; no caller is told it did.
	for _, mode := range []uint64{0o4755, 0o2755, 0o1777, 0o100644, 0o755 | uint64(os.ModeSetuid)} {
		_, err := f.svc.FsChmod.Do(context.Background(), f.callers["operator"], &FsChmodRequest{
			Project: "A", AgentID: f.dbA.AgentID, Path: "/x", Mode: strconv.FormatUint(mode, 10),
		})
		if KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("mode %o: %v, want an invalid argument", mode, err)
		}
	}
	if _, err := f.svc.FsStat.Do(context.Background(), nil, &FsStatRequest{}); !Refused(err) || KindOf(err) != apierror.CodeUnauthenticated {
		t.Fatalf("no caller: %v", err)
	}
}

// What the agent sent before an error, or before it broke off, is not the file.
func TestCollectFile_Incomplete(t *testing.T) {
	for name, last := range map[string]proto.Message{
		"error": &v2pb.FileChunk{Error: "read: input/output error", Eof: true}, "cut": nil,
	} {
		var s bytes.Buffer
		_ = link.WriteFrame(&s, &v2pb.FileReadResponse{Size: 9})
		_ = link.WriteFrame(&s, &v2pb.FileChunk{Data: []byte("part")})
		if last != nil {
			_ = link.WriteFrame(&s, last)
		}
		if _, data, err := collectFile(t.Context(), &s, 9); err == nil {
			t.Errorf("%s: %q without an error", name, data)
		}
	}
}

func TestAgentError_LongText(t *testing.T) {
	err := AgentError(CodePluginNotInstalled + ": com.example.x " + strings.Repeat("é", 1<<20))
	var missing *PluginNotInstalled
	if n := len(err.Error()); n > maxStoredText || !utf8.ValidString(err.Error()) || !errors.As(err, &missing) || missing.PluginID != "com.example.x" {
		t.Errorf("%d bytes, %+v", n, missing)
	}
}
