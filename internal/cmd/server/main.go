// Package server is the program platypus-server: its flags and subcommands.
//
// @title           Platypus API
// @version         1.0
// @description     REST API for managing agent sessions, file transfer, and tunnels.
// @description     Authenticated endpoints take a Bearer token: a session from POST /api/v1/auth/login, or a personal access token. Without a valid one they answer 401 unauthenticated.
// @description     Errors are JSON with error (text for people) and code (stable, for programs); docs/api.md lists the codes. Any route can also answer 500 internal, and one that takes a body 413 too_large or 408 request_timeout.
// @BasePath        /
// @securityDefinitions.apikey BearerAuth
// @in   header
// @name Authorization
// @description Value should be "Bearer <token>": a session token from POST /api/v1/auth/login, or a personal access token.
package server

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/WangYihang/Platypus/internal/server"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Main runs the program and returns its exit code.
func Main() int {
	cli, command := parseFlags()
	cfg := &cli.Options
	if code, ok := runSubcommand(cli, command); ok {
		return code
	}
	server.Run(cfg)
	return 0
}

// serverCLI is the kong command tree: the server options at the top
// level (shared by every command) plus the subcommands. With no
// command the server runs, so existing invocations keep working.
type serverCLI struct {
	config.Options

	Version kong.VersionFlag `help:"Print the version and exit."`

	Serve     struct{}        `cmd:"" default:"1" help:"Run the server (the default when no command is given)."`
	ConfigCmd configCmd       `cmd:"" name:"config" help:"Inspect the configuration."`
	LinkKey   linkKeyCmd      `cmd:"" name:"link-key" help:"Show or rotate the server's agent-link key."`
	User      userCmd         `cmd:"" name:"user" help:"Help users who cannot sign in."`
	Install   installCmd      `cmd:"" name:"install" help:"Install this binary as a systemd service (Linux) and start it."`
	Health    healthcheckCmd  `cmd:"" name:"healthcheck" help:"Probe the running server's /readyz; exit 0 when ready (for container healthchecks)."`
	PreStop   preStopCmd      `cmd:"" name:"pre-stop" help:"Sleep before shutdown so load balancers stop routing here (a Kubernetes preStop hook for images without a shell)."`
	Objects   objectsCmd      `cmd:"" name:"objects" help:"Manage the object store (recordings, agent binaries, plugin artefacts)."`
	Backup    backupCmd       `cmd:"" name:"backup" help:"Write a backup of this server, encrypted with a password, to a file or to standard output. The server may run meanwhile. See docs/backup.md."`
	Restore   restoreCmd      `cmd:"" name:"restore" help:"Restore a backup from a file or from standard input. The server must be stopped."`
	Upgrade   upgradeCheckCmd `cmd:"" name:"upgrade-check" help:"Say what an upgrade to a version would mean for this server, and change nothing. scripts/upgrade.sh runs it."`
	DB        dbCmd           `cmd:"" name:"db" help:"Offline database maintenance (e.g. migrate SQLite to PostgreSQL)."`
}

type configCmd struct {
	Print struct{} `cmd:"" help:"Print the effective configuration as YAML, secrets redacted, then validate it."`
}

// parseFlags reads flags, environment and the config file, resolves *_FILE
// secrets and derived defaults, and returns the command, "serve" or "config
// print". It exits on --help and --version. Only serve validates here; config
// print does so after printing, so that an operator sees what the server would
// have used.
func parseFlags() (*serverCLI, string) {
	var cli serverCLI
	parser, err := config.NewParser(&cli,
		kong.Name("platypus-server"),
		kong.Description("Platypus host management hub. Configure via flags, PLATYPUS_* env vars or a YAML file (--config); see docs/configuration.md."),
		kong.Vars{"version": version.Version},
		kong.UsageOnError(),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server:", err)
		os.Exit(1)
	}
	kctx, err := parser.Parse(os.Args[1:])
	if fileErr, ok := errors.AsType[*config.FileError](err); ok {
		exitConfigError(fileErr)
	}
	parser.FatalIfErrorf(err)
	if err := cli.Resolve(); err != nil {
		exitConfigError(err)
	}
	command := kctx.Command()
	// config print and healthcheck validate on their own terms; the offline
	// db maintenance commands take their databases on the flags and do not
	// need the full server configuration (KEK, external-addr, …) to be valid.
	// So do backup, restore and upgrade-check, which check what they need themselves.
	if command != "config print" && command != "healthcheck" && command != "pre-stop" && command != "objects migrate" &&
		command != "backup" && !strings.HasPrefix(command, "upgrade-check") && !strings.HasPrefix(command, "restore") && !strings.HasPrefix(command, "db ") {
		if err := cli.Check(); err != nil {
			exitConfigError(err)
		}
	}
	return &cli, command
}

// exitConfigError reports a configuration error without the --help
// dump kong would add, so the actionable message stays visible.
func exitConfigError(err error) {
	fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
	os.Exit(1)
}

// runConfigPrint implements `platypus-server config print` and returns
// the process exit code.
func runConfigPrint(cfg *config.Options) int {
	if err := config.Print(os.Stdout, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	if err := cfg.Check(); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	return 0
}

// runSubcommand runs the one-shot commands. ok is false for "serve".
func runSubcommand(cli *serverCLI, command string) (code int, ok bool) {
	cfg := &cli.Options
	switch {
	case command == "install":
		return runInstall(cfg, cli.Install, os.Stdout), true
	case command == "config print":
		return runConfigPrint(cfg), true
	case command == "healthcheck":
		return runHealthcheck(cfg, cli.Health, os.Stderr), true
	case command == "pre-stop":
		return runPreStop(cli.PreStop), true
	case command == "objects migrate":
		return runObjects(cfg, cli.Objects.Migrate, os.Stdout), true
	case strings.HasPrefix(command, "link-key"):
		return runLinkKey(cfg, strings.TrimSpace(strings.TrimPrefix(command, "link-key")), os.Stdout), true
	case command == "user remove-second-factor <name>":
		return runRemoveSecondFactor(cfg, cli.User.RemoveSecondFactor.Name, os.Stdout), true
	case command == "backup":
		return runBackup(cfg, cli.Backup), true
	case strings.HasPrefix(command, "restore"):
		return runRestore(cfg, cli.Restore), true
	case strings.HasPrefix(command, "upgrade-check"):
		return runUpgradeCheck(cfg, cli.Upgrade), true
	case command == "db migrate-to-postgres":
		return runDBMigrate(cli.DB.MigrateToPostgres, os.Stdout), true
	}
	return 0, false
}
