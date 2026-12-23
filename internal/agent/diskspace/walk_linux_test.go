package diskspace

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// write makes a file of size bytes on the disk.
func write(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(make([]byte, size)); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil { // so that it has its blocks
		t.Fatal(err)
	}
}

func walkTree(t *testing.T, root, mountinfo string, lim limits) *v2pb.DiskSpaceResult {
	t.Helper()
	res, err := newWalker(t.Context(), mount{path: root}, parseMounts(mountinfo), lim, &progress{}).walk()
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// at returns what the tree has at path.
func at(e *v2pb.DiskSpaceEntry, path ...string) *v2pb.DiskSpaceEntry {
	for _, name := range path {
		i := slices.IndexFunc(e.GetEntries(), func(c *v2pb.DiskSpaceEntry) bool { return c.Name == name })
		if i < 0 {
			return nil
		}
		e = e.Entries[i]
	}
	return e
}

const kib = 1 << 10

func TestWalk_BlocksAndHardLinks(t *testing.T) {
	root := t.TempDir()
	write(t, root+"/logs/app/debug.log", 400*kib)
	write(t, root+"/logs/small.log", 40*kib)
	if err := os.Link(root+"/logs/app/debug.log", root+"/second name"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root+"/logs", root+"/link"); err != nil {
		t.Fatal(err)
	}
	sparse, err := os.Create(root + "/sparse")
	if err != nil {
		t.Fatal(err)
	}
	if err := sparse.Truncate(1 << 30); err != nil {
		t.Fatal(err)
	}
	sparse.Close()

	res := walkTree(t, root, "", defaultLimits)
	if res.Files != 5 || res.Directories != 3 || res.StoppedAfter != "" || res.UnreadableDirectories != 0 {
		t.Errorf("result = %v", res)
	}
	if got := res.Tree.Bytes; got < 440*kib || got > 540*kib {
		t.Errorf("the tree has %d bytes", got)
	}
	if sum := at(res.Tree, "sparse"); sum.GetBytes() != 0 {
		t.Errorf("the sparse file has %d bytes", sum.GetBytes())
	}
	// The file counts under the name that was read first.
	first, second := at(res.Tree, "logs", "app", "debug.log").GetBytes(), at(res.Tree, "second name").GetBytes()
	if first+second != 400*kib || first*second != 0 {
		t.Errorf("the two names have %d and %d bytes", first, second)
	}
	if e := at(res.Tree, "link"); e == nil || e.Directory {
		t.Errorf("link = %v", e)
	}
	if len(res.LargestFiles) != 2 || res.LargestFiles[0].Bytes != 400*kib || res.LargestFiles[1].Path != root+"/logs/small.log" {
		t.Errorf("largest files = %v", res.LargestFiles)
	}
}

func TestWalk_StopsAtMounts(t *testing.T) {
	root := t.TempDir()
	write(t, root+"/a/mounted here/big", 100*kib)
	write(t, root+"/a/kept", 8*kib)
	write(t, root+"/mounted heretoo/kept", 8*kib)
	mountinfo := strings.ReplaceAll(fmt.Sprintf("30 1 0:41 /@home %s/a/mounted here rw,relatime shared:1 - btrfs /dev/vdb rw\n", root), "mounted here", `mounted\040here`)
	res := walkTree(t, root, mountinfo, defaultLimits)
	if res.Files != 2 || at(res.Tree, "a", "mounted here") != nil || at(res.Tree, "a", "kept") == nil || at(res.Tree, "mounted heretoo", "kept") == nil {
		t.Errorf("tree = %v", res.Tree)
	}
}

func TestWalk_LargestAndTheRest(t *testing.T) {
	root := t.TempDir()
	for i := range 30 {
		write(t, fmt.Sprintf("%s/many/%02d", root, i), (i+1)*4*kib)
	}
	write(t, root+"/few/x", 4*kib)
	res := walkTree(t, root, "", defaultLimits)
	many := at(res.Tree, "many")
	// 1 to 10 times 4 KiB are left.
	if len(many.Entries) != listedEntries || many.Entries[0].Name != "29" || many.Others != 10 || many.OthersBytes != 55*4*kib {
		t.Errorf("many = %v", many)
	}
	if c := res.MostEntries; c[0].Path != root+"/many" || c[0].Entries != 30 {
		t.Errorf("most entries = %v", c)
	}
}

func TestWalk_Unreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	root := t.TempDir()
	write(t, root+"/closed/x", 4*kib)
	if err := os.Chmod(root+"/closed", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root+"/closed", 0o700) }) //nolint:gosec // G302: a directory
	if res := walkTree(t, root, "", defaultLimits); res.UnreadableDirectories != 1 || res.Files != 0 {
		t.Errorf("result = %v", res)
	}
}

