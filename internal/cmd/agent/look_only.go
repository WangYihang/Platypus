package agent

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/pkg/options"
)

// lookOnlyWatchInterval is how often a running agent that started normal
// re-reads the mark, so `look-only on` takes effect within seconds instead of
// only at the next start.
var lookOnlyWatchInterval = 3 * time.Second

// installLookOnlyWatch lets a NORMAL running agent notice `look-only on` by
// itself and enter the mode at once, without an external restart — which
// matters for a foreground agent, where the command cannot find a pid to
// signal (restartRunningAgent). It polls the mark; when the mark appears it
// restarts in place (re-exec), so every open terminal, command and forwarded
// port ends and the agent comes back look-only. If it cannot re-exec it at
// least refuses new work at once and warns that open streams end at the next
// restart. Turning look-only OFF is deliberately not watched — that takes the
// command and a restart (docs/design/look-only.md), so a dropped or edited mark
// never silently lifts the mode.
func installLookOnlyWatch(ctx context.Context, logger *slog.Logger, opts *options.Options, identityDir, installedBin string) {
	if lookonly.Active() {
		return // already look only; nothing to pick up
	}
	go lookOnlyWatchLoop(ctx, logger, identityDir, lookOnlyWatchInterval, restartSelf(opts, installedBin))
}

// lookOnlyWatchLoop polls the mark until it appears (or ctx ends), then enters
// look-only: a successful re-exec via restart never returns, so the host comes
// back look-only with every open stream gone; if restart is nil or returns, it
// at least turns the mode on in place so new work is refused at once. Split out
// of installLookOnlyWatch so a test can drive it with its own restart.
func lookOnlyWatchLoop(ctx context.Context, logger *slog.Logger, identityDir string, interval time.Duration, restart func() error) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !lookonly.Read(identityDir).Set {
			continue
		}
		logger.Info("look-only: the mark appeared; entering look-only now and ending what is open")
		if restart != nil {
			if err := restart(); err != nil {
				logger.Warn("look-only: could not restart in place; refusing new work now, open streams end at the next restart",
					slog.String("error", err.Error()))
			}
		} else {
			logger.Warn("look-only: cannot restart in place (no agent binary to re-exec); refusing new work now, open streams end at the next restart")
		}
		lookonly.SetActive(true)
		return
	}
}

// lookOnlyCommand is the first argument that runs the look-only subcommand,
// dispatched in Main before the normal flag parsing, as ssh-session is.
const lookOnlyCommand = "look-only"

// exitLookOnlyEnvSet is the exit code of `look-only off` when it refuses
// because PLATYPUS_LOOK_ONLY is set in the environment and would re-enable the
// mark on the next start. A code of its own lets a script tell it from the
// generic failure (1) and from success (0).
const exitLookOnlyEnvSet = 3

// resolveLookOnly settles whether this agent runs look only and records it for
// the request gate and the advertisement. The mark on disk decides; the
// install-time variable PLATYPUS_LOOK_ONLY=1 writes the mark on the first
// start, so it persists like one set by the command. A mark once set is never
// lifted here — only `platypus-agent look-only off` removes it.
//
// once is an agent that an install command started from a temporary file. The
// variable is of that command alone, so the mark does not name it, and it does
// not ride along into what this agent starts anew: `off` works there at once.
func resolveLookOnly(logger *slog.Logger, identityDir string, once bool) {
	state := lookonly.Read(identityDir)
	asked := lookOnlyEnvRequested()
	active := state.Set || asked
	envNow := asked && !once
	if once {
		_ = os.Unsetenv(options.EnvLookOnly)
	}
	switch {
	case !state.Set && asked:
		// The operator asked for look-only through the environment: run this
		// session look-only whether or not the mark can be written, so a
		// read-only data directory or a failed write does not leave the host
		// unprotected now. A failed write only means a restart might not keep it.
		// Record that the variable set it, so `look-only off` knows it must be
		// removed first.
		if err := lookonly.Enable(identityDir, time.Now(), envNow); err != nil {
			logger.Warn("look-only: running look-only, but could not persist the mark asked for by "+options.EnvLookOnly+"; a restart may not keep it",
				slog.String("error", err.Error()))
		} else {
			logger.Info("look-only: set from " + options.EnvLookOnly + " on first start")
		}
	case state.Set && state.Env != envNow:
		// The variable's presence changed since the mark was written — it was
		// added, or removed from the service. Re-record it (keeping since) so
		// `look-only off` knows whether lifting the mark would stick: while the
		// variable is still set the next start turns the mode on again.
		since := state.Since
		if since.IsZero() {
			since = time.Now()
		}
		if err := lookonly.Enable(identityDir, since, envNow); err != nil {
			logger.Warn("look-only: could not update the mark after the environment changed", slog.String("error", err.Error()))
		}
	}
	lookonly.SetActive(active)
	if active {
		logger.Info("look-only: this host answers what looks and refuses all that runs, writes, connects or installs")
	}
}

// lookOnlyFromInstall sets the mark that an install command asked for, before
// the token is used: a host that was to be look only must not join as an
// ordinary one. An agent that already runs there notices the mark. Without a
// token or key this is a later start, and resolveLookOnly does what it can.
func lookOnlyFromInstall(opts *options.Options, identityDir string) error {
	if !lookOnlyEnvRequested() || opts.Token == "" && !givesJoinKey(opts) || fileExists(lookonly.Path(identityDir)) {
		return nil
	}
	if err := lookonly.Enable(identityDir, time.Now(), false); err != nil {
		return fmt.Errorf("this host could not be set to look only, so nothing was installed. The token was not used: %w", err)
	}
	return nil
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
	identityDir, err := lookOnlyDir(dataDir, agentsOfSystem)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-agent look-only: "+err.Error())
		return 1
	}
	switch action {
	case "":
		return lookOnlyStatus(identityDir)
	case "on":
		if err := lookonly.Enable(identityDir, time.Now(), lookOnlyEnvRequested()); err != nil {
			fmt.Fprintln(os.Stderr, "platypus-agent look-only: cannot set the mark: "+err.Error())
			return 1
		}
		fmt.Println("look only: on. The host answers what looks and refuses all that runs, writes, connects or installs.")
		fmt.Println("System logs and full command lines can still be read, and may contain passwords and tokens.")
		restartRunningAgent(identityDir)
		return 0
	case "off":
		// Refuse rather than pretend: while PLATYPUS_LOOK_ONLY is set it turns
		// look-only back on at every start, so lifting the mark would not stick.
		// `off` is a separate process from the service-launched agent, so its
		// own environment may not carry the variable even when the service
		// does; the mark records that the variable set the mode (re-derived at
		// each start) and carries that fact across. Say where to remove it
		// first, and exit with a code of its own so a script can tell this apart.
		if lookOnlyEnvRequested() || lookonly.Read(identityDir).Env {
			fmt.Fprintln(os.Stderr, "platypus-agent look-only: "+options.EnvLookOnly+
				" is set in this agent's environment, so look-only turns on again at every start; "+
				"`off` would not take effect. Remove "+options.EnvLookOnly+
				" from wherever the agent is launched (its service unit or its launch command), "+
				"restart the agent, then run `platypus-agent look-only off` again.")
			return exitLookOnlyEnvSet
		}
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
