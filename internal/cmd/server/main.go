// Package server is the program platypus-server: its flags and subcommands.
//
// @title           Platypus API
// @version         1.0
// @description     REST API for managing agent sessions, file transfer, and tunnels.
// @description     Authenticated endpoints take a Bearer token: a session from POST /api/v1/auth/login, or a personal access token. Without a valid one they answer 401 unauthenticated.
// @description     Errors are JSON with error (text for people) and code (stable, for programs); docs/api.md lists the codes. Any route can also answer 500 internal, and one that takes a body 413 too_large or 408 request_timeout.
// @BasePath        /
//
// The groups of the API reference, in its order.
//
// @tag.name        projects
// @tag.description Projects, their members and settings.
// @tag.x-title     Projects
// @tag.name        hosts
// @tag.description The hosts of a project: list, approve, tag and archive them, and what they use.
// @tag.x-title     Hosts
// @tag.name        agents
// @tag.description The agent on a host: its system, and upgrades of one or many.
// @tag.x-title     Agents
// @tag.name        sessions
// @tag.description Which agents are connected.
// @tag.x-title     Sessions
// @tag.name        topology
// @tag.description How the agents reach the server, and what goes through each link.
// @tag.x-title     Topology
// @tag.name        bulk-rpc
// @tag.description One command, connection test or plugin call on up to 500 hosts.
// @tag.x-title     Commands and calls on many hosts
// @tag.name        bulk-tasks
// @tag.description Work on many hosts that goes on by itself: follow, cancel and retry it.
// @tag.x-title     Bulk tasks
// @tag.name        scripts
// @tag.description Saved scripts, where they run and when.
// @tag.x-title     Scripts
// @tag.name        package-updates
// @tag.description Look for updates of the packages on hosts, and install them.
// @tag.x-title     Package updates
// @tag.name        ssh-keys
// @tag.description Add SSH keys on hosts, remove them, and undo that.
// @tag.x-title     SSH keys
// @tag.name        files
// @tag.description List, read, write and copy the files of a host.
// @tag.x-title     Files
// @tag.name        transfers
// @tag.description Copies of files, running and past.
// @tag.x-title     Transfers
// @tag.name        tunnels
// @tag.description Port forwarding through a host.
// @tag.x-title     Tunnels
// @tag.name        desktops
// @tag.description Remote desktops: who may open which, and opening one.
// @tag.x-title     Remote desktops
// @tag.name        ssh
// @tag.description Hosts for your own ssh, scp, rsync and editors, and whether a project allows that.
// @tag.x-title     SSH
// @tag.name        recordings
// @tag.description Recorded terminals and desktops.
// @tag.x-title     Recordings
// @tag.name        inventory
// @tag.description What the server knows of the software, accounts, network and settings of a host, and how it changed.
// @tag.x-title     Inventory
// @tag.name        security
// @tag.description Findings of the security scans and audits.
// @tag.x-title     Security
// @tag.name        inspections
// @tag.description Checks that run on a schedule, and their results.
// @tag.x-title     Inspections
// @tag.name        alerts
// @tag.description Alerts, their rules, the channels that send them, and mutes.
// @tag.x-title     Alerts
// @tag.name        activities
// @tag.description Who did what.
// @tag.x-title     Activity log
// @tag.name        plugins
// @tag.description Plugins on hosts, the marketplace, and trusted publishers.
// @tag.x-title     Plugins
// @tag.name        resumable-jobs
// @tag.description Long plugin jobs on one host, and their schedules.
// @tag.x-title     Resumable jobs
// @tag.name        enrollment
// @tag.description Tokens and install links for new hosts.
// @tag.x-title     Enrollment
// @tag.name        install
// @tag.description What an install command needs to know of the server.
// @tag.x-title     Install
// @tag.name        pki
// @tag.description The certificate authority of a project and the certificates of its agents.
// @tag.x-title     Certificates
// @tag.name        secrets
// @tag.description Secrets of a project for its plugins.
// @tag.x-title     Secrets
// @tag.name        auth
// @tag.description Sessions, and codes for programs.
// @tag.x-title     Signing in
// @tag.name        account
// @tag.description Your access tokens and your second factor.
// @tag.x-title     Account
// @tag.name        users
// @tag.description The accounts on the server.
// @tag.x-title     Users
// @tag.name        roles
// @tag.description Roles and the permissions in them.
// @tag.x-title     Roles
// @tag.name        settings
// @tag.description Settings of the whole server.
// @tag.x-title     Settings
// @tag.name        info
// @tag.description The version and state of the server.
// @tag.x-title     Server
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
func Main() int { return MainOf(server.Edition{}) }

