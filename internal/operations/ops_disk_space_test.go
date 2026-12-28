package operations

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// diskSpaceFixture has the agent of db-a answer with serve.
func diskSpaceFixture(t *testing.T, serve func(mountpoint string, stream io.ReadWriteCloser)) *fixture {
	t.Helper()
	f := newFixture(t)
	links := newLinks()
	links.Register(f.dbA.AgentID, fakeStreamSession(t, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		var req v2pb.DiskSpaceRequest
		if hdr.Type != v2pb.StreamType_STREAM_TYPE_DISK_SPACE || proto.Unmarshal(hdr.Metadata, &req) != nil {
			t.Errorf("stream %v", hdr)
			return
		}
		serve(req.Mountpoint, stream)
	}))
	f.svc = New(Deps{DB: f.db, Links: links})
	diskSpaceAgent(t, f, plugincompat.FeatureDiskSpace)
	return f
}

func diskSpaceAgent(t *testing.T, f *fixture, features ...string) {
	t.Helper()
	if err := f.db.Hosts().SetAgentSupport(context.Background(), f.dbA.AgentID, &plugincompat.Advertisement{Features: features}); err != nil {
		t.Fatal(err)
	}
}

func diskSpaceAnswer(mountpoint string) *v2pb.DiskSpaceReply {
	root := &v2pb.DiskSpaceFileSystem{Mountpoint: "/", Device: "/dev/vda1", Type: "btrfs", TotalBytes: 1000, UsedBytes: 900, UsedPercent: 96}
	switch mountpoint {
	case "":
		return &v2pb.DiskSpaceReply{FileSystems: &v2pb.DiskSpaceFileSystems{FileSystems: []*v2pb.DiskSpaceFileSystem{root, {Mountpoint: "/srv", Type: "ext4"}}}}
	case "/":
		return &v2pb.DiskSpaceReply{Result: &v2pb.DiskSpaceResult{
			FileSystem: root, DurationMs: 1500, StoppedAfter: "time", Files: 7, DeletedBytes: 100, DeletedFiles: 1,
			Tree: &v2pb.DiskSpaceEntry{Name: "/", Bytes: 600, Directory: true, Entries: []*v2pb.DiskSpaceEntry{
				{Name: "var", Bytes: 500, Directory: true, Entries: []*v2pb.DiskSpaceEntry{{Name: "log\x1b[31m", Bytes: 400}}, Others: 3, OthersBytes: 100}}},
			Deleted: []*v2pb.DiskSpaceDeleted{{Path: "/var/log/x", Bytes: 100, Pid: 9, Process: "java", Service: "app.service", Processes: 1}},
		}}
	case "/nfs":
		return &v2pb.DiskSpaceReply{Error: "network_file_system", Message: "/nfs is a network file system"}
	case "/busy":
		return &v2pb.DiskSpaceReply{Error: "busy", Message: "a search is running on this host"}
	case "/old":
		return &v2pb.DiskSpaceReply{Error: "unsupported_type"}
	case "/mac":
		return &v2pb.DiskSpaceReply{Error: "not_supported", Message: "only on Linux"}
	case "/none":
		return &v2pb.DiskSpaceReply{Error: "not_found", Message: "nothing there"}
	}
	return &v2pb.DiskSpaceReply{Error: "failed", Message: "read error"}
}

func TestDiskSpace(t *testing.T) {
	f := diskSpaceFixture(t, func(mountpoint string, stream io.ReadWriteCloser) {
		if mountpoint == "/" {
			_ = link.WriteFrame(stream, &v2pb.DiskSpaceReply{Progress: &v2pb.DiskSpaceProgress{Files: 3, ElapsedMs: 1000}})
		}
		_ = link.WriteFrame(stream, diskSpaceAnswer(mountpoint))
	})
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	ctx, target := t.Context(), HostTarget{Host: f.dbA.ID}
	rest := *f.callers["operator"]
	rest.Origin = OriginREST
	get := func(c *Caller, mountpoint, path string) (*HostDiskSpace, error) {
		return f.svc.GetHostDiskSpace.Do(ctx, c, &HostDiskSpaceRequest{HostTarget: target, Mountpoint: mountpoint, Path: path})
	}
	list, err := get(&rest, "", "")
	if err != nil || list.Unavailable != nil || len(list.FileSystems) != 2 || list.FileSystems[0].LastSearch != nil || list.FileSystems[0].UsedBytes != 900 || list.FileSystems[0].UsedPercent != 96 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := get(&rest, "/", ""); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("before the first search: %v", err)
	}

	var progress []DiskSpaceProgress
	res, err := f.svc.SearchHostDiskSpace.Do(ctx, &rest, &SearchDiskSpaceRequest{HostTarget: target, Mountpoint: "/",
		OnProgress: func(p DiskSpaceProgress) { progress = append(progress, p) }})
	if err != nil || len(progress) != 1 || progress[0].Files != 3 {
		t.Fatalf("search: %v, progress %v", err, progress)
	}
	if res.FoundBytes != 600 || res.UnexplainedBytes != 200 || !res.SharedBlocks || res.DurationMs != 1500 || res.StoppedAfter != "time" ||
		res.Deleted[0].Service != "app.service" || strings.Contains(res.Tree.Entries[0].Entries[0].Name, "\x1b") {
		t.Errorf("result = %+v", res)
	}
	list, err = get(&rest, "", "")
	if last := list.FileSystems[0].LastSearch; err != nil || last == nil || last.DurationMs != 1500 || last.SearchedAtUnix == 0 || list.FileSystems[1].LastSearch != nil {
		t.Errorf("list = %+v, %v", list, err)
	}
	full, err := get(&rest, "/", "")
	if err != nil || len(full.Result.Tree.Entries[0].Entries) != 1 {
		t.Errorf("result = %+v, %v", full, err)
	}
	if sub, err := get(&rest, "/", "/var"); err != nil || sub.Result.Tree.Name != "var" || len(sub.Result.Tree.Entries) != 1 || sub.Result.Tree.Others != 3 {
		t.Errorf("/var = %+v, %v", sub, err)
	}
	if _, err := get(&rest, "/", "/usr"); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("/usr: %v", err)
	}
	if _, err := get(&rest, "", "/usr"); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("path alone: %v", err)
	}

	for mountpoint, want := range map[string]apierror.Code{
		"": apierror.CodeInvalidArgument, "/nfs": apierror.CodeInvalidArgument, "/busy": apierror.CodeAlreadyRunning,
		"/old": apierror.CodeNeedsAgentUpgrade, "/mac": apierror.CodeUnsupported, "/none": apierror.CodeNotFound, "/broken": apierror.CodeUpstream,
	} {
		_, err := f.svc.SearchHostDiskSpace.Do(ctx, &rest, &SearchDiskSpaceRequest{HostTarget: target, Mountpoint: mountpoint})
		if KindOf(err) != want {
			t.Errorf("%q: %v (%s), want %s", mountpoint, err, KindOf(err), want)
		}
	}
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"disk_space.search"}})
	if err != nil || !slices.ContainsFunc(rows, func(a *storage.Activity) bool {
		return a.Outcome == "success" && strings.Contains(a.Meta, `"mountpoint":"/"`)
	}) {
		t.Errorf("activity = %v, %v", rows, err)
	}
}

