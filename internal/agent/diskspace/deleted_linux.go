package diskspace

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/WangYihang/Platypus/internal/agent/usage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// openDeleted are the deleted files that processes still have open.
type openDeleted struct {
	files map[inode]*v2pb.DiskSpaceDeleted
	// disks are those that count.
	disks map[uint64]bool
	// remote are where network file systems are mounted: asking for a file on
	// one can block.
	remote []string
}

// deletedFiles looks through the processes. Without root it sees only those of
// the agent's user.
func deletedFiles(ctx context.Context, disks map[uint64]bool, remote []string) *openDeleted {
	d := &openDeleted{files: map[inode]*v2pb.DiskSpaceDeleted{}, disks: disks, remote: remote}
	processes, _ := os.ReadDir("/proc")
	for _, p := range processes {
		if pid, err := strconv.ParseUint(p.Name(), 10, 32); err == nil && ctx.Err() == nil {
			d.process(uint32(pid))
		}
	}
	return d
}

func (d *openDeleted) process(pid uint32) {
	dir := "/proc/" + strconv.FormatUint(uint64(pid), 10) + "/fd/"
	open, _ := os.ReadDir(dir)
	counted := map[inode]bool{}
	for _, fd := range open {
		target, err := os.Readlink(dir + fd.Name())
		path, deleted := strings.CutSuffix(target, " (deleted)")
		if err != nil || !deleted || slices.ContainsFunc(d.remote, func(m string) bool { return within(path, m) }) {
			continue
		}
		var st unix.Stat_t
		if unix.Stat(dir+fd.Name(), &st) != nil || st.Nlink != 0 || st.Blocks == 0 {
			continue
		}
		key := inodeOf(&st)
		if !d.disks[key.disk] {
			continue
		}
		if d.files[key] == nil {
			d.files[key] = &v2pb.DiskSpaceDeleted{Path: text(path), Bytes: uint64(st.Blocks) * blockSize, Pid: pid} //nolint:gosec // G115: never negative
		}
		if !counted[key] {
			counted[key] = true
			d.files[key].Processes++
		}
	}
}

// into adds the sum and the largest files to res, with their processes.
func (d *openDeleted) into(res *v2pb.DiskSpaceResult) {
	list := top[*v2pb.DiskSpaceDeleted]{n: listedFiles, value: (*v2pb.DiskSpaceDeleted).GetBytes}
	for _, f := range d.files {
		res.DeletedFiles++
		res.DeletedBytes += f.Bytes
		if list.fits(f.Bytes) {
			list.add(f)
		}
	}
	for _, f := range list.items {
		proc := "/proc/" + strconv.FormatUint(uint64(f.Pid), 10)
		name, _ := os.ReadFile(proc + "/comm")     //nolint:gosec // G304: a PID
		cgroup, _ := os.ReadFile(proc + "/cgroup") //nolint:gosec // G304: a PID
		f.Process = text(strings.TrimSuffix(string(name), "\n"))
		service, container := usage.ServiceOf(string(cgroup))
		f.Service, f.Container = text(service), container
	}
	res.Deleted = list.items
}
