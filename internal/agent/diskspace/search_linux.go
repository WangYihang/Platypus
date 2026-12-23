package diskspace

import (
	"context"
	"os"
	"runtime"
	"slices"

	"golang.org/x/sys/unix"

	"github.com/WangYihang/Platypus/internal/agent"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What an answer may have, to stay well below the size of a frame.
const (
	maxTreeEntries = 2_500
	maxTreeBytes   = 256 << 10
	maxPathBytes   = 96 << 10 // of one list
)

// search finds what uses the file system mounted at mountpoint.
func search(ctx context.Context, mountpoint string, p *progress) (*v2pb.DiskSpaceResult, error) {
	mounts, err := readMounts()
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(mounts, func(m mount) bool { return text(m.path) == mountpoint })
	if at < 0 {
		return nil, fail("not_found", "no file system is mounted at %s", mountpoint)
	}
	m := mounts[at]
	if agent.IsRemoteFS(m.fstype) {
		return nil, fail("network_file_system", "%s is a network file system (%s), which is not searched: a server that is down would block it", mountpoint, m.fstype)
	}
	if !m.searchable() {
		return nil, fail("not_found", "%s is not a file system on a disk (%s)", mountpoint, m.fstype)
	}
	var res *v2pb.DiskSpaceResult
	slowly(func() { res, err = searchMount(ctx, m, mounts, p) })
	return res, err
}

func searchMount(ctx context.Context, m mount, mounts []mount, p *progress) (*v2pb.DiskSpaceResult, error) {
	fs := m.describe(ctx)
	w := newWalker(ctx, m, mounts, defaultLimits, p)
	res, err := w.walk()
	if err != nil {
		return nil, err
	}
	res.FileSystem, res.Root = fs, os.Geteuid() == 0
	var remote []string
	for _, m := range mounts {
		if agent.IsRemoteFS(m.fstype) {
			remote = append(remote, m.path)
		}
	}
	deletedFiles(ctx, w.disks, remote).into(res)
	fit(res)
	return res, ctx.Err()
}

// slowly runs f on a thread of its own that gets the processor and the disk only
// when nobody else wants them: nice 19 and the idle class. The goroutine never
// gives the thread back, so the thread ends with it and no other work runs on it.
func slowly(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		if unix.Gettid() == unix.Getpid() {
			// The main thread does not end. Held here, it is not the next one.
			slowly(f)
			runtime.UnlockOSThread()
			return
		}
		const thisThread, whoProcess, classIdle = 0, 1, 3 << 13
		_ = unix.Setpriority(unix.PRIO_PROCESS, thisThread, 19)
		_, _, _ = unix.Syscall(unix.SYS_IOPRIO_SET, whoProcess, thisThread, classIdle)
		f()
	}()
	<-done
}

// fit makes res small enough for a frame.
func fit(res *v2pb.DiskSpaceResult) {
	trim(res.Tree, maxTreeEntries, maxTreeBytes)
	res.LargestFiles = short(res.LargestFiles, (*v2pb.DiskSpaceFile).GetPath)
	res.Deleted = short(res.Deleted, (*v2pb.DiskSpaceDeleted).GetPath)
	res.MostEntries = short(res.MostEntries, (*v2pb.DiskSpaceDirectory).GetPath)
}

// trim keeps the entries of the largest directories, at most entries with
// names of bytes in all.
func trim(tree *v2pb.DiskSpaceEntry, entries, bytes int) {
	for open := []*v2pb.DiskSpaceEntry{tree}; len(open) > 0; {
		e := open[0]
		open = open[1:]
		names := 0
		for _, c := range e.Entries {
			names += len(c.Name)
		}
		if len(e.Entries) > entries || names > bytes {
			cut(e)
			continue
		}
		entries, bytes = entries-len(e.Entries), bytes-names
		for _, c := range e.Entries {
			if len(c.Entries) > 0 {
				open = insert(open, c, (*v2pb.DiskSpaceEntry).GetBytes)
			}
		}
	}
}

// short is the start of list whose paths have at most maxPathBytes.
func short[T any](list []T, path func(T) string) []T {
	left := maxPathBytes
	for i, item := range list {
		if left -= len(path(item)); left < 0 {
			return list[:i]
		}
	}
	return list
}
