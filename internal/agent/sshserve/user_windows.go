package sshserve

import (
	"cmp"
	"errors"
	"os"
	"os/user"

	"golang.org/x/sys/windows"

	"github.com/WangYihang/Platypus/internal/agent/winjob"
)

// become puts this process into a job that ends with it, and so all that the
// client starts: Windows has no process groups. The agent becomes nobody else
// here (#618).
func become(ids []string) error {
	if len(ids) != 0 {
		return errors.New("the agent cannot become another user on Windows")
	}
	// Its handle stays open for as long as the process lives.
	if winjob.New(windows.CurrentProcess(), windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE) == 0 {
		return errors.New("no job object for what ssh starts")
	}
	return nil
}

func surroundings() (name, home string, env []string) {
	home = os.Getenv("USERPROFILE")
	if me, err := user.Current(); err == nil {
		name, home = me.Username, cmp.Or(home, me.HomeDir)
	}
	return cmp.Or(name, os.Getenv("USERNAME")), cmp.Or(home, `C:\`), os.Environ()
}
