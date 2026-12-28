package diskspace

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	diskinfo "github.com/shirou/gopsutil/v4/disk"

	"github.com/WangYihang/Platypus/internal/agent"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// mount is a line of /proc/self/mountinfo.
type mount struct {
	// disk is the device number of the file system; all subvolumes of a Btrfs
	// have the same. root is the directory in it that is mounted.
	disk, root   string
	path         string
	fstype, from string
}

func readMounts() ([]mount, error) {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	return parseMounts(string(raw)), err
}

// parseMounts reads "<id> <parent> <disk> <root> <path> <options> … - <type>
// <from> <options>" lines. Of two mounts at one path it keeps the last, which
// hides the other.
func parseMounts(raw string) []mount {
	var out []mount
	for line := range strings.Lines(raw) {
		left, right, ok := strings.Cut(line, " - ")
		l, r := strings.Fields(left), strings.Fields(right)
		if !ok || len(l) < 5 || len(r) < 2 {
			continue
		}
		m := mount{disk: l[2], root: unescape(l[3]), path: unescape(l[4]), fstype: r[0], from: unescape(r[1])}
		out = slices.DeleteFunc(out, func(o mount) bool { return o.path == m.path })
		out = append(out, m)
	}
	return out
}

// unescape undoes "\040" for a space and the like.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// searchable reports whether m is on a disk of this host. Of the overlays only
// the root of a container is: the others lie on another file system.
func (m mount) searchable() bool {
	return !agent.IsPseudoFS(m.fstype) && !agent.IsRemoteFS(m.fstype) && (m.fstype != "overlay" || m.path == "/")
}

// offered are the mounts worth a search: without those that show a part of
// another one again, and without single files.
func offered(all []mount) []mount {
	var out []mount
	for i, m := range all {
		again := slices.ContainsFunc(all[:i], func(o mount) bool { return o.disk == m.disk && o.root == m.root && o.searchable() }) ||
			slices.ContainsFunc(all, func(o mount) bool {
				return o.disk == m.disk && o.root != m.root && within(m.root, o.root) && o.searchable()
			})
		if !m.searchable() || again {
			continue
		}
		if st, err := os.Stat(m.path); err == nil && st.IsDir() {
			out = append(out, m)
		}
	}
	return out
}

// within reports whether path is dir or below it.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// below are the names of what is mounted below root, by the directory they are
// in.
func below(all []mount, root string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, m := range all {
		if m.path == root || !within(m.path, root) {
			continue
		}
		dir, name := filepath.Split(m.path)
		dir = filepath.Clean(dir)
		if out[dir] == nil {
			out[dir] = map[string]bool{}
		}
		out[dir][name] = true
	}
	return out
}

// fileSystems lists the file systems that can be searched.
func fileSystems(ctx context.Context) ([]*v2pb.DiskSpaceFileSystem, error) {
	all, err := readMounts()
	if err != nil {
		return nil, err
	}
	var out []*v2pb.DiskSpaceFileSystem
	for _, m := range offered(all) {
		if fs := m.describe(ctx); fs.GetTotalBytes() > 0 {
			out = append(out, fs)
		}
	}
	return out, nil
}

func (m mount) describe(ctx context.Context) *v2pb.DiskSpaceFileSystem {
	out := &v2pb.DiskSpaceFileSystem{Mountpoint: text(m.path), Device: text(m.from), Type: m.fstype}
	if u, err := diskinfo.UsageWithContext(ctx, m.path); err == nil {
		out.TotalBytes, out.UsedBytes, out.Inodes, out.InodesUsed = u.Total, u.Used, u.InodesTotal, u.InodesUsed
		out.UsedPercent = float32(u.UsedPercent)
	}
	return out
}

// text is s as a protobuf message can hold it.
func text(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }
