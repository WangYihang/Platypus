package plugin_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Files as a user of the host, through the real plugins and a link.

type filesAsUser struct {
	*testing.T
	s    *link.Session
	user string
	uid  int
	dir  string // everybody can enter it, and only root can write there
}

// newFilesAsUser has in dir: mine, a folder of the user; closed, a file only
// for root; locked, a folder only for root with the file f; shown, a file that
// everybody can read; and link, mine/link: links to closed.
func newFilesAsUser(t *testing.T) *filesAsUser {
	t.Helper()
	name, switches := testUser(t)
	if !switches {
		t.Skip("needs root")
	}
	acc, err := user.Lookup(name)
	if err != nil {
		t.Skip(err) // a user of a directory service
	}
	uid, _ := strconv.Atoi(acc.Uid)
	gid, _ := strconv.Atoi(acc.Gid)
	dir, err := os.MkdirTemp("", "asuser")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	at := func(n string) string { return filepath.Join(dir, n) }
	if err := errors.Join(
		os.Chmod(dir, 0o755), //nolint:gosec // for another user
		os.Mkdir(at("mine"), 0o755), os.Chown(at("mine"), uid, gid),
		os.WriteFile(at("closed"), []byte("secret"), 0o600),
		os.Mkdir(at("locked"), 0o700), os.WriteFile(at("locked/f"), []byte("secret"), 0o644),
		os.WriteFile(at("shown"), []byte("shown"), 0o644),
		os.Symlink(at("closed"), at("mine/link")),
	); err != nil {
		t.Fatal(err)
	}

	read, write := installSysFilesRead(t), installSysFilesWrite(t)
	near, far := net.Pipe()
	server, err := link.NewClientSession(near)
	if err != nil {
		t.Fatal(err)
	}
	agentSess, err := link.NewServerSession(far)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(); _ = agentSess.Close() })
	go func() {
		_ = agent.ServeLink(t.Context(), agentSess, agent.AgentHandlerDeps{
			RPC: agent.AgentRPCHandlers{
				ListDir: bridge.ListDir(read), Stat: bridge.Stat(read),
				Delete: bridge.Delete(write), Rename: bridge.Rename(write), Mkdir: bridge.Mkdir(write), Chmod: bridge.Chmod(write),
			},
			PluginStream: func(ctx context.Context, typ v2pb.StreamType, stream io.ReadWriteCloser, metadata []byte) (bool, error) {
				if typ == v2pb.StreamType_STREAM_TYPE_FILE_WRITE || typ == v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD {
					return write.DispatchStream(ctx, typ, stream, metadata)
				}
				return read.DispatchStream(ctx, typ, stream, metadata)
			},
		})
	}()
	return &filesAsUser{T: t, s: server, user: name, uid: uid, dir: dir}
}

func (f *filesAsUser) at(name string) string { return filepath.Join(f.dir, name) }

func (f *filesAsUser) call(req *v2pb.RpcRequest) *v2pb.RpcResponse {
	f.Helper()
	return callAs(f.T, f.s, f.user, req)
}

// frame reads one frame of a stream into m.
func (f *filesAsUser) frame(stream io.Reader, m proto.Message) {
	f.Helper()
	if err := link.ReadFrame(stream, m); err != nil {
		f.Fatal(err)
	}
}

func (f *filesAsUser) chunks(stream io.Reader) (string, string) {
	f.Helper()
	var b bytes.Buffer
	for {
		var ch v2pb.FileChunk
		f.frame(stream, &ch)
		b.Write(ch.GetData())
		if ch.GetError() != "" || ch.GetEof() {
			return b.String(), ch.GetError() + ch.GetIncomplete()
		}
	}
}

func (f *filesAsUser) read(path string) (string, string) {
	f.Helper()
	stream := openAs(f.T, f.s, f.user, v2pb.StreamType_STREAM_TYPE_FILE_READ, &v2pb.FileReadRequest{Path: path})
	var hdr v2pb.FileReadResponse
	f.frame(stream, &hdr)
	if hdr.GetError() != "" {
		return "", hdr.GetError()
	}
	return f.chunks(stream)
}

