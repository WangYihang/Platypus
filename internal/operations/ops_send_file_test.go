package operations

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

type bytesBody struct{ io.Reader }

func (bytesBody) Stop() {}

// fileHosts are agents that run send_file.sh here, each with a folder of its
// own for "/srv", and take uploads as the agent does.
type fileHosts struct {
	*fixture
	hosts []*storage.Host
	dir   string

	mu    sync.Mutex
	parts map[string][]byte
	opens map[string]*v2pb.FileUploadOpen
	// before is run before a step (open, part, finish, abort) or a call of the
	// script; an error is the agent's answer.
	before func(agent, step string) string
}

func newFileHosts(t *testing.T) *fileHosts {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the script is for Linux")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fileHosts{fixture: newFixtureOn(t, storagetest.OpenDB(t)), dir: dir, parts: map[string][]byte{}, opens: map[string]*v2pb.FileUploadOpen{}, before: func(string, string) string { return "" }}
	f.hosts = threeHosts(t, f.fixture)
	ctx := t.Context()
	if err := f.db.Hosts().Approve(ctx, f.hosts[2].ID, "u-a-admin", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	links := core.NewAgentLinkService()
	for _, h := range f.hosts {
		f.support(t, h, plugincompat.FeatureFileUploadExact)
		if err := os.Mkdir(filepath.Join(dir, h.AgentID), 0o755); err != nil {
			t.Fatal(err)
		}
		links.Register(h.AgentID, fakeStreamSession(t, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) { f.serve(h.AgentID, hdr, stream) }))
	}
	f.svc = newBulkServer(f.db, links, "s/1", "").svc
	f.svc.bulk.Builds = localStore(t)
	return f
}

// on is the path of the target on an agent. All agents are asked for one path,
// which has the folder of the first in it.
func (f *fileHosts) on(agent, name string) string { return filepath.Join(f.dir, agent, name) }

func (f *fileHosts) serve(agent string, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD {
		f.upload(agent, hdr.GetMetadata(), stream)
		return
	}
	answerRPC(stream, func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		args := slices.Clone(req.GetExec().GetArgs())
		if say := f.before(agent, args[3]); say != "" {
			return &v2pb.RpcResponse{Error: say}
		}
		args[4] = strings.Replace(args[4], "/srv/", f.on(agent, "")+"/", 1)
		var stdout, stderr bytes.Buffer
		cmd := exec.Command("sh", args...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		_ = cmd.Run()
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{
			ExitCode: int32(cmd.ProcessState.ExitCode()), Stdout: stdout.Bytes(), Stderr: stderr.Bytes(),
		}}}
	})
}

