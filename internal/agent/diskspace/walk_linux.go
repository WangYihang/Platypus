package diskspace

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sys/unix"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	listedEntries = 20
	listedFiles   = 100
	listedCrowded = 20
	blockSize     = 512 // of st_blocks, whatever the disk has
)

// limits end a search that takes too long or too much memory.
type limits struct {
	time        time.Duration
	directories uint64
	// names is how many files with several names are remembered at once.
	names int
	// depth keeps the number of open directories small.
	depth int
	// kept is how many entries of the tree are kept until small directories
	// lose theirs.
	kept int
}

var defaultLimits = limits{time: 10 * time.Minute, directories: 5_000_000, names: 5_000_000, depth: 512, kept: 50_000}

// cancelled is what stopped a search that nobody waits for.
const cancelled = "cancelled"

type inode struct{ disk, number uint64 }

func inodeOf(st *unix.Stat_t) inode {
	return inode{disk: uint64(st.Dev), number: st.Ino} //nolint:unconvert // it has 32 bits on MIPS
}

// walker adds up what is below one mount point.
type walker struct {
	limits
	ctx   context.Context
	start time.Time
	// mounts are not entered, see below.
	mounts map[string]map[string]bool
	// hidden is a name at the mount point that is left out.
	hidden   string
	progress *progress

	res *v2pb.DiskSpaceResult
	// names has the files with several names, and how many are still to come.
	names map[inode]uint64
	// disks are the device numbers seen: each Btrfs subvolume has its own.
	disks    map[uint64]bool
	lastDisk uint64
	files    top[*v2pb.DiskSpaceFile]
	crowded  top[*v2pb.DiskSpaceDirectory]
	bytes    uint64
	steps    int
	// Entries of directories smaller than small are not kept.
	small uint64
	held  int
	// buffers has one for each level.
	buffers [][]byte
	path    []byte
}

func newWalker(ctx context.Context, m mount, mounts []mount, lim limits, p *progress) *walker {
	w := &walker{
		limits: lim, ctx: ctx, start: time.Now(), mounts: below(mounts, m.path), progress: p, path: []byte(m.path),
		res: &v2pb.DiskSpaceResult{}, names: map[inode]uint64{}, disks: map[uint64]bool{},
		files:   top[*v2pb.DiskSpaceFile]{n: listedFiles, value: (*v2pb.DiskSpaceFile).GetBytes},
		crowded: top[*v2pb.DiskSpaceDirectory]{n: listedCrowded, value: (*v2pb.DiskSpaceDirectory).GetEntries},
	}
	if m.fstype == "zfs" {
		w.hidden = ".zfs" // the snapshots, which the kernel mounts when they are read
	}
	return w
}

// walk returns what it found. It is complete unless StoppedAfter is set.
func (w *walker) walk() (*v2pb.DiskSpaceResult, error) {
	var st unix.Stat_t
	if err := unix.Lstat(string(w.path), &st); err != nil {
		return nil, err
	}
	fd, err := openDir(unix.AT_FDCWD, string(w.path))
	if err != nil {
		return nil, err
	}
	w.res.Tree = w.directory(fd, string(w.path), &st, 0)
	w.count()
	w.res.LargestFiles, w.res.MostEntries = w.files.items, w.crowded.items
	if w.res.StoppedAfter == cancelled {
		return nil, context.Cause(w.ctx)
	}
	return w.res, nil
}

// stopped reports whether the search is over, and looks at the clock every now
// and then.
func (w *walker) stopped() bool {
	if w.steps++; w.steps%64 == 0 && w.res.StoppedAfter == "" {
		w.count()
		switch {
		case w.ctx.Err() != nil:
			w.res.StoppedAfter = cancelled
		case time.Since(w.start) >= w.time:
			w.res.StoppedAfter = "time"
		}
	}
	return w.res.StoppedAfter != ""
}

