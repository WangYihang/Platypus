package drop

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/WangYihang/Platypus/internal/agent/runas"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// servers show the desktop of who runs them. The port of qemu, for example, is
// also somebody's, but the desktop is that of a virtual machine.
var servers = []string{
	"Xvnc", "Xtigervnc", "Xtightvnc", "Xvnc4", "Xvnc-core", "x11vnc", "x0vncserver", "x0tigervncserver", "wayvnc", "krfb",
	"vino-server", "gnome-remote-desktop-daemon",
}

// firstPerson and nobody bound the ids that people have.
const (
	firstPerson = 1000
	nobody      = 65534
)

func isPerson(uid uint32) bool { return uid >= firstPerson && uid != nobody }

func ofDesktop(ctx context.Context, d *v2pb.DropDesktop) *v2pb.DropPlaceReply {
	uid, program := serverAt(uint16(d.GetPort())) //nolint:gosec // G115: a port
	if isPerson(uid) && slices.Contains(servers, program) {
		if p := placeOf(ctx, uid); p != nil {
			return &v2pb.DropPlaceReply{Place: p, Sure: p.Folder != "", Why: whyIfNo(p.Folder), Program: program}
		}
	}
	r := unsure(whyServer)
	r.Program, r.People = program, signedIn(ctx)
	return r
}

func whyIfNo(folder string) string {
	if folder == "" {
		return whyFolder
	}
	return ""
}

// signedIn has the people with a session: systemd keeps a folder for each.
func signedIn(ctx context.Context) (out []*v2pb.DropPlace) {
	entries, _ := os.ReadDir("/run/user")
	for _, e := range entries {
		if uid, err := strconv.ParseUint(e.Name(), 10, 32); err == nil && isPerson(uint32(uid)) {
			if p := placeOf(ctx, uint32(uid)); p != nil {
				out = append(out, p)
			}
		}
	}
	return out
}

// placeOf is the download folder of a user, nil if the agent cannot write as
// they do.
func placeOf(ctx context.Context, uid uint32) *v2pb.DropPlace {
	name, err := runas.NameOf(ctx, uid)
	if err != nil {
		return nil
	}
	u, err := runas.Lookup(ctx, name)
	if err != nil {
		return nil
	}
	p := &v2pb.DropPlace{User: name, AsAgent: int(uid) == os.Geteuid()}
	// As the user: the file is theirs, and may be a link to anything.
	if u.Do(func() { p.Folder = downloads(u.Home()) }) != nil {
		return nil
	}
	return p
}

// downloads is the folder that desktops call Downloads, by the file that
// xdg-user-dirs writes; "" without a home.
func downloads(home string) string {
	if st, err := os.Stat(home); err != nil || !st.IsDir() || !filepath.IsAbs(home) {
		return ""
	}
	fallback := filepath.Join(home, "Downloads")
	// A named pipe must not hold it up.
	f, err := os.OpenFile(filepath.Join(home, ".config/user-dirs.dirs"), os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return fallback
	}
	defer func() { _ = f.Close() }()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return fallback
	}
	dir := fallback
	for lines := bufio.NewScanner(io.LimitReader(f, 64<<10)); lines.Scan(); {
		if v, ok := strings.CutPrefix(strings.TrimSpace(lines.Text()), "XDG_DOWNLOAD_DIR="); ok {
			dir = userDir(home, v)
		}
	}
	if dir == "" {
		return fallback
	}
	return dir
}

// userDir reads a value such as "$HOME/Downloads". Only these two forms exist.
func userDir(home, value string) string {
	value = strings.Trim(value, `"`)
	value = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`, "\\`", "`").Replace(value)
	if below, ok := strings.CutPrefix(value, "$HOME"); ok && (below == "" || below[0] == '/') {
		return filepath.Join(home, below)
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return ""
}

// serverAt is who listens at a port for connections from this host, and with
// which program; "" if that is not known.
func serverAt(port uint16) (uid uint32, program string) {
	inode := ""
	for _, name := range []string{"tcp6", "tcp"} { // the last one that fits counts
		raw, err := os.ReadFile("/proc/net/" + name)
		if err != nil {
			continue
		}
		if u, i, ok := listener(string(raw), port); ok {
			uid, inode = u, i
		}
	}
	if inode == "" {
		return 0, ""
	}
	return uid, programOf(processWith("socket:[" + inode + "]"))
}

// thisHost is 127.0.0.1 as /proc/net writes it, also at the end of an address of
// IPv6.
var thisHost = fmt.Sprintf("%08X", binary.NativeEndian.Uint32([]byte{127, 0, 0, 1}))

// listener finds the socket that gets a connection to 127.0.0.1: one on that
// address goes before one on all.
func listener(table string, port uint16) (uid uint32, inode string, found bool) {
	const listening = "0A"
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) < 10 || f[3] != listening {
			continue
		}
		address, p, _ := strings.Cut(f[1], ":")
		if n, err := strconv.ParseUint(p, 16, 16); err != nil || uint16(n) != port {
			continue
		}
		local := strings.HasSuffix(address, thisHost)
		all := strings.Trim(address, "0") == ""
		id, err := strconv.ParseUint(f[7], 10, 32)
		if err != nil || !local && (!all || found) {
			continue
		}
		uid, inode, found = uint32(id), f[9], true
		if local {
			break
		}
	}
	return uid, inode, found
}

var errFound = errors.New("found")

// processWith is the entry in /proc of a process that has this open.
func processWith(what string) (proc string) {
	pids, _ := filepath.Glob("/proc/[0-9]*")
	for _, dir := range pids {
		err := filepath.WalkDir(filepath.Join(dir, "fd"), func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil //nolint:nilerr // it ended, or closed the file
			}
			if to, err := os.Readlink(path); err == nil && to == what {
				return errFound
			}
			return nil
		})
		if errors.Is(err, errFound) {
			return dir
		}
	}
	return ""
}