func (f *filesAsUser) write(req *v2pb.FileWriteRequest, data string) string {
	f.Helper()
	stream := openAs(f.T, f.s, f.user, v2pb.StreamType_STREAM_TYPE_FILE_WRITE, req)
	var ack v2pb.FileWriteResponse
	f.frame(stream, &ack)
	if ack.GetError() != "" {
		return ack.GetError()
	}
	if err := errors.Join(link.WriteFrame(stream, &v2pb.FileChunk{Data: []byte(data)}), link.WriteFrame(stream, &v2pb.FileChunk{Eof: true})); err != nil {
		f.Fatal(err)
	}
	var done v2pb.FileWriteResult
	f.frame(stream, &done)
	return done.GetError()
}

func (f *filesAsUser) upload(req *v2pb.FileUploadRequest, chunks ...*v2pb.FileChunk) *v2pb.FileUploadReply {
	f.Helper()
	stream := openAs(f.T, f.s, f.user, v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD, req)
	for _, ch := range chunks {
		if link.WriteFrame(stream, ch) != nil {
			break
		}
	}
	var r v2pb.FileUploadReply
	f.frame(stream, &r)
	return &r
}

// uploadAll uploads data to path in one part.
func (f *filesAsUser) uploadAll(id, path, data string) *v2pb.FileUploadReply {
	f.Helper()
	r := f.upload(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Open{
		Open: &v2pb.FileUploadOpen{Path: path, Size: int64(len(data)), PartSize: 1 << 20, Replace: true},
	}})
	if r.GetError() != "" {
		return r
	}
	r = f.upload(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Part{Part: &v2pb.FileUploadPart{}}},
		&v2pb.FileChunk{Data: []byte(data)}, &v2pb.FileChunk{Eof: true})
	if r.GetError() != "" {
		return r
	}
	part := sha256.Sum256([]byte(data))
	chain := sha256.Sum256(append(make([]byte, sha256.Size), part[:]...))
	return f.upload(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Finish{Finish: &v2pb.FileUploadFinish{Chain: chain[:]}}})
}

func rpcList(path string, browse bool) *v2pb.RpcRequest {
	return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_ListDir{ListDir: &v2pb.ListDirRequest{Path: path, Browse: browse}}}
}

func rpcStat(path string) *v2pb.RpcRequest {
	return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Stat{Stat: &v2pb.StatRequest{Path: path}}}
}

func rpcDelete(path string, all bool) *v2pb.RpcRequest {
	return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Delete{Delete: &v2pb.DeleteRequest{Path: path, Recursive: all}}}
}

func rpcRename(from, to string) *v2pb.RpcRequest {
	return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Rename{Rename: &v2pb.RenameRequest{From: from, To: to}}}
}

func rpcMkdir(path string) *v2pb.RpcRequest {
	return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Mkdir{Mkdir: &v2pb.MkdirRequest{Path: path, Mode: 0o755, Mkdirs: true}}}
}

func rpcChmod(path string) *v2pb.RpcRequest {
	return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Chmod{Chmod: &v2pb.ChmodRequest{Path: path, Mode: 0o777}}}
}

// rpcError is the error in an answer, wherever it is.
func rpcError(r *v2pb.RpcResponse) string {
	return r.GetError() + r.GetListDir().GetError() + r.GetStat().GetError() + r.GetDelete().GetError() +
		r.GetRename().GetError() + r.GetMkdir().GetError() + r.GetChmod().GetError()
}