// Without an agent that can search, what was found before stays.
func TestDiskSpace_Unavailable(t *testing.T) {
	f := diskSpaceFixture(t, func(mountpoint string, stream io.ReadWriteCloser) {
		_ = link.WriteFrame(stream, diskSpaceAnswer(mountpoint))
	})
	ctx, target, c := t.Context(), HostTarget{Host: f.dbA.ID}, f.callers["operator"]
	if _, err := f.svc.SearchHostDiskSpace.Do(ctx, c, &SearchDiskSpaceRequest{HostTarget: target, Mountpoint: "/"}); err != nil {
		t.Fatal(err)
	}
	check := func(want apierror.Code, text string) {
		t.Helper()
		list, err := f.svc.GetHostDiskSpace.Do(ctx, c, &HostDiskSpaceRequest{HostTarget: target})
		if err != nil || list.Unavailable == nil || list.Unavailable.Code != want || !strings.Contains(list.Unavailable.Error, text) ||
			len(list.FileSystems) != 1 || list.FileSystems[0].Mountpoint != "/" || list.FileSystems[0].LastSearch == nil {
			t.Errorf("%s: %+v, %v", want, list, err)
		}
		if _, err := f.svc.SearchHostDiskSpace.Do(ctx, c, &SearchDiskSpaceRequest{HostTarget: target, Mountpoint: "/"}); KindOf(err) != want {
			t.Errorf("search: %v, want %s", err, want)
		}
	}
	diskSpaceAgent(t, f, "neighbours")
	check(apierror.CodeNeedsAgentUpgrade, "upgrade the agent")
	f.svc = New(Deps{DB: f.db, Links: newLinks()})
	check(apierror.CodeOffline, "not connected")
}

func TestDiskSpace_CancelAndSilence(t *testing.T) {
	ended := make(chan struct{}, 2)
	f := diskSpaceFixture(t, func(_ string, stream io.ReadWriteCloser) {
		_ = link.WriteFrame(stream, &v2pb.DiskSpaceReply{Progress: &v2pb.DiskSpaceProgress{}})
		_, _ = io.Copy(io.Discard, stream)
		ended <- struct{}{}
	})
	target, c := HostTarget{Host: f.dbA.ID}, f.callers["operator"]
	search := func(ctx context.Context, onProgress func(DiskSpaceProgress)) error {
		_, err := f.svc.SearchHostDiskSpace.Do(ctx, c, &SearchDiskSpaceRequest{HostTarget: target, Mountpoint: "/", OnProgress: onProgress})
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Error("the agent's stream stays open")
		}
		return err
	}
	ctx, cancel := context.WithCancel(t.Context())
	if err := search(ctx, func(DiskSpaceProgress) { cancel() }); KindOf(err) != apierror.CodeCanceled {
		t.Errorf("cancelled: %v (%s)", err, KindOf(err))
	}
	defer func(d time.Duration) { diskSpaceSilence = d }(diskSpaceSilence)
	diskSpaceSilence = 100 * time.Millisecond
	if err := search(t.Context(), nil); KindOf(err) != apierror.CodeTimeout {
		t.Errorf("silent: %v (%s)", err, KindOf(err))
	}
	if list, err := f.db.DiskSpace().List(t.Context(), f.dbA.ID); err != nil || len(list) != 0 {
		t.Errorf("stored %v, %v", list, err)
	}
}