func (f *fileHosts) upload(agent string, meta []byte, stream io.ReadWriteCloser) {
	var req v2pb.FileUploadRequest
	if proto.Unmarshal(meta, &req) != nil {
		return
	}
	id := req.GetUploadId()
	answer := func(step string) *v2pb.FileUploadReply {
		if say := f.before(agent, step); say != "" {
			return &v2pb.FileUploadReply{Error: say}
		}
		return &v2pb.FileUploadReply{Done: true}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var r *v2pb.FileUploadReply
	switch step := req.GetStep().(type) {
	case *v2pb.FileUploadRequest_Open:
		if r = answer("open"); r.GetError() == "" {
			f.opens[id], f.parts[id] = step.Open, []byte{}
			if _, err := os.Lstat(step.Open.GetPath()); err == nil && !step.Open.GetReplace() {
				r.Error = "target_exists"
			}
		}
	case *v2pb.FileUploadRequest_Part:
		for {
			var c v2pb.FileChunk
			if link.ReadFrame(stream, &c) != nil {
				return
			}
			if c.GetEof() {
				break
			}
			f.parts[id] = append(f.parts[id], c.GetData()...)
		}
		r = answer("part")
	case *v2pb.FileUploadRequest_Finish:
		if r = answer("finish"); r.GetError() == "" {
			r.Error = f.rename(id)
		}
	case *v2pb.FileUploadRequest_Abort:
		r = answer("abort")
		delete(f.parts, id)
	}
	_ = link.WriteFrame(stream, r)
}

// rename gives an upload its name, in the way of the agent: a new file.
func (f *fileHosts) rename(id string) string {
	open := f.opens[id]
	mode, tmp := os.FileMode(0o644), open.GetPath()+".part"
	if st, err := os.Stat(open.GetPath()); err == nil {
		mode = st.Mode()
	}
	if open.SetMode != nil {
		mode = os.FileMode(open.GetSetMode())
	}
	if os.WriteFile(tmp, f.parts[id], 0o600) != nil || os.Chmod(tmp, mode) != nil || os.Rename(tmp, open.GetPath()) != nil {
		return "io"
	}
	return ""
}

func (f *fileHosts) support(t *testing.T, h *storage.Host, features ...string) {
	t.Helper()
	if err := f.db.Hosts().SetAgentSupport(context.Background(), h.AgentID, &plugincompat.Advertisement{Features: features}); err != nil {
		t.Fatal(err)
	}
}

func (f *fileHosts) write(t *testing.T, agent, name, text string) {
	t.Helper()
	if err := os.WriteFile(f.on(agent, name), []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
}

func (f *fileHosts) want(t *testing.T, path, text string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != text {
		t.Errorf("%s = %.40q, %v; want %.40q", path, got, err, text)
	}
}

func (f *fileHosts) hold(t *testing.T, as, text string) *HeldFile {
	t.Helper()
	h, err := f.svc.HoldFile.Do(t.Context(), f.callers[as], &HoldFileRequest{Project: "A", Body: bytesBody{strings.NewReader(text)}})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (f *fileHosts) send(t *testing.T, held *HeldFile, name string, hosts ...*storage.Host) (*BulkTaskView, []BulkTaskHostView) {
	t.Helper()
	v, err := f.svc.SendFile.Do(t.Context(), f.callers["operator"], &SendFileRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: agentsOf(hosts)}, FileID: held.ID, Name: "new.conf", Path: "/srv/" + name,
	})
	return f.done(t, v, err)
}

func (f *fileHosts) done(t *testing.T, v *BulkTaskView, err error) (*BulkTaskView, []BulkTaskHostView) {
	t.Helper()
	return (&keyHosts{fixture: f.fixture}).done(t, v, err)
}

func TestSendFileRetryAndRestore(t *testing.T) {
	f := newFileHosts(t)
	ctx, as := t.Context(), f.callers["operator"]
	old, same, fresh := f.hosts[0], f.hosts[1], f.hosts[2]
	// Two parts, the second one short.
	raw := make([]byte, UploadPartSize+100)
	_, _ = rand.New(rand.NewSource(1)).Read(raw)
	text := string(raw)
	f.write(t, old.AgentID, "a b.conf", "old")
	f.write(t, same.AgentID, "a b.conf", text)
	held := f.hold(t, "operator", text)

	task, hosts := f.send(t, held, "a b.conf", f.hosts...)
	if task.Title != "new.conf → /srv/a b.conf" || task.MaxConcurrency != 5 || task.StopAfter != 1 || task.Counts["succeeded"] != 3 {
		t.Fatalf("task %+v, hosts %+v", task, hosts)
	}
	if left := time.Until(time.UnixMilli(task.FileUntilMs)); left < 6*24*time.Hour || left > 7*24*time.Hour {
		t.Errorf("the file can be sent for %s", left)
	}
	c := hosts[0].File
	if c.State != "replaced" || c.Path != f.on(old.AgentID, "a b.conf") || c.SHA256 != held.SHA256 || !strings.HasPrefix(c.Copy, f.on(old.AgentID, ".platypus/a b.conf.")) {
		t.Errorf("replaced: %+v", c)
	}
	f.want(t, f.on(old.AgentID, "a b.conf"), text)
	f.want(t, c.Copy, "old")
	f.want(t, f.on(fresh.AgentID, "a b.conf"), text)
	if hosts[1].File.State != "same" || hosts[2].File.State != "new" || hosts[2].File.Copy != "" {
		t.Errorf("same %+v, new %+v", hosts[1].File, hosts[2].File)
	}
	if _, err := os.Stat(f.on(same.AgentID, ".platypus")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a host with the same file was touched: %v", err)
	}

	// Only the host with a copy goes back, and only while its file is the sent one.
	f.write(t, old.AgentID, "a b.conf", "edited")
	restore := &RestoreBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}}
	v, err := f.svc.RestoreBulkTask.Do(ctx, as, restore)
	back, hosts := f.done(t, v, err)
	if len(hosts) != 1 || hosts[0].Code != "target_changed" || back.Kind != "file_restore" || back.FileUntilMs != 0 {
		t.Errorf("restore over an edited file: %+v", hosts)
	}
	f.write(t, old.AgentID, "a b.conf", text)
	v, err = f.svc.RetryBulkTask.Do(ctx, as, &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: back.ID}})
	if _, hosts = f.done(t, v, err); hosts[0].File == nil || hosts[0].File.State != "restored" {
		t.Errorf("restored: %+v", hosts)
	}
	f.want(t, f.on(old.AgentID, "a b.conf"), "old")
	v, err = f.svc.RestoreBulkTask.Do(ctx, as, restore)
	if _, hosts = f.done(t, v, err); hosts[0].State != storage.BulkSucceeded {
		t.Errorf("restored twice: %+v", hosts)
	}
}

