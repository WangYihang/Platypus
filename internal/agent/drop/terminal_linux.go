package drop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/agent/runas"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// shells stay in the folder that their prompt is in. What else can be in front
// may show another place, such as ssh or tmux, so there somebody is asked.
var shells = []string{"sh", "bash", "rbash", "dash", "ash", "zsh", "fish", "ksh", "ksh93", "mksh", "tcsh", "csh"}

func ofTerminal(ctx context.Context, front int) *v2pb.DropPlaceReply {
	proc := "/proc/" + strconv.Itoa(front)
	uid, err := userOf(proc)
	if front == 0 || err != nil {
		return unsure(whyProgram)
	}
	r := &v2pb.DropPlaceReply{Place: &v2pb.DropPlace{User: agentUser(), AsAgent: true}, Program: programOf(proc)}
	if int(uid) != os.Geteuid() {
		name, err := runas.NameOf(ctx, uid)
		if err == nil {
			_, err = runas.Lookup(ctx, name)
		}
		if err != nil {
			return because(r, whyProgram)
		}
		r.Place.User, r.Place.AsAgent = name, false
	}
	if same, err := seesHost(proc); err != nil { // no right to look: an agent in a container, and a shell of another user
		return because(r, whyProgram)
	} else if !same {
		return because(r, whyContainer)
	}
	dir, err := folderOf(proc)
	if err != nil {
		return because(r, whyGone)
	}
	r.Place.Folder = dir
	if !slices.Contains(shells, r.Program) {
		return because(r, whyProgram)
	}
	r.Sure = true
	return r
}

// userOf is with whose rights the process works.
func userOf(proc string) (uint32, error) {
	status, err := os.ReadFile(filepath.Join(proc, "status"))
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(status)) {
		if ids, ok := strings.CutPrefix(line, "Uid:"); ok {
			if f := strings.Fields(ids); len(f) > 1 { // real, effective, …
				id, err := strconv.ParseUint(f[1], 10, 32)
				return uint32(id), err
			}
		}
	}
	return 0, errors.New("the process has no user")
}

// programOf goes by the file: a process can give itself any name.
func programOf(proc string) string {
	exe, err := os.Readlink(filepath.Join(proc, "exe"))
	if err != nil {
		return ""
	}
	name := filepath.Base(strings.TrimSuffix(exe, " (deleted)")) // after an update of the program
	if name == "busybox" {
		comm, _ := os.ReadFile(filepath.Join(proc, "comm"))
		name = strings.TrimSpace(string(comm))
	}
	return name
}

// seesHost says whether a path means the same to the process as to the agent.
func seesHost(proc string) (bool, error) {
	theirs, err := os.Readlink(filepath.Join(proc, "ns/mnt"))
	ours, err2 := os.Readlink("/proc/self/ns/mnt")
	if err = errors.Join(err, err2); err != nil || theirs != ours {
		return false, err
	}
	root, err := os.Stat(filepath.Join(proc, "root"))
	own, err2 := os.Stat("/")
	if err = errors.Join(err, err2); err != nil {
		return false, err
	}
	return os.SameFile(root, own), nil
}

// folderOf is where the process is, if that is still there under its name.
func folderOf(proc string) (string, error) {
	link := filepath.Join(proc, "cwd")
	dir, err := os.Readlink(link)
	if err != nil {
		return "", err
	}
	is, err := os.Stat(link)
	if err != nil {
		return "", err
	}
	named, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) || !os.SameFile(is, named) {
		return "", os.ErrNotExist
	}
	return dir, nil
}

func because(r *v2pb.DropPlaceReply, why string) *v2pb.DropPlaceReply {
	r.Why = why
	return r
}