func TestWalk_Limits(t *testing.T) {
	root := t.TempDir()
	for i := range 100 {
		write(t, fmt.Sprintf("%s/%d/file", root, i), 1)
		if err := os.Link(fmt.Sprintf("%s/%d/file", root, i), fmt.Sprintf("%s/%d/again", root, i)); err != nil {
			t.Fatal(err)
		}
	}
	for want, change := range map[string]func(*limits){
		"time":        func(l *limits) { l.time = 0 },
		"directories": func(l *limits) { l.directories = 10 },
	} {
		lim := defaultLimits
		change(&lim)
		if res := walkTree(t, root, "", lim); res.StoppedAfter != want || res.Files == 0 && want != "time" || res.Files >= 200 {
			t.Errorf("%s: %v", want, res)
		}
	}
	// A file is forgotten once all its names were seen.
	lim := defaultLimits
	lim.names = 1
	if res := walkTree(t, root, "", lim); res.StoppedAfter != "" || res.Files != 200 {
		t.Errorf("both names in one directory: %v", res)
	}
	for _, name := range []string{"/a", "/b"} {
		write(t, root+name, 1)
		if err := os.Link(root+name, root+"/0"+name); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(root+name, root+"/1"+name); err != nil {
			t.Fatal(err)
		}
	}
	if res := walkTree(t, root, "", lim); res.StoppedAfter != "hard_links" {
		t.Errorf("too many names: %v", res)
	}
	lim = defaultLimits
	lim.depth = 1
	if res := walkTree(t, root, "", lim); res.UnreadableDirectories != 100 || res.StoppedAfter != "" {
		t.Errorf("too deep: %v", res)
	}
	// Small directories lose their entries, sums stay.
	lim = defaultLimits
	lim.kept = 20
	all, less := walkTree(t, root, "", defaultLimits), walkTree(t, root, "", lim)
	if all.Tree.Bytes != less.Tree.Bytes || proto.Size(less.Tree) >= proto.Size(all.Tree) {
		t.Errorf("%d and %d bytes in %d and %d", all.Tree.Bytes, less.Tree.Bytes, proto.Size(all.Tree), proto.Size(less.Tree))
	}
}