func (w *walker) count() {
	w.progress.files.Store(w.res.Files)
	w.progress.directories.Store(w.res.Directories)
	w.progress.bytes.Store(w.bytes)
}

// openDir opens a directory to read the names in it, and no link to one.
func openDir(parent int, name string) (int, error) {
	for {
		fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if !errors.Is(err, unix.EINTR) {
			return fd, err
		}
	}
}

// directory adds up the directory open at fd, whose path is w.path, and closes
// it.
func (w *walker) directory(fd int, name string, st *unix.Stat_t, depth int) *v2pb.DiskSpaceEntry {
	defer func() { _ = unix.Close(fd) }()
	w.seen(st)
	e := w.newDirectory(name, st)
	entries := top[*v2pb.DiskSpaceEntry]{n: listedEntries, value: (*v2pb.DiskSpaceEntry).GetBytes}
	mounted := w.mounts[string(w.path)]
	number := uint64(0)
	var names []string
	for !w.stopped() {
		if names = w.nextNames(fd, depth, names[:0]); len(names) == 0 {
			break
		}
		number += uint64(len(names))
		for _, child := range names {
			if mounted[child] || depth == 0 && child == w.hidden {
				continue
			}
			w.child(fd, child, depth, e, &entries)
			if w.stopped() {
				break
			}
		}
	}
	e.Entries = entries.items
	w.finish(e, number)
	return e
}

// nextNames appends the next names in the directory open at fd, none at its end.
func (w *walker) nextNames(fd, depth int, names []string) []string {
	if len(w.buffers) == depth {
		w.buffers = append(w.buffers, make([]byte, 16<<10))
	}
	for len(names) == 0 {
		n, err := unix.ReadDirent(fd, w.buffers[depth])
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			w.res.UnreadableDirectories++
		}
		if n <= 0 {
			break
		}
		_, _, names = unix.ParseDirent(w.buffers[depth][:n], -1, names)
	}
	return names
}

// child adds the entry name of the directory e, which is open at fd.
func (w *walker) child(fd int, name string, depth int, e *v2pb.DiskSpaceEntry, entries *top[*v2pb.DiskSpaceEntry]) {
	var st unix.Stat_t
	if unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW|unix.AT_NO_AUTOMOUNT) != nil {
		return // it is gone already
	}
	length := len(w.path)
	if w.path[length-1] != '/' {
		w.path = append(w.path, '/')
	}
	w.path = append(w.path, name...)
	defer func() { w.path = w.path[:length] }()

	var c *v2pb.DiskSpaceEntry
	var bytes uint64
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		c = w.subdirectory(fd, name, &st, depth+1)
		bytes = c.Bytes
	} else {
		bytes = w.file(&st)
	}
	e.Bytes += bytes
	if entries.fits(bytes) {
		if c == nil {
			c = &v2pb.DiskSpaceEntry{Name: text(name), Bytes: bytes}
		}
		dropped, full := entries.add(c)
		if !full {
			return
		}
		w.release(dropped)
		bytes = dropped.Bytes
	} else if c != nil {
		w.release(c)
	}
	e.Others++
	e.OthersBytes += bytes
}

// subdirectory adds up a directory, or only itself if it cannot be read.
func (w *walker) subdirectory(parent int, name string, st *unix.Stat_t, depth int) *v2pb.DiskSpaceEntry {
	if w.res.Directories >= w.directories {
		w.res.StoppedAfter = "directories"
	} else if depth < w.depth {
		fd, err := openDir(parent, name)
		if err == nil {
			return w.directory(fd, name, st, depth)
		}
	}
	if w.res.StoppedAfter == "" {
		w.res.UnreadableDirectories++
	}
	return w.newDirectory(name, st)
}

func (w *walker) newDirectory(name string, st *unix.Stat_t) *v2pb.DiskSpaceEntry {
	w.res.Directories++
	size := uint64(st.Blocks) * blockSize //nolint:gosec // G115: never negative
	w.bytes += size
	return &v2pb.DiskSpaceEntry{Name: text(name), Directory: true, Bytes: size}
}

