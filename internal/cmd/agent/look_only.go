package agent

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/pkg/options"
)

// lookOnlyCommand is the first argument that runs the look-only subcommand,
// dispatched in Main before the normal flag parsing, as ssh-session is.
const lookOnlyCommand = "look-only"

// resolveLookOnly settles whether this agent runs look only and records it for
// the request gate and the advertisement. The mark on disk decides; the
// install-time variable PLATYPUS_LOOK_ONLY=1 writes the mark on the first
// start, so it persists like one set by the command. A mark once set is never
// lifted here — only `platypus-agent look-only off` removes it.
func resolveLookOnly(logger *slog.Logger, identityDir string) {
	state := lookonly.Read(identityDir)
	active := state.Set
	if !state.Set && lookOnlyEnvRequested() {
		// The operator asked for look-only through the environment: run this
		// session look-only whether or not the mark can be written, so a
		// read-only data directory or a failed write does not leave the host
		// unprotected now. A failed write only means a restart might not keep it.
		active = true
		if err := lookonly.Enable(identityDir, time.Now()); err != nil {
			logger.Warn("look-only: running look-only, but could not persist the mark asked for by "+options.EnvLookOnly+"; a restart may not keep it",
				slog.String("error", err.Error()))
		} else {
			logger.Info("look-only: set from " + options.EnvLookOnly + " on first start")
		}
	}
	lookonly.SetActive(active)
	if active {
		logger.Info("look-only: this host answers what looks and refuses all that runs, writes, connects or installs")
	}
}

// lookOnlyEnvRequested reports whether PLATYPUS_LOOK_ONLY asks for the mark. A
// missing or clearly-off value ("", "0", "false", "no", "off") does not; any
// other non-empty value does, so a typo errs toward setting it rather than
// toward a host that is not protected when someone meant it to be.
func lookOnlyEnvRequested() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(options.EnvLookOnly))) {
	case "", "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// lookOnlyMain runs `platypus-agent look-only [on|off]`. With no argument it
// says which it is, and since when. `on` and `off` set and lift the mark and
// restart the running agent, so open terminals, commands and forwarded ports
// end. The mark is kept in the data directory, so --data-dir (or
// PLATYPUS_DATA_DIR) selects which agent's mark, as it does for the agent.
func lookOnlyMain(args []string) int {
	action, dataDir, err := parseLookOnlyArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-agent look-only: "+err.Error())
		fmt.Fprintln(os.Stderr, "usage: platypus-agent look-only [on|off] [--data-dir PATH]")
		return 2
	}
	identityDir := agent.ResolveIdentityDir(dataDir)
	switch action {
	case "":
		return lookOnlyStatus(identityDir)
	case "on":
		if err := lookonly.Enable(identityDir, time.Now()); err != nil {
			fmt.Fprintln(os.Stderr, "platypus-agent look-only: cannot set the mark: "+err.Error())
			return 1
		}
		fmt.Println("look only: on. The host answers what looks and refuses all that runs, writes, connects or installs.")
		restartRunningAgent(identityDir)
		return 0
	case "off":
		if err := lookonly.Disable(identityDir); err != nil {
			fmt.Fprintln(os.Stderr, "platypus-agent look-only: cannot lift the mark: "+err.Error())
			return 1
		}
		fmt.Println("look only: off.")
		restartRunningAgent(identityDir)
		return 0
	default:
		fmt.Fprintln(os.Stderr, "platypus-agent look-only: unknown action "+action+"; use on or off")
		return 2
	}
}

// parseLookOnlyArgs reads the subcommand's arguments: an optional on/off, and
// --data-dir PATH or --data-dir=PATH (falling back to PLATYPUS_DATA_DIR).
func parseLookOnlyArgs(args []string) (action, dataDir string, err error) {
	dataDir = os.Getenv(options.EnvDataDir)
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--data-dir":
			rest := args[i+1:]
			if len(rest) == 0 {
				return "", "", fmt.Errorf("--data-dir needs a path")
			}
			dataDir = rest[0]
			i++
		case strings.HasPrefix(a, "--data-dir="):
			dataDir = strings.TrimPrefix(a, "--data-dir=")
		case strings.HasPrefix(a, "-"):
			return "", "", fmt.Errorf("unknown option %q", a)
		case action == "":
			action = strings.ToLower(a)
		default:
			return "", "", fmt.Errorf("unexpected argument %q", a)
		}
	}
	return action, dataDir, nil
}

// lookOnlyStatus prints whether the host is look only, and since when.
func lookOnlyStatus(identityDir string) int {
	state := lookonly.Read(identityDir)
	if !state.Set {
		fmt.Println("look only: off")
		return 0
	}
	if state.Since.IsZero() {
		fmt.Println("look only: on (set time not known)")
	} else {
		fmt.Printf("look only: on since %s\n", state.Since.Local().Format(time.RFC3339))
	}
	return 0
}

// restartRunningAgent makes a running agent with this data directory re-read
// the mark, by signalling it to restart in place. If none is running, or the
// signal cannot be sent (another platform, or no permission), the change still
// takes effect the next time the agent starts; this says so rather than fail.
func restartRunningAgent(identityDir string) {
	pid := legacyAgentPID(identityDir)
	if pid <= 0 {
		fmt.Println("No running agent found for this data directory; the change takes effect when the agent next starts.")
		return
	}
	if err := signalAgentRestart(pid); err != nil {
		fmt.Printf("Could not restart the running agent (pid %d): %v. Restart it for the change to take effect.\n", pid, err)
		return
	}
	fmt.Printf("Restarting the running agent (pid %d); open terminals, commands and forwarded ports end.\n", pid)
}