// MainOf is Main for the program of an edition.
func MainOf(edition server.Edition) int {
	server.UseEdition(edition)
	cli, command := parseFlags(edition.Options)
	cfg := &cli.Options
	if code, ok := runSubcommand(cli, command); ok {
		return code
	}
	if command != "serve" { // of the edition
		return edition.Command(cfg, command)
	}
	server.Run(cfg)
	return 0
}

// serverCLI is the kong command tree: the server options at the top
// level (shared by every command) plus the subcommands. With no
// command the server runs, so existing invocations keep working.
type serverCLI struct {
	config.Options
	kong.Plugins // server.Edition.Options, if there are any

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
func parseFlags(more server.EditionOptions) (*serverCLI, string) {
	var cli serverCLI
	if more != nil {
		cli.Plugins = kong.Plugins{more}
	}
	parser, err := config.NewParser(&cli,
		kong.Name("platypus-server"),
		kong.Description("Platypus host management hub. Configure via flags, PLATYPUS_* env vars or a YAML file (--config); see docs/configuration.md."),
		kong.Vars{"version": version.Full()},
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
	if err := cli.resolve(); err != nil {
		exitConfigError(err)
	}
	command := kctx.Command()
	// config print and healthcheck validate on their own terms; the offline
	// db maintenance commands take their databases on the flags and do not
	// need the full server configuration (KEK, external-addr, …) to be valid.
	// So do backup, restore and upgrade-check, which check what they need themselves.
	if command != "config print" && command != "healthcheck" && command != "pre-stop" && command != "objects migrate" &&
		command != "backup" && !strings.HasPrefix(command, "upgrade-check") && !strings.HasPrefix(command, "restore") && !strings.HasPrefix(command, "db ") {
		if err := cli.check(); err != nil {
			exitConfigError(err)
		}
	}
	return &cli, command
}

func (c *serverCLI) resolve() error {
	err := c.Resolve()
	for _, more := range c.Plugins {
		err = errors.Join(err, more.(server.EditionOptions).Resolve())
	}
	return err
}

func (c *serverCLI) check() error {
	err := c.Check()
	for _, more := range c.Plugins {
		err = errors.Join(err, more.(server.EditionOptions).Check())
	}
	return err
}

// exitConfigError reports a configuration error without the --help
// dump kong would add, so the actionable message stays visible.
func exitConfigError(err error) {
	fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
	os.Exit(1)
}

// runConfigPrint implements `platypus-server config print` and returns
// the process exit code.
func runConfigPrint(cli *serverCLI) int {
	if err := config.Print(os.Stdout, &cli.Options, cli.Plugins...); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	if err := cli.check(); err != nil {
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
		return runConfigPrint(cli), true
	case command == "healthcheck":
		return runHealthcheck(cfg, cli.Health, os.Stderr), true
	case command == "pre-stop":
		return runPreStop(cli.PreStop), true
	case command == "objects migrate":
		return runObjects(cfg, cli.Objects.Migrate, os.Stdout), true
	case strings.HasPrefix(command, "link-key"):
		return runLinkKey(cfg, strings.TrimSpace(strings.TrimPrefix(command, "link-key")), os.Stdout), true
	case strings.HasPrefix(command, "user "):
		return runUser(cfg, cli.User, strings.TrimPrefix(command, "user "), os.Stdout), true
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