// tree describes all below dir: what is there, whose it is and what is in it.
func tree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		data := []byte(nil)
		if info.Mode().IsRegular() {
			if data, err = os.ReadFile(p); err != nil {
				return err
			}
		}
		_, _ = fmt.Fprintf(&b, "%s %s %d %q\n", p, info.Mode(), info.Sys().(*syscall.Stat_t).Uid, data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// What only root may do is refused to the user, by every way to a file, and
// nothing changes.
func TestFilesAsUser_RootsFilesStayClosed(t *testing.T) {
	f := newFilesAsUser(t)
	before := tree(t, f.dir)
	for what, req := range map[string]*v2pb.RpcRequest{
		"list": rpcList(f.at("locked"), false), "browse": rpcList(f.at("locked"), true), "stat": rpcStat(f.at("locked/f")),
		"delete": rpcDelete(f.at("closed"), false), "delete in a closed folder": rpcDelete(f.at("locked/f"), false), "delete all": rpcDelete(f.at("locked"), true),
		"rename": rpcRename(f.at("closed"), f.at("mine/x")), "rename onto": rpcRename(f.at("mine"), f.at("locked/x")),
		"mkdir": rpcMkdir(f.at("new")), "mkdir in a closed folder": rpcMkdir(f.at("locked/a/b")), "chmod": rpcChmod(f.at("closed")),
	} {
		if r := f.call(req); !strings.Contains(rpcError(r), "denied") && !strings.Contains(rpcError(r), "not permitted") {
			t.Errorf("%s: %v", what, r)
		}
	}
	for _, p := range []string{"closed", "locked/f", "mine/link"} {
		if data, msg := f.read(f.at(p)); data != "" || !strings.Contains(msg, "permission denied") {
			t.Errorf("read %s: %q, %q", p, data, msg)
		}
		for _, add := range []bool{false, true} {
			if msg := f.write(&v2pb.FileWriteRequest{Path: f.at(p), Append: add}, "x"); !strings.Contains(msg, "permission denied") {
				t.Errorf("write %s: %q", p, msg)
			}
		}
	}
	for i, p := range []string{"closed", "locked/f", "new"} {
		if r := f.uploadAll("closed-"+strconv.Itoa(i), f.at(p), "x"); !strings.Contains(r.GetMessage(), "permission denied") {
			t.Errorf("upload %s: %v", p, r)
		}
	}
	stream := openAs(t, f.s, f.user, v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE, &v2pb.FileArchiveRequest{Paths: []string{f.dir}, Format: v2pb.ArchiveFormat_ARCHIVE_FORMAT_TAR, FollowSymlinks: true})
	var ack v2pb.FileArchiveResponse
	f.frame(stream, &ack)
	if tar, left := f.chunks(stream); ack.GetError() != "" || strings.Contains(tar, "secret") || !strings.Contains(tar, "shown") || left == "" {
		t.Errorf("archive: %v, %d bytes, %q", &ack, len(tar), left)
	}
	var scan v2pb.FileScanResponse
	f.frame(openAs(t, f.s, f.user, v2pb.StreamType_STREAM_TYPE_FILE_SCAN, &v2pb.FileScanRequest{Paths: []string{f.at("locked")}}), &scan)
	if scan.GetFileCount() != 0 {
		t.Errorf("scan: %v", &scan)
	}
	if after := tree(t, f.dir); after != before {
		t.Errorf("changed from\n%s to\n%s", before, after)
	}
}

// In their own folder the user can do everything, and what is new is theirs.
func TestFilesAsUser_OwnFolder(t *testing.T) {
	f := newFilesAsUser(t)
	if data, msg := f.read(f.at("shown")); data != "shown" || msg != "" {
		t.Errorf("read: %q, %q", data, msg)
	}
	if msg := f.write(&v2pb.FileWriteRequest{Path: f.at("mine/w/a"), Mkdirs: true}, "written"); msg != "" {
		t.Errorf("write: %s", msg)
	}
	if r := f.uploadAll("own", f.at("mine/u"), "uploaded"); !r.GetDone() {
		t.Errorf("upload: %v", r)
	}
	if r := f.uploadAll("again", f.at("mine/u"), "replaced"); !r.GetDone() {
		t.Errorf("upload onto an own file: %v", r)
	}
	for _, req := range []*v2pb.RpcRequest{rpcMkdir(f.at("mine/d")), rpcRename(f.at("mine/w/a"), f.at("mine/d/a")), rpcChmod(f.at("mine/d/a")), rpcDelete(f.at("mine/w"), true)} {
		if r := f.call(req); rpcError(r) != "" {
			t.Errorf("%v: %v", req, r)
		}
	}
	for _, browse := range []bool{false, true} {
		var names []string
		for _, e := range f.call(rpcList(f.at("mine"), browse)).GetListDir().GetEntries() {
			names = append(names, e.GetName())
		}
		if slices.Sort(names); !slices.Equal(names, []string{"d", "link", "u"}) {
			t.Errorf("list: %v", names)
		}
	}
	for name, want := range map[string]string{"mine/d/a": "written", "mine/u": "replaced", "mine/d": ""} {
		info, err := os.Stat(f.at(name))
		if err != nil {
			t.Error(err)
			continue
		}
		if uid := int(info.Sys().(*syscall.Stat_t).Uid); uid != f.uid {
			t.Errorf("%s belongs to %d", name, uid)
		}
		if data, _ := os.ReadFile(f.at(name)); string(data) != want {
			t.Errorf("%s: %q", name, data)
		}
	}
}

// The kernel would show a thread of the agent what its process has open.
func TestFilesAsUser_NotTheAgentsProc(t *testing.T) {
	f := newFilesAsUser(t)
	pid := strconv.Itoa(os.Getpid())
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	thread := strconv.Itoa(syscall.Gettid())
	for _, p := range []string{"/proc/self/maps", "/proc/" + pid + "/maps", "/proc/thread-self/maps", "/proc/" + thread + "/maps", "/proc/self/environ", "/proc/self/status"} {
		if data, msg := f.read(p); data != "" || !strings.Contains(msg, "permission denied") {
			t.Errorf("read %s: %d bytes, %q", p, len(data), msg)
		}
	}
	for _, p := range []string{"/proc/self/fd", "/proc/self/task", "/proc/" + pid, "/dev/fd"} {
		if r := f.call(rpcList(p, false)); !strings.Contains(rpcError(r), "permission denied") {
			t.Errorf("list %s: %v", p, r)
		}
	}
	if r := f.call(rpcList("/proc/1", false)); pid != "1" && len(r.GetListDir().GetEntries()) == 0 {
		t.Errorf("another process: %v", r)
	}
}

// A folder that becomes a link during an upload leads the user nowhere they
// could not go, and an upload that asks for the exact folder stops there.
func TestFilesAsUser_FolderBecomesALink(t *testing.T) {
	f := newFilesAsUser(t)
	for i, exact := range []bool{false, true} {
		id, dir := "swap-"+strconv.Itoa(i), f.at("mine/d"+strconv.Itoa(i))
		if err := errors.Join(os.Mkdir(dir, 0o700), os.Chown(dir, f.uid, f.uid)); err != nil {
			t.Fatal(err)
		}
		if r := f.upload(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Open{
			Open: &v2pb.FileUploadOpen{Path: dir + "/f2", Size: 1, PartSize: 1, Exact: exact},
		}}); r.GetError() != "" {
			t.Fatal(r)
		}
		if err := errors.Join(os.Rename(dir, dir+"-away"), os.Symlink(f.at("locked"), dir)); err != nil {
			t.Fatal(err)
		}
		r := f.upload(&v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Part{Part: &v2pb.FileUploadPart{}}},
			&v2pb.FileChunk{Data: []byte("x")}, &v2pb.FileChunk{Eof: true})
		if r.GetError() == "" {
			t.Errorf("exact %v: the part was taken", exact)
		}
		if r := f.uploadAll(id+"-new", dir+"/f2", "x"); r.GetError() == "" {
			t.Errorf("exact %v: written through the link", exact)
		}
	}
	if left, err := os.ReadDir(f.at("locked")); err != nil || len(left) != 1 {
		t.Errorf("in the closed folder: %v, %v", left, err)
	}
}