func TestWalk_Cancelled(t *testing.T) {
	root := t.TempDir()
	for i := range 100 {
		write(t, fmt.Sprintf("%s/%d", root, i), 1)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	res, err := newWalker(ctx, mount{path: root}, nil, defaultLimits, &progress{}).walk()
	if res != nil || err == nil {
		t.Errorf("walk = %v, %v", res, err)
	}
}

func TestDeletedButOpen(t *testing.T) {
	root := t.TempDir()
	write(t, root+"/gone", 64*kib)
	write(t, root+"/named (deleted)", 64*kib)
	for _, name := range []string{"/gone", "/named (deleted)"} {
		f, err := os.Open(root + name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
	}
	if err := os.Remove(root + "/gone"); err != nil {
		t.Fatal(err)
	}
	w := newWalker(t.Context(), mount{path: root}, nil, defaultLimits, &progress{})
	res, err := w.walk()
	if err != nil {
		t.Fatal(err)
	}
	find := func(remote ...string) []*v2pb.DiskSpaceDeleted {
		out := proto.Clone(res).(*v2pb.DiskSpaceResult)
		deletedFiles(t.Context(), w.disks, remote).into(out)
		return slices.DeleteFunc(out.Deleted, func(d *v2pb.DiskSpaceDeleted) bool { return !strings.HasPrefix(d.Path, root) })
	}
	got := find()
	if len(got) != 1 || got[0].Path != root+"/gone" || got[0].Bytes != 64*kib || int(got[0].Pid) != os.Getpid() || got[0].Process == "" || got[0].Processes != 1 {
		t.Errorf("deleted = %v", got)
	}
	if got := find(root); len(got) != 0 {
		t.Errorf("asked for a file on a network file system: %v", got)
	}
}

func TestParseMounts(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "hosts")
	write(t, file, 1)
	for _, d := range []string{"home", "bind", "nfs", "tmp", "data"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, m := range offered(parseMounts(strings.ReplaceAll(`22 1 0:30 /@ / rw shared:1 - btrfs /dev/vda1 rw
23 22 0:30 /@home DIR/home rw shared:2 - btrfs /dev/vda1 rw
24 22 0:30 /@/srv/x DIR/bind rw - btrfs /dev/vda1 rw
25 22 0:31 / DIR/nfs rw - nfs4 server:/x rw
26 22 0:32 / DIR/tmp rw - tmpfs tmpfs rw
27 22 254:1 /docker/hosts DIR/hosts rw - ext4 /dev/vdb rw
28 22 254:2 / DIR/data rw - ext4 /dev/vdc rw
29 22 254:3 / DIR/data rw master:1 - xfs /dev/vdd rw
30 22 0:33 / DIR/merged rw - overlay overlay rw
broken line
`, "DIR", dir))) {
		got = append(got, m.path+" "+m.fstype)
	}
	if want := []string{"/ btrfs", dir + "/home btrfs", dir + "/data xfs"}; !slices.Equal(got, want) {
		t.Errorf("offered = %q, want %q", got, want)
	}
	below := below([]mount{{path: "/"}, {path: "/srv"}, {path: "/srv/a/b"}, {path: "/srvx"}}, "/srv")
	if len(below) != 1 || !maps.Equal(below["/srv/a"], map[string]bool{"b": true}) {
		t.Errorf("below = %v", below)
	}
}

func TestTrim(t *testing.T) {
	dir := func(name string, bytes uint64, entries ...*v2pb.DiskSpaceEntry) *v2pb.DiskSpaceEntry {
		return &v2pb.DiskSpaceEntry{Name: name, Bytes: bytes, Directory: true, Entries: entries}
	}
	tree := dir("/", 10, dir("large", 7, dir("x", 5), dir("y", 1)), dir("small", 3, dir("z", 2)))
	trim(tree, 4, 100)
	if len(at(tree, "large").Entries) != 2 || at(tree, "small").Entries != nil || !at(tree, "small").Cut || at(tree, "large", "x").Cut {
		t.Errorf("tree = %v", tree)
	}
	if got := short([]string{strings.Repeat("a", maxPathBytes), "b"}, func(s string) string { return s }); len(got) != 1 {
		t.Errorf("%d paths", len(got))
	}
}

// serve runs s for one request and returns the server's end of the stream.
func serve(t *testing.T, s *Searcher, mountpoint string) (net.Conn, <-chan error) {
	t.Helper()
	server, agent := net.Pipe()
	t.Cleanup(func() { server.Close() })
	ended := make(chan error, 1)
	go func() { ended <- s.Handle(t.Context(), agent, &v2pb.DiskSpaceRequest{Mountpoint: mountpoint}) }()
	return server, ended
}

func read(t *testing.T, r io.Reader) *v2pb.DiskSpaceReply {
	t.Helper()
	var out v2pb.DiskSpaceReply
	if err := link.ReadFrame(r, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

func TestHandle(t *testing.T) {
	s := New()
	list, _ := serve(t, s, "")
	if r := read(t, list); r.Error != "" || r.FileSystems == nil {
		t.Errorf("file systems = %v", r)
	}
	for mountpoint, want := range map[string]string{"/proc": "not_found", "/no/such": "not_found"} {
		conn, _ := serve(t, s, mountpoint)
		if r := read(t, conn); r.Error != want {
			t.Errorf("%s: %v", mountpoint, r)
		}
	}
}

func TestHandle_ProgressBusyAndCancel(t *testing.T) {
	s, stopped := New(), make(chan struct{})
	s.search = func(ctx context.Context, _ string, p *progress) (*v2pb.DiskSpaceResult, error) {
		p.files.Store(7)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}
	first, ended := serve(t, s, "/")
	if r := read(t, first); r.GetProgress().GetFiles() != 7 {
		t.Errorf("progress = %v", r)
	}
	go func() { _, _ = io.Copy(io.Discard, first) }()
	second, _ := serve(t, s, "/")
	if r := read(t, second); r.Error != "busy" {
		t.Errorf("second search: %v", r)
	}
	first.Close()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the search goes on")
	}
	<-ended
	// The place is free again.
	s.search = func(context.Context, string, *progress) (*v2pb.DiskSpaceResult, error) {
		return &v2pb.DiskSpaceResult{Files: 1}, nil
	}
	third, _ := serve(t, s, "/")
	if r := read(t, third); r.GetResult().GetFiles() != 1 {
		t.Errorf("third search: %v", r)
	}
}

// Only the thread of the search is slow, and it ends with it.
func TestSlowly(t *testing.T) {
	slow := func() (out []int) {
		tasks, _ := os.ReadDir("/proc/self/task")
		for _, task := range tasks {
			raw, _ := os.ReadFile("/proc/self/task/" + task.Name() + "/stat")
			_, rest, _ := strings.Cut(string(raw), ") ")
			if f := strings.Fields(rest); len(f) > 16 && f[16] == "19" {
				id, _ := strconv.Atoi(task.Name())
				out = append(out, id)
			}
		}
		return out
	}
	if n := slow(); len(n) != 0 {
		t.Skip("the test itself runs at nice 19")
	}
	running, end := make(chan int), make(chan struct{})
	go slowly(func() {
		running <- syscall.Gettid()
		<-end
	})
	if id, got := <-running, slow(); len(got) != 1 || got[0] != id {
		t.Errorf("slow threads = %v, want %d", got, id)
	}
	close(end)
	for range 100 {
		if len(slow()) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("slow threads are left: %v", slow())
}
