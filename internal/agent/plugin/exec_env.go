package plugin

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// loaderVars and loaderPrefixes are variables by which a program loads
// or runs other code before it does its own work: the dynamic loader's
// and those of a starting shell.
var (
	loaderVars     = []string{"GCONV_PATH", "GLIBC_TUNABLES", "BASH_ENV", "ENV"}
	loaderPrefixes = []string{"LD_", "DYLD_", "BASH_FUNC_"}
)

// systemPath are the directories a plugin may put in PATH.
var systemPath = []string{
	"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin", "/snap/bin",
}

// checkEnv refuses variables that change what code an allowed command
// runs. Where the allowlist is "*" there is nothing to check.
func checkEnv(allowlist []string, env map[string]string) error {
	if slices.Contains(allowlist, "*") {
		return nil
	}
	for name, value := range env {
		// Windows ignores case in names.
		upper := strings.ToUpper(name)
		refused := name == "" || strings.ContainsAny(name, "=\x00") || slices.Contains(loaderVars, upper) ||
			slices.ContainsFunc(loaderPrefixes, func(p string) bool { return strings.HasPrefix(upper, p) }) ||
			(upper == "PATH" && !isSystemPath(value))
		if refused {
			return fmt.Errorf("environment_variable_not_allowed: %q", name)
		}
	}
	return nil
}

func isSystemPath(value string) bool {
	if value == os.Getenv("PATH") {
		return true
	}
	for dir := range strings.SplitSeq(value, ":") {
		if !slices.Contains(systemPath, dir) {
			return false
		}
	}
	return true
}

// gateCommand decides whether a plugin whose capability lists allowlist
// may run command with env: it returns the program to run, or the
// refusal. what names the call in a failure.
func gateCommand(allowlist []string, command string, env map[string]string, what string) (program string, refusal *envelope) {
	program, err := allowedProgram(allowlist, command)
	if err == nil {
		err = checkEnv(allowlist, env)
	} else if !errors.Is(err, errCommandNotAllowed) {
		e := failed(what + ": " + err.Error())
		return "", &e
	}
	if err != nil {
		e := denied(err.Error())
		return "", &e
	}
	return program, nil
}