// Whatever stops it, the old file stays, no copy is left, and no other host
// is begun.
func TestSendFileFailures(t *testing.T) {
	f := newFileHosts(t)
	h := f.hosts[0]
	held := f.hold(t, "operator", "new")
	for step, want := range map[string]string{"open": "no_space", "part": "parts_lost", "finish": "target_changed"} {
		f.write(t, h.AgentID, "f", "old")
		f.before = func(_, at string) string {
			if at == step {
				return want
			}
			return ""
		}
		if _, hosts := f.send(t, held, "f", h); hosts[0].State != storage.BulkFailed || hosts[0].Code != want || hosts[0].File != nil {
			t.Errorf("%s: %+v", step, hosts[0])
		}
		f.want(t, f.on(h.AgentID, "f"), "old")
	}
	f.before = func(agent, at string) string {
		if at == "keep" {
			_ = os.WriteFile(f.on(agent, "f"), []byte("edited"), 0o600)
		}
		return ""
	}
	if _, hosts := f.send(t, held, "f", h); hosts[0].Code != "target_changed" {
		t.Errorf("changed while the parts came: %+v", hosts[0])
	}
	f.want(t, f.on(h.AgentID, "f"), "edited")
	if left, _ := filepath.Glob(f.on(h.AgentID, ".platypus/*")); len(left) != 0 {
		t.Errorf("copies left: %v", left)
	}

	f.before = func(string, string) string { return "" }
	if err := os.Mkdir(f.on(h.AgentID, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"no/f": "no_folder", "dir": "not_a_file"} {
		if _, hosts := f.send(t, held, name, h); hosts[0].Code != want {
			t.Errorf("%s: %+v", name, hosts[0])
		}
	}

	// An older agent has failed already and does not stop the others.
	f.support(t, f.hosts[1])
	task, hosts := f.send(t, held, "g", f.hosts...)
	if task.StopAfter != 2 || hosts[1].Code != "needs_agent_upgrade" || task.Counts["succeeded"] != 2 {
		t.Errorf("older agent: %+v %+v", task, hosts)
	}
}

// Another user of a host who took the place of the copies stops that host only.
func TestSendFileCopiesBlocked(t *testing.T) {
	f := newFileHosts(t)
	for i, h := range f.hosts {
		f.write(t, h.AgentID, "f", "old")
		if i == 2 {
			continue
		}
		if err := os.Symlink(f.on(f.hosts[2].AgentID, ""), f.on(h.AgentID, ".platypus")); err != nil {
			t.Fatal(err)
		}
	}
	task, hosts := f.send(t, f.hold(t, "operator", "new"), "f", f.hosts...)
	if hosts[0].Code != "copies_blocked" || hosts[1].Code != "copies_blocked" || task.Counts["succeeded"] != 1 {
		t.Errorf("%+v %+v", task.Counts, hosts)
	}
	f.want(t, f.on(f.hosts[0].AgentID, "f"), "old")
}

// What is known of the old file when the server stops around the rename.
func TestSendFileServerStops(t *testing.T) {
	f := newFileHosts(t)
	ctx, h := t.Context(), f.hosts[0]
	f.write(t, h.AgentID, "f", "old")
	var saved []string
	f.before = func(_, step string) string {
		if step == "finish" {
			var result string
			if err := f.db.QueryRowContext(ctx, `SELECT result FROM bulk_task_hosts WHERE state = 'running'`).Scan(&result); err != nil {
				t.Error(err)
			}
			saved = append(saved, result)
		}
		return ""
	}
	task, hosts := f.send(t, f.hold(t, "operator", "new"), "f", h)
	if len(saved) != 1 || !strings.Contains(saved[0], hosts[0].File.Copy) || hosts[0].File.Copy == "" {
		t.Fatalf("before the rename: %q; after: %+v", saved, hosts[0])
	}
	// It stopped before the rename: there is nothing to undo.
	f.write(t, h.AgentID, "f", "old")
	v, err := f.svc.RestoreBulkTask.Do(ctx, f.callers["operator"], &RestoreBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}})
	if _, hosts = f.done(t, v, err); hosts[0].State != storage.BulkSucceeded {
		t.Errorf("restore: %+v", hosts[0])
	}
}

