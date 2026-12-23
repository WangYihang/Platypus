package agent

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	// maxFileSystems is how many a usage sample has, the largest first.
	maxFileSystems = 16
	// fileSystemsTimeout bounds the wait for a disk that does not answer.
	fileSystemsTimeout = 5 * time.Second
)

// FileSystemUsage returns a reader of how full the file systems are, for
// usage.New. Space reserved for root counts as used, as in df. While a
// disk hangs there are no values; it is not asked again until it answers.
func FileSystemUsage() func(ctx context.Context) []*v2pb.FileSystemUsage {
	var reading atomic.Bool
	return func(ctx context.Context) []*v2pb.FileSystemUsage {
		if !reading.CompareAndSwap(false, true) {
			return nil
		}
		done := make(chan []*v2pb.FileSystemUsage, 1)
		go func() {
			out := fileSystemUsage(ctx)
			// Before the answer, so that the next reading is let in.
			reading.Store(false)
			done <- out
		}()
		select {
		case out := <-done:
			return out
		case <-time.After(fileSystemsTimeout):
			return nil
		}
	}
}

func fileSystemUsage(ctx context.Context) []*v2pb.FileSystemUsage {
	all := slices.DeleteFunc(fileSystems(ctx, IsRemoteFS), func(d fileSystem) bool { return d.usage.Total == 0 })
	slices.SortStableFunc(all, func(a, b fileSystem) int { return cmp.Compare(b.usage.Total, a.usage.Total) })
	var out []*v2pb.FileSystemUsage
	for _, d := range all[:min(len(all), maxFileSystems)] {
		out = append(out, &v2pb.FileSystemUsage{Mountpoint: d.part.Mountpoint, UsedPercent: float32(d.usage.UsedPercent)})
	}
	return out
}

// IsRemoteFS reports whether another machine or a program answers for the
// file system. Asking it can block for ever.
func IsRemoteFS(fstype string) bool {
	fs := strings.ToLower(fstype)
	switch fs {
	case "nfs", "nfs4", "cifs", "smb3", "smbfs", "afpfs", "webdav", "ceph", "glusterfs", "9p", "afs", "lustre", "beegfs":
		return true
	}
	return strings.HasPrefix(fs, "fuse.")
}
