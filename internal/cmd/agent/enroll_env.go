package agent

import (
	"os"

	"github.com/WangYihang/Platypus/pkg/options"
)

// enrollEnv is what takeEnrollEnv took, as NAME=value.
var enrollEnv []string

// takeEnrollEnv removes what enrolls this host from the environment, so that
// no terminal, command or plugin inherits it. The options have been read
// before, and go on having it.
func takeEnrollEnv() {
	enrollEnv = nil
	for _, name := range []string{options.EnvInstallToken, options.EnvEnrollThrough, options.EnvJoinKey} {
		if v := os.Getenv(name); v != "" {
			enrollEnv = append(enrollEnv, name+"="+v)
		}
		_ = os.Unsetenv(name)
	}
}