// The agent sets owner and mode, before the file has its name.
func TestSendFileAsksForOwnerAndMode(t *testing.T) {
	f := newFileHosts(t)
	h, held := f.hosts[0], f.hold(t, "operator", "new")
	s := &hostSend{
		b: f.svc.bulk, task: &sentFile{Size: held.Size, SHA256: held.SHA256, Mode: "0600"}, key: heldKey("A", held.ID),
		host: h, files: uploadsTo(f.svc.bulk.links, h), id: "u", at: fileThere{path: f.on(h.AgentID, "f")}, owner: &v2pb.FileUploadOwner{Uid: 5, Gid: 12},
	}
	if _, err := s.upload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if open := f.opens["u"]; !open.GetExact() || open.SetMode == nil || *open.SetMode != 0o600 || open.GetOwner().GetUid() != 5 || open.GetOwner().GetGid() != 12 {
		t.Errorf("asked for %+v", open)
	}
}

// The folder becomes a link before the old file is kept.
func TestSendFileFolderSwapped(t *testing.T) {
	f := newFileHosts(t)
	h := f.hosts[0]
	for _, d := range []string{"d", "other"} {
		if err := os.Mkdir(f.on(h.AgentID, d), 0o755); err != nil {
			t.Fatal(err)
		}
		f.write(t, h.AgentID, d+"/f", "old")
	}
	f.before = func(_, step string) string {
		if step == "keep" {
			if err := errors.Join(os.Rename(f.on(h.AgentID, "d"), f.on(h.AgentID, "d2")), os.Symlink("other", f.on(h.AgentID, "d"))); err != nil {
				t.Error(err)
			}
		}
		return ""
	}
	if _, hosts := f.send(t, f.hold(t, "operator", "new"), "d/f", h); hosts[0].Code != "target_changed" {
		t.Errorf("%+v", hosts[0])
	}
	if left, _ := os.ReadDir(f.on(h.AgentID, "other")); len(left) != 1 {
		t.Errorf("the other folder has %v", left)
	}
}