// file returns the space of a file, which is 0 under its second name.
func (w *walker) file(st *unix.Stat_t) uint64 {
	w.res.Files++
	w.seen(st)
	size := uint64(st.Blocks) * blockSize //nolint:gosec // G115: never negative
	if st.Nlink > 1 && !w.firstName(st) {
		return 0
	}
	w.bytes += size
	if size > 0 && w.files.fits(size) {
		w.files.add(&v2pb.DiskSpaceFile{Path: text(string(w.path)), Bytes: size})
	}
	return size
}

// firstName reports whether no other name of the file was seen.
func (w *walker) firstName(st *unix.Stat_t) bool {
	key := inodeOf(st)
	left, known := w.names[key]
	switch {
	case !known && len(w.names) >= w.limits.names:
		w.res.StoppedAfter = "hard_links"
	case !known:
		w.names[key] = uint64(st.Nlink) - 1 //nolint:unconvert // it has 32 bits on ARM
	case left == 1:
		delete(w.names, key)
	default:
		w.names[key] = left - 1
	}
	return !known
}

func (w *walker) seen(st *unix.Stat_t) {
	if disk := inodeOf(st).disk; disk != w.lastDisk || len(w.disks) == 0 {
		w.lastDisk = disk
		w.disks[disk] = true
	}
}

// finish notes what is worth it about a directory that was read.
func (w *walker) finish(e *v2pb.DiskSpaceEntry, number uint64) {
	path := string(w.path)
	if number > 0 && w.crowded.fits(number) {
		w.crowded.add(&v2pb.DiskSpaceDirectory{Path: text(path), Entries: number})
	}
	if kind := known[path]; kind != "" {
		w.res.Known = insert(w.res.Known, &v2pb.DiskSpaceKnown{Kind: kind, Path: path, Bytes: e.Bytes}, (*v2pb.DiskSpaceKnown).GetBytes)
	}
	// The more is kept, the larger a directory must be for its entries to stay.
	if w.held += len(e.Entries); w.held > w.kept {
		w.held, w.small = 0, max(4*w.small, 64<<10)
	}
	if e.Bytes < w.small {
		w.release(e)
		cut(e)
	}
}

// release uncounts the entries of e, which are not kept.
func (w *walker) release(e *v2pb.DiskSpaceEntry) { w.held = max(w.held-len(e.Entries), 0) }

// cut takes the entries out of a directory.
func cut(e *v2pb.DiskSpaceEntry) {
	if e.Cut = e.Cut || len(e.Entries) > 0; e.Cut {
		e.Entries, e.Others, e.OthersBytes = nil, 0, 0
	}
}

// known are the directories that are known to grow.
var known = map[string]string{
	"/var/log/journal":                    "journal",
	"/var/log":                            "logs",
	"/var/cache/apt":                      "package_cache",
	"/var/cache/dnf":                      "package_cache",
	"/var/cache/libdnf5":                  "package_cache",
	"/var/cache/yum":                      "package_cache",
	"/var/cache/zypp":                     "package_cache",
	"/var/cache/apk":                      "package_cache",
	"/var/cache/pacman/pkg":               "package_cache",
	"/var/lib/snapd/cache":                "package_cache",
	"/var/lib/docker":                     "containers",
	"/var/lib/docker/overlay2":            "container_images",
	"/var/lib/docker/volumes":             "container_volumes",
	"/var/lib/containerd":                 "containers",
	"/var/lib/containers":                 "containers",
	"/var/lib/containers/storage/overlay": "container_images",
	"/var/lib/containers/storage/volumes": "container_volumes",
	"/var/lib/systemd/coredump":           "core_dumps",
	"/var/crash":                          "core_dumps",
	"/boot":                               "kernels",
	"/lib/modules":                        "kernels",
	"/usr/lib/modules":                    "kernels",
}