func TestSendFileRefuses(t *testing.T) {
	f := newFileHosts(t)
	ctx := t.Context()
	held, others := f.hold(t, "operator", "x"), f.hold(t, "admin", "x")
	for name, c := range map[string]struct {
		as, id, file, path, owner, mode string
		want                            apierror.Code
	}{
		"viewer":          {"viewer", held.ID, "a", "/a", "", "", apierror.CodeForbidden},
		"of another user": {"operator", others.ID, "a", "/a", "", "", apierror.CodeConflict},
		"unknown":         {"operator", f.hostA.ID, "a", "/a", "", "", apierror.CodeConflict},
		"a key":           {"operator", "../" + held.ID, "a", "/a", "", "", apierror.CodeInvalidArgument},
		"relative":        {"operator", held.ID, "a", "a", "", "", apierror.CodeInvalidArgument},
		"folder":          {"operator", held.ID, "a", "/a/", "", "", apierror.CodeInvalidArgument},
		"root":            {"operator", held.ID, "a", "/a/..", "", "", apierror.CodeInvalidArgument},
		"line break":      {"operator", held.ID, "a", "/a\nb", "", "", apierror.CodeInvalidArgument},
		"name":            {"operator", held.ID, "a/b", "/a", "", "", apierror.CodeInvalidArgument},
		"owner":           {"operator", held.ID, "a", "/a", "-R", "", apierror.CodeInvalidArgument},
		"setuid":          {"operator", held.ID, "a", "/a", "", "4755", apierror.CodeInvalidArgument},
	} {
		_, err := f.svc.SendFile.Do(ctx, f.callers[c.as], &SendFileRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: agentsOf(f.hosts)}, FileID: c.id, Name: c.file, Path: c.path, Owner: c.owner, Mode: c.mode,
		})
		if KindOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	// 16 of the largest fit, and those that are on their way count.
	for i := range 17 {
		stored, err := f.svc.bulk.reserveHeld(ctx, "A", MaxHeldFile-(8<<10))
		if i < 16 && err != nil || i == 16 && KindOf(err) != apierror.CodeConflict {
			t.Errorf("file %d: %v", i, err)
		}
		if err == nil {
			defer stored()
		}
	}
	if _, err := f.svc.HoldFile.Do(ctx, f.callers["viewer"], &HoldFileRequest{Project: "A", Body: bytesBody{strings.NewReader("x")}}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("viewer: %v", err)
	}
}

// uploadLimit is a server that allows so many bytes.
type uploadLimit int64

func (uploadLimit) UploadKeep() time.Duration { return time.Hour }
func (l uploadLimit) UploadMaxBytes() int64   { return int64(l) }

type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (failingBody) Stop()                    {}

// A kept file cannot be read where it is stored, and goes when its time is over.
func TestHeldFiles(t *testing.T) {
	for name, open := range map[string]func(*testing.T) objstore.Store{
		"local": localStore, "s3": func(t *testing.T) objstore.Store { return objstoretest.S3(t) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFileHosts(t)
			ctx, b := t.Context(), f.svc.bulk
			b.Builds = open(t)
			secret := strings.Repeat("password=hunter2\n", 9000)
			used, unused := f.hold(t, "operator", secret), f.hold(t, "operator", secret)
			keys := func() (out []string) {
				t.Helper()
				if err := b.Builds.List(ctx, HeldFilesPrefix, func(o objstore.Info) error { out = append(out, o.Key); return nil }); err != nil {
					t.Fatal(err)
				}
				return out
			}
			for _, key := range keys() {
				raw, err := objstore.ReadAll(ctx, b.Builds, key, 1<<20)
				if err != nil || bytes.Contains(raw, []byte("hunter2")) || bytes.Contains(raw, []byte("AGE-SECRET")) {
					t.Errorf("%s is readable (%v)", key, err)
				}
				// One in the place of another is not taken for it.
				if err := objstore.PutBytes(ctx, b.Builds, key+"-moved", raw, objstore.PutOptions{}); err != nil {
					t.Fatal(err)
				}
				if _, _, err := b.openHeld(ctx, key+"-moved"); !errors.Is(err, errHeldGone) {
					t.Errorf("moved: %v", err)
				}
				_ = b.Builds.Delete(ctx, key+"-moved")
			}

			f.svc.uploads = &FileUploads{policy: uploadLimit(10)}
			for want, body := range map[apierror.Code]UploadBody{
				apierror.CodeTooLarge: bytesBody{strings.NewReader("eleven bytes")}, apierror.CodeInvalidArgument: failingBody{},
			} {
				if _, err := f.svc.HoldFile.Do(ctx, f.callers["operator"], &HoldFileRequest{Project: "A", Body: body}); KindOf(err) != want {
					t.Errorf("hold: %v, want %s", err, want)
				}
			}
			if got := keys(); len(got) != 2 {
				t.Errorf("kept %v", got)
			}

			task, _ := f.send(t, used, "f", f.hosts[0])
			ended := time.UnixMilli(task.FinishedAtMs)
			sweep := func(at time.Time, want int) {
				t.Helper()
				if _, err := b.sweepHeld(ctx, at); err != nil {
					t.Fatal(err)
				}
				if got := keys(); len(got) != want {
					t.Errorf("at %s: kept %v, want %d", at, got, want)
				}
			}
			sweep(time.Now().Add(30*time.Minute), 2)
			sweep(time.Now().Add(2*time.Hour), 1)
			if got := keys(); got[0] != heldKey("A", used.ID) {
				t.Errorf("%s went, not %s", used.ID, unused.ID)
			}
			sweep(ended.Add(heldAfterTask-time.Minute), 1)

			// Its time is over, whether or not it was deleted.
			retry := &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}, States: []string{storage.BulkFailed}}
			if _, err := f.db.ExecContext(ctx, `UPDATE bulk_task_hosts SET state = 'failed' WHERE task_id = ?`, task.ID); err != nil {
				t.Fatal(err)
			}
			v, err := f.svc.RetryBulkTask.Do(ctx, f.callers["admin"], retry)
			if _, hosts := f.done(t, v, err); hosts[0].State != storage.BulkSucceeded {
				t.Errorf("retry: %+v", hosts)
			}
			if _, err := f.db.ExecContext(ctx, `UPDATE bulk_tasks SET finished_at = finished_at - ?`, heldAfterTask.Milliseconds()); err != nil {
				t.Fatal(err)
			}
			if _, err := f.svc.RetryBulkTask.Do(ctx, f.callers["admin"], retry); KindOf(err) != apierror.CodeConflict {
				t.Errorf("retry after its time: %v", err)
			}
			sweep(time.Now().Add(2*time.Hour), 0)
		})
	}
}

// A file that somebody makes after the look is not replaced.
func TestSendFileMadeMeanwhile(t *testing.T) {
	f := newFileHosts(t)
	h := f.hosts[0]
	f.before = func(_, step string) string {
		if step == "open" {
			f.write(t, h.AgentID, "f", "theirs")
		}
		return ""
	}
	if _, hosts := f.send(t, f.hold(t, "operator", "new"), "f", h); hosts[0].Code != "target_changed" {
		t.Errorf("%+v", hosts[0])
	}
	f.want(t, f.on(h.AgentID, "f"), "theirs")
}

// A link of a user leads to a folder of that user, or the file is not sent.
func TestSendFileLinksOfUsers(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root, to make links of others")
	}
	f := newFileHosts(t)
	h := f.hosts[0]
	link := func(target, name string, uid int) {
		t.Helper()
		if err := errors.Join(os.Symlink(target, f.on(h.AgentID, name)), os.Lchown(f.on(h.AgentID, name), uid, uid)); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"roots", "users", "users/1"} {
		uid := 4201
		if dir == "roots" {
			uid = 0
		}
		if err := errors.Join(os.Mkdir(f.on(h.AgentID, dir), 0o755), os.Chown(f.on(h.AgentID, dir), uid, uid)); err != nil {
			t.Fatal(err)
		}
	}
	f.write(t, h.AgentID, "roots/f", "old")
	link("1", "users/current", 4201)
	link("../roots", "users/folder", 4201)
	link("../roots/f", "users/file", 4201)
	link("../roots/new", "users/none", 4201)
	link("roots", "by-root", 0)
	link("../by-root/f", "users/twice", 4201)
	link("users/folder", "by-root-too", 0)

	held := f.hold(t, "operator", "new")
	for name, state := range map[string]string{
		"users/current/f": "new", "by-root/f": "replaced",
		"users/folder/f": "", "users/folder/g": "", "users/file": "", "users/none": "", "users/twice": "", "by-root-too/f": "",
	} {
		f.write(t, h.AgentID, "roots/f", "old")
		_, hosts := f.send(t, held, name, h)
		if got := hosts[0].File; state != "" && (got == nil || got.State != state) || state == "" && hosts[0].Code != "not_a_file" {
			t.Errorf("%s: %+v, want %q", name, hosts[0], state)
		}
		if state == "" {
			f.want(t, f.on(h.AgentID, "roots/f"), "old")
		}
	}
}
