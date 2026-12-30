package lookonly

import "regexp"

// commandTable is the per-(plugin, method) allowlist of commands a look-only
// host may run, keyed plugin id → method → rules. A method with no entry here
// may run no command on a look-only host. The entries follow the audited plugin
// sources (and, for host_command methods, their manifests), and the patterns
// for the values that vary are drawn from what the web UI and the server-side
// inventory collector actually send (the CLI and HTTP API send nothing these
// methods do not): the gate lets real traffic pass and refuses the rest.
//
// Linux first: the methods a look-only host answers on Linux are gated here; the
// darwin and windows commands follow. A method still missing an entry is refused
// (the same as before), so entries land without regressing the rest.
var commandTable = map[string]map[string][]commandRule{
	// systemctl list-units. Real callers send only unit_type ("service", or
	// omitted — the plugin then defaults to "service"); state and pattern are
	// never sent. The gate still permits the documented shapes, bounded: a unit
	// type from the fixed set, states as a comma list of words from the fixed
	// set, and a glob pattern that cannot begin with '-' (so it can never be
	// read as an option), matching the server's own plainWord pre-check.
	"com.platypus.sys-systemd-linux": {
		"list_units": {{
			via:      ViaExec,
			programs: []string{"/usr/bin/systemctl", "/bin/systemctl"},
			args:     matcherFunc(matchListUnits),
		}},
		// collect_services: systemctl show with the property list that never
		// names ExecStart or Environment (they hold secrets), or OpenRC's
		// rc-status. Both argument lists are fixed — no request value reaches
		// them.
		"collect_services": {
			{
				via:      ViaExec,
				programs: []string{"/usr/bin/systemctl", "/bin/systemctl"},
				args: fixedArgs{
					"show", "--all", "--no-pager",
					"--property=Id,LoadState,ActiveState,SubState,Result,NRestarts,ExecMainCode,ExecMainStatus,ExecMainExitTimestamp,StateChangeTimestamp,Unit,LastTriggerUSec",
					"*.service", "*.timer",
				},
			},
			{
				via:      ViaExec,
				programs: []string{"/bin/rc-status"},
				args:     fixedArgs{"-f", "ini"},
			},
		},
	},

	// df -B 1 -T -P: fixed, no caller value.
	"com.platypus.sys-disk-linux": {
		"list_filesystems": {{
			via:      ViaExec,
			programs: []string{"/usr/bin/df", "/bin/df"},
			args:     fixedArgs{"-B", "1", "-T", "-P"},
		}},
	},

	// smartctl, read-only flags, then one /dev name the plugin discovered from
	// /sys/class/block (not a request value) and validated. The gate repeats the
	// /dev-name check and refuses anything else after the fixed flags.
	"com.platypus.sys-hardware-linux": {
		"collect_hardware": {{
			via:      ViaExec,
			programs: []string{"/usr/sbin/smartctl", "/usr/bin/smartctl"},
			args: fixedThenEach{
				prefix: []string{"--json=c", "-H", "-A", "-i", "-n", "standby"},
				tail:   reDevName,
				min:    1,
			},
		}},
	},

	// journalctl, read-only. Real callers set lines, and optionally unit,
	// priority, since, grep and the kernel flag, plus a before-cursor for "load
	// older"; they never send until, boot, reverse or after-cursor, so the gate
	// refuses those. matchJournaldQuery walks the flags in the plugin's emission
	// order and checks each value.
	"com.platypus.sys-journald-linux": {
		"query": {{
			via:      ViaExec,
			programs: []string{"/usr/bin/journalctl", "/bin/journalctl"},
			args:     matcherFunc(matchJournaldQuery),
		}},
	},

	// collect_auth_events: journalctl --reverse over the login journal. The line
	// count and the --until timestamp are computed by the plugin (not request
	// values); the field list and the match terms are fixed. The plugin also
	// reads the journal header to find the boot time.
	"com.platypus.sys-logins-linux": {
		"collect_auth_events": {{
			via:      ViaExec,
			programs: []string{"/usr/bin/journalctl", "/bin/journalctl"},
			args:     matcherFunc(matchAuthEvents),
		}},
	},

	// macOS readers. Each runs one fixed command, except sys-log-darwin query
	// (log show) whose start/end/predicate/max vary — matchLogDarwin checks them.
	"com.platypus.sys-procs-darwin": {
		"process_list": {execRule([]string{"/bin/ps"}, "-axwwo", "pid,ppid,user,%cpu,%mem,rss,stat,comm,args")},
	},
	"com.platypus.sys-services-darwin": {
		"list_units": {execRule([]string{"/bin/launchctl"}, "list")},
	},
	"com.platypus.sys-pkg-darwin": {
		"list_installed":  {execRule([]string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"}, "list", "--versions")},
		"list_upgradable": {execRule([]string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"}, "outdated", "--json=v2")},
	},
	"com.platypus.sys-disk-darwin": {
		"list_filesystems": {execRule([]string{"/bin/df"}, "-k", "-P")},
	},
	"com.platypus.sys-mounts-darwin": {
		"list_mounts": {execRule([]string{"/sbin/mount"})},
	},
	"com.platypus.sys-users-darwin": {
		"list_users": {
			execRule([]string{"/usr/bin/dscl"}, ".", "-readall", "/Users", "RealName", "UniqueID", "PrimaryGroupID", "NFSHomeDirectory", "UserShell", "RecordName"),
			execRule([]string{"/usr/bin/dscl"}, ".", "-readall", "/Groups", "PrimaryGroupID", "GroupMembership", "RecordName"),
		},
	},
	"com.platypus.sys-net-darwin": {
		"list_listeners":   {execRule([]string{"/usr/sbin/netstat"}, "-anv", "-p", "tcp")},
		"list_connections": {execRule([]string{"/usr/sbin/netstat"}, "-anv", "-p", "tcp")},
	},
	"com.platypus.sys-firewall-darwin": {
		"list_firewall_rules": {
			execRule([]string{"/sbin/pfctl"}, "-sr"),
			execRule([]string{"/sbin/pfctl"}, "-s", "info"),
		},
	},
	"com.platypus.sys-log-darwin": {
		"query": {{via: ViaExec, programs: []string{"/usr/bin/log"}, args: matcherFunc(matchLogDarwin)}},
	},

	// The package plugin detects its backend with /bin/sh probes, then runs that
	// backend's read-only query for the method. Every program and argument is a
	// plugin constant. list_upgradable and pending_updates share the update
	// listing; pending_updates also runs the security-marking commands.
	"com.platypus.sys-pkg-linux": {
		"list_installed":   pkgInstalledRules,
		"list_upgradable":  pkgUpdateRules,
		"pending_updates":  append(append([]commandRule{}, pkgUpdateRules...), pkgSecurityRules...),
		"changed_files":    pkgChangedRules,
		"config_checksums": pkgChecksumRules,
	},

	// host_command report methods: the agent runs the manifest's pinned
	// command for the name the plugin gives; the gate re-checks it here.
	"com.platypus.sys-databases-linux":   {"report": databasesReportRules},
	"com.platypus.sys-web-servers-linux": {"report": webServersReportRules},

	// collect_containers: the read-only docker/podman/crictl commands, per
	// runtime. Only the inspect commands take arguments beyond the constants —
	// container and image ids, each 64 hex digits (optionally sha256:-prefixed).
	"com.platypus.sys-containers-linux": {
		"collect_containers": containerRules,
	},

	// The firewall plugin probes for its tools with /bin/sh, then reads the
	// ruleset. Both methods read the same tools (nft, iptables-save/ip6tables-save
	// with an optional -V, ufw status, firewall-cmd --list-all).
	"com.platypus.sys-firewall-linux": {
		"list_firewall_rules": firewallRules,
		"firewall_state":      firewallRules,
	},

	// collect_devtools: rpm -qa with a fixed query format, then the compile-time
	// package patterns (never a request value). The gate pins the flags and the
	// format and checks each trailing pattern is a package glob that cannot be
	// read as an option.
	"com.platypus.sys-devtools-linux": {
		"collect_devtools": {{
			via:      ViaExec,
			programs: []string{"/usr/bin/rpm"},
			args: fixedThenEach{
				prefix: []string{"-qa", "--queryformat", `%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\n`},
				tail:   rePkgPattern,
				min:    1,
			},
		}},
	},
}

// unitTypes are the systemd unit types --type= accepts.
var unitTypes = words(
	"service", "socket", "target", "device", "mount", "automount",
	"swap", "timer", "path", "slice", "scope",
)

// unitStates are the load, active and common sub states --state= accepts. A
// comma list is allowed when every word is in this set.
var unitStates = words(
	// load
	"loaded", "not-found", "bad-setting", "error", "masked",
	// active
	"active", "reloading", "inactive", "failed", "activating", "deactivating", "maintenance",
	// common sub
	"running", "exited", "dead", "listening", "waiting", "plugged", "mounted",
	"start", "start-pre", "start-post", "stop", "stop-sigterm", "auto-restart",
)

var (
	// reUnitPattern is a unit glob: unit-name characters plus the globs * and ?,
	// never beginning with '-' so it cannot be read as an option. Length-capped.
	reUnitPattern = regexp.MustCompile(`^[A-Za-z0-9@%:._*?][A-Za-z0-9@%:._*?-]{0,254}$`)
	// reDevName is /dev/<name> where name is what the plugin validates (alnum,
	// '-', '_'), so the gate repeats it.
	reDevName = regexp.MustCompile(`^/dev/[A-Za-z0-9_-]{1,64}$`)
	// reJournalToken is a journald value that must not be read as an option and
	// carries no control character: a unit or a cursor. No leading '-', and no
	// NUL or newline (mirroring the plugin's validate_token).
	reJournalToken = regexp.MustCompile(`^[^-\x00\n][^\x00\n]*$`)
	// rePriority is a single syslog level the UI sends as a digit, or a level
	// word the plugin also accepts.
	rePriority = regexp.MustCompile(`^([0-7]|emerg|alert|crit|err|warning|notice|info|debug)$`)
	// reLines is the -n count: a positive integer.
	reLines = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
	// reGrep is a search value: any text without a NUL or newline (the plugin's
	// own rule), length-capped. It sits after --grep, so it is never read as an
	// option.
	reGrep = regexp.MustCompile(`^[^\x00\n]*$`)
	// reSinceAbsolute is the space-separated local datetime the UI sends
	// ("2026-01-31 08:00"), with optional seconds and optional time.
	reSinceAbsolute = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}( \d{2}:\d{2}(:\d{2})?)?$`)
	// reSinceRelative is the relative form the plugin documents ("1 hour ago").
	reSinceRelative = regexp.MustCompile(`^\d{1,9} (second|seconds|minute|minutes|hour|hours|day|days|week|weeks|month|months|year|years) ago$`)
	// reDarwinTS is the "log show" timestamp the darwin plugin derives from a
	// cursor: "YYYY-MM-DD HH:MM:SS.uuuuuu".
	reDarwinTS = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{6}$`)
	// rePkgPattern is an rpm query pattern: it begins with an alphanumeric (so it
	// is never read as an option) and otherwise uses package-name characters and
	// the glob the plugin builds from its compile-time list ("python[0-9]*").
	rePkgPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+*\[\]-]*$`)
	// reAuthCount is the plugin-computed -n value (it may be 0).
	reAuthCount = regexp.MustCompile(`^[0-9]{1,9}$`)
	// reAuthUntil is the plugin-computed --until=@<seconds>.<micros> cutoff.
	reAuthUntil = regexp.MustCompile(`^--until=@[0-9]{1,19}\.[0-9]{6}$`)
)

// authTags are the syslog identifiers collect_auth_events matches on, in the
// order the plugin lists them (crate::message::TAGS).
var authTags = []string{"sshd", "sshd-session", "sshd-auth", "sudo", "sudo-rs", "su", "su-l"}

// authFields is the --output-fields= value the plugin asks for (dropped only on
// an old systemd that does not know the flag).
const authFields = "--output-fields=MESSAGE,SYSLOG_IDENTIFIER,SYSLOG_PID,_PID,_UID,_EXE"

// execRule is a host_exec rule for one program (plus fallback paths) with a
// fixed argument vector.
func execRule(programs []string, args ...string) commandRule {
	return commandRule{via: ViaExec, programs: programs, args: fixedArgs(args)}
}

// hostCmdRule is a host_command rule: the plugin names a manifest command and
// the agent runs the manifest's pinned program and arguments, which the gate
// re-checks here. TestCommandTable_MatchesManifests keeps these in step with
// the signed manifests, so a manifest command that changed or that writes is
// caught, not run.
func hostCmdRule(programs []string, args ...string) commandRule {
	return commandRule{via: ViaCommand, programs: programs, args: fixedArgs(args)}
}

// The database and web-server report commands, copied from the signed manifests
// (internal/server/sysplugins/embedded/.../plugin.yaml) and verified against
// them by TestCommandTable_MatchesManifests. All are read-only queries.
var (
	databasesReportRules = []commandRule{
		hostCmdRule([]string{"/usr/bin/psql", "/usr/local/bin/psql"}, "-XwAtq", "-h", "/run/postgresql", "-p", "5432", "-d", "dbname=postgres application_name=platypus connect_timeout=3 passfile=/dev/null options='-c search_path=pg_catalog,pg_temp -c default_transaction_read_only=on -c statement_timeout=5000'", "-c", "SELECT json_build_object( 'version', split_part(current_setting('server_version'), ' ', 1), 'max', current_setting('max_connections')::int, 'connections', (SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend' AND pid <> pg_backend_pid()), 'replica', pg_is_in_recovery(), 'receiving', r.receiving, 'delay', CASE WHEN NOT pg_is_in_recovery() THEN NULL WHEN r.receiving AND pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0 ELSE greatest(0, extract(epoch FROM now() - pg_last_xact_replay_timestamp()))::bigint END, 'replicas', (SELECT coalesce(json_agg(json_build_object( 'name', concat_ws(' ', host(client_addr), application_name), 'state', state, 'delay', extract(epoch FROM replay_lag)::bigint, 'bytes', CASE WHEN NOT pg_is_in_recovery() THEN greatest(0, pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn))::bigint END)), '[]') FROM pg_stat_replication)) FROM (SELECT EXISTS (SELECT 1 FROM pg_stat_wal_receiver WHERE status = 'streaming') AS receiving) r", "-c", "SELECT json_object_agg(datname, pg_database_size(oid)) FROM pg_database WHERE datallowconn AND has_database_privilege(oid, 'CONNECT')"),
		hostCmdRule([]string{"/usr/bin/mariadb", "/usr/bin/mysql"}, "--no-defaults", "--skip-local-infile", "--protocol=socket", "--user=root", "--skip-password", "--connect-timeout=3", "--batch", "--skip-column-names", "-e", "SELECT @@version, @@max_connections, @@socket; SHOW GLOBAL STATUS LIKE 'Threads_connected'"),
		hostCmdRule([]string{"/usr/bin/mariadb", "/usr/bin/mysql"}, "--no-defaults", "--skip-local-infile", "--protocol=socket", "--user=root", "--skip-password", "--connect-timeout=3", "--batch", "-e", "SHOW REPLICA STATUS\\G"),
		hostCmdRule([]string{"/usr/bin/mariadb", "/usr/bin/mysql"}, "--no-defaults", "--skip-local-infile", "--protocol=socket", "--user=root", "--skip-password", "--connect-timeout=3", "--batch", "-e", "SHOW SLAVE STATUS\\G"),
		hostCmdRule([]string{"/usr/bin/mariadb", "/usr/bin/mysql"}, "--no-defaults", "--skip-local-infile", "--protocol=socket", "--user=root", "--skip-password", "--connect-timeout=3", "--batch", "--skip-column-names", "-e", "/*M!100100 SET SESSION max_statement_time=5 */; /*!80000 SET SESSION max_execution_time=5000, information_schema_stats_expiry=0 */; SELECT table_schema, SUM(data_length + index_length) FROM information_schema.tables WHERE table_type = 'BASE TABLE' GROUP BY table_schema"),
		hostCmdRule([]string{"/usr/bin/redis-cli", "/usr/local/bin/redis-cli", "/usr/bin/valkey-cli"}, "-h", "127.0.0.1", "-p", "6379", "INFO"),
	}

	webServersReportRules = []commandRule{
		hostCmdRule([]string{"/usr/sbin/nginx", "/usr/local/nginx/sbin/nginx"}, "-V"),
		hostCmdRule([]string{"/usr/sbin/nginx", "/usr/local/nginx/sbin/nginx"}, "-t", "-q"),
		hostCmdRule([]string{"/usr/bin/caddy", "/usr/local/bin/caddy"}, "version"),
		hostCmdRule([]string{"/usr/bin/caddy", "/usr/local/bin/caddy"}, "adapt", "--config", "/etc/caddy/Caddyfile"),
	}
)

// matchPkgProbe accepts the detection the package plugin runs before any backend
// command: `/bin/sh -c "command -v <manager>"` for each supported manager, and
// `id -u`. Nothing else is a valid -c script here.
func matchPkgProbe(args []string) bool {
	if len(args) != 2 || args[0] != "-c" {
		return false
	}
	switch args[1] {
	case "command -v dpkg-query", "command -v dnf", "command -v yum",
		"command -v zypper", "command -v pacman", "command -v apk", "id -u":
		return true
	}
	return false
}

// Package-manager command rules. The programs and arguments are the plugin's
// compile-time constants; no request value reaches any of them (list_installed's
// query and config_checksums' paths filter the output, not the command line).
var (
	pkgProbe = commandRule{via: ViaExec, programs: []string{"/bin/sh"}, args: matcherFunc(matchPkgProbe)}

	// list_installed, one per backend.
	pkgInstalledRules = []commandRule{
		pkgProbe,
		execRule([]string{"/usr/bin/dpkg-query"}, "-W", `-f=${Package}\t${Version}\t${Architecture}\t${source:Package}\t${source:Version}\t${db:Status-Abbrev}\n`),
		execRule([]string{"/usr/bin/rpm"}, "-qa", "--qf", `%{NAME}\t%|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\t%{ARCH}\t%{SOURCERPM}\n`),
		execRule([]string{"/usr/bin/pacman"}, "-Q"),
		execRule([]string{"/sbin/apk"}, "--no-network", "list", "--installed"),
	}

	// The updates listing (list_upgradable and pending_updates both run these).
	pkgUpdateRules = []commandRule{
		pkgProbe,
		execRule([]string{"/usr/bin/apt"}, "-o", "Dir::Cache::pkgcache=", "-o", "Dir::Cache::srcpkgcache=", "list", "--upgradable", "-a"),
		execRule([]string{"/usr/bin/apt-cache"}, "-o", "Dir::Cache::pkgcache=", "-o", "Dir::Cache::srcpkgcache=", "policy"),
		execRule([]string{"/usr/bin/apt-config"}, "dump"),
		execRule([]string{"/usr/bin/dnf"}, "-C", "-q", "--setopt=exit_on_lock=True", "list", "--upgrades"),
		execRule([]string{"/usr/bin/dnf"}, "-C", "-q", "list", "--upgrades"),
		execRule([]string{"/usr/bin/yum"}, "-C", "-q", "check-update"),
		execRule([]string{"/usr/bin/zypper"}, "--non-interactive", "--no-refresh", "--xmlout", "list-updates"),
		execRule([]string{"/usr/bin/setpriv"}, "--reuid=65534", "--regid=65534", "--clear-groups", "/usr/bin/zypper", "--non-interactive", "--no-refresh", "--xmlout", "list-updates"),
		execRule([]string{"/usr/bin/pacman"}, "-Qu"),
		execRule([]string{"/sbin/apk"}, "--no-network", "list", "--upgradable"),
	}

	// The extra commands pending_updates runs to mark which updates are security
	// ones (advisories, patches, and the rpm key list).
	pkgSecurityRules = []commandRule{
		execRule([]string{"/usr/bin/dnf"}, "-C", "-q", "--setopt=exit_on_lock=True", "updateinfo", "list", "--updates"),
		execRule([]string{"/usr/bin/dnf"}, "-C", "-q", "advisory", "list", "--updates", "--json"),
		execRule([]string{"/usr/bin/zypper"}, "--non-interactive", "--no-refresh", "--xmlout", "list-patches"),
		execRule([]string{"/usr/bin/setpriv"}, "--reuid=65534", "--regid=65534", "--clear-groups", "/usr/bin/zypper", "--non-interactive", "--no-refresh", "--xmlout", "list-patches"),
		execRule([]string{"/usr/bin/rpm"}, "-q", "gpg-pubkey", "--qf", `>%{VERSION}\n%{PUBKEYS}\n`),
		execRule([]string{"/usr/bin/rpm"}, "-qa", "--qf", `%{NAME}\t%|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\t%{ARCH}\t%{SOURCERPM}\n`),
	}

	// changed_files: the per-backend verify commands.
	pkgChangedRules = []commandRule{
		pkgProbe,
		execRule([]string{"/usr/bin/dpkg"}, "--verify"),
		execRule([]string{"/usr/bin/rpm"}, "-Va", "--nodeps", "--noscripts", "--nomtime", "--nomode", "--nouser", "--nogroup"),
		execRule([]string{"/usr/bin/pacman"}, "-Qkk"),
		execRule([]string{"/sbin/apk"}, "--no-network", "audit", "--system"),
	}

	// config_checksums: the per-backend config-file listings.
	pkgChecksumRules = []commandRule{
		pkgProbe,
		execRule([]string{"/usr/bin/dpkg-query"}, "-W", "-f", `=${Package}\n${Conffiles}\n`),
		execRule([]string{"/usr/bin/rpm"}, "-qa", "--configfiles", "--dump", "--qf", `=%{NAME}\n`),
		execRule([]string{"/usr/bin/pacman"}, "-Qii"),
		execRule([]string{"/sbin/apk"}, "--no-network", "audit", "--check-permissions", "/etc"),
	}
)

// firewallProbePaths are the absolute tool paths the firewall plugin probes for
// with `/bin/sh -c "command -v <path> >/dev/null 2>&1"`.
var firewallProbePaths = []string{
	"/usr/sbin/nft", "/sbin/nft",
	"/sbin/iptables-save", "/usr/sbin/iptables-save",
	"/sbin/ip6tables-save", "/usr/sbin/ip6tables-save",
	"/usr/sbin/ufw", "/usr/bin/firewall-cmd",
}

// firewallProbeScripts is the set of -c scripts the firewall probe may run.
var firewallProbeScripts = func() map[string]bool {
	m := make(map[string]bool, len(firewallProbePaths))
	for _, p := range firewallProbePaths {
		m["command -v "+p+" >/dev/null 2>&1"] = true
	}
	return m
}()

func matchFirewallProbe(args []string) bool {
	return len(args) == 2 && args[0] == "-c" && firewallProbeScripts[args[1]]
}

// firewallRules are the firewall plugin's read-only commands, shared by
// list_firewall_rules and firewall_state (both read the same tools).
var firewallRules = []commandRule{
	{via: ViaExec, programs: []string{"/bin/sh"}, args: matcherFunc(matchFirewallProbe)},
	execRule([]string{"/usr/sbin/nft", "/sbin/nft"}, "list", "ruleset"),
	execRule([]string{"/sbin/iptables-save", "/usr/sbin/iptables-save"}),
	execRule([]string{"/sbin/iptables-save", "/usr/sbin/iptables-save"}, "-V"),
	execRule([]string{"/sbin/ip6tables-save", "/usr/sbin/ip6tables-save"}),
	execRule([]string{"/sbin/ip6tables-save", "/usr/sbin/ip6tables-save"}, "-V"),
	execRule([]string{"/usr/sbin/ufw"}, "status", "numbered"),
	execRule([]string{"/usr/bin/firewall-cmd"}, "--list-all"),
}

// reContainerID is a container or image id the container plugin may append to
// an inspect command: 64 lowercase hex digits, optionally with a sha256: prefix
// (the plugin's own valid_id). Nothing else in collected output becomes an
// argument.
var reContainerID = regexp.MustCompile(`^(sha256:)?[0-9a-f]{64}$`)

// idsRule is a host_exec rule whose fixed prefix is followed by one or more
// container/image ids.
func idsRule(programs []string, prefix ...string) commandRule {
	return commandRule{via: ViaExec, programs: programs, args: fixedThenEach{prefix: prefix, tail: reContainerID, min: 1}}
}

// containerRules are the read-only commands of the container plugin, per
// runtime. Only the two inspect commands take ids; every other argument is a
// constant. The pinned PATH and DOCKER_HOST keep a command from being pointed at
// another machine.
var (
	dockerPaths = []string{"/usr/bin/docker", "/usr/local/bin/docker", "/snap/bin/docker"}
	podmanPaths = []string{"/usr/bin/podman", "/usr/local/bin/podman"}
	crictlPaths = []string{"/usr/bin/crictl", "/usr/local/bin/crictl"}

	containerRules = []commandRule{
		// docker
		execRule(dockerPaths, "--version"),
		execRule(dockerPaths, "info", "--format", "{{json .ServerVersion}} {{json .Warnings}}"),
		execRule(dockerPaths, "ps", "--all", "--quiet", "--no-trunc"),
		idsRule(dockerPaths, "inspect", "--type", "container"),
		execRule(dockerPaths, "image", "ls", "--quiet", "--no-trunc"),
		idsRule(dockerPaths, "image", "inspect"),
		// podman (same but for the version format)
		execRule(podmanPaths, "--version"),
		execRule(podmanPaths, "info", "--format", "{{json .Version.Version}} {{json .Host.Security.Rootless}}"),
		execRule(podmanPaths, "ps", "--all", "--quiet", "--no-trunc"),
		idsRule(podmanPaths, "inspect", "--type", "container"),
		execRule(podmanPaths, "image", "ls", "--quiet", "--no-trunc"),
		idsRule(podmanPaths, "image", "inspect"),
		// crictl
		execRule(crictlPaths, "--version"),
		execRule(crictlPaths, "version"),
		execRule(crictlPaths, "ps", "--all", "--quiet", "--no-trunc"),
		idsRule(crictlPaths, "inspect", "--output", "json"),
		execRule(crictlPaths, "images", "--output", "json"),
	}
)

// words makes a set from its arguments.
func words(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// validSince reports whether a --since/--until value is one real callers send:
// the UI's space-separated datetime, a documented relative phrase, or the day
// words. Not RFC3339 or an epoch number — the UI sends neither.
func validSince(s string) bool {
	switch s {
	case "today", "yesterday", "now":
		return true
	}
	return reSinceAbsolute.MatchString(s) || reSinceRelative.MatchString(s)
}

// matchListUnits accepts `list-units` with the fixed flags, then an optional
// --type= from the fixed set, an optional --state= of comma-listed words from
// the fixed set, and an optional glob pattern — in that order, nothing else.
func matchListUnits(args []string) bool {
	head := []string{"list-units", "--all", "--no-legend", "--no-pager", "--plain"}
	if len(args) < len(head) {
		return false
	}
	for i, h := range head {
		if args[i] != h {
			return false
		}
	}
	rest := args[len(head):]
	i := 0
	if i < len(rest) {
		if t, ok := cutPrefix(rest[i], "--type="); ok {
			if !unitTypes[t] {
				return false
			}
			i++
		}
	}
	if i < len(rest) {
		if s, ok := cutPrefix(rest[i], "--state="); ok {
			if !allWords(s, unitStates) {
				return false
			}
			i++
		}
	}
	if i < len(rest) {
		if !reUnitPattern.MatchString(rest[i]) {
			return false
		}
		i++
	}
	return i == len(rest)
}

// matchJournaldQuery accepts the journald flags in the plugin's emission order:
// the fixed head, then optional -u/-p/--since/--grep, the kernel transport, and
// a before-cursor branch (--cursor <c> -r). until, boot, a standalone -r and
// --after-cursor are never sent by a caller, so they are refused.
func matchJournaldQuery(args []string) bool {
	head := []string{"--no-pager", "-o", "json", "-n"}
	if len(args) < len(head)+1 {
		return false
	}
	for i, h := range head {
		if args[i] != h {
			return false
		}
	}
	if !reLines.MatchString(args[len(head)]) {
		return false
	}
	rest := args[len(head)+1:]
	i := 0
	if i < len(rest) && rest[i] == "-u" {
		if i+1 >= len(rest) || !reJournalToken.MatchString(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "-p" {
		if i+1 >= len(rest) || !rePriority.MatchString(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "--since" {
		if i+1 >= len(rest) || !validSince(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "--grep" {
		if i+1 >= len(rest) || !reGrep.MatchString(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "_TRANSPORT=kernel" {
		i++
	}
	if i < len(rest) && rest[i] == "--cursor" {
		if i+2 >= len(rest) || !reJournalToken.MatchString(rest[i+1]) || rest[i+2] != "-r" {
			return false
		}
		i += 3
	}
	return i == len(rest)
}

// matchAuthEvents accepts the two journalctl shapes collect_auth_events issues:
// the boot-header read (`--no-pager --header`), and the --reverse listing — the
// fixed head, a plugin-computed line count and --until cutoff, the optional
// field list, then no match term (any), the root term (_UID=0), or the login
// terms (the two facilities and every tag, in order). Nothing else.
func matchAuthEvents(args []string) bool {
	if len(args) == 2 && args[0] == "--no-pager" && args[1] == "--header" {
		return true
	}
	head := []string{"--no-pager", "-o", "json", "--reverse", "-n"}
	if len(args) < len(head)+2 {
		return false
	}
	for i, h := range head {
		if args[i] != h {
			return false
		}
	}
	if !reAuthCount.MatchString(args[len(head)]) || !reAuthUntil.MatchString(args[len(head)+1]) {
		return false
	}
	rest := args[len(head)+2:]
	if len(rest) > 0 && rest[0] == authFields {
		rest = rest[1:]
	}
	if len(rest) == 0 { // Matching::Any
		return true
	}
	if len(rest) == 1 && rest[0] == "_UID=0" { // Matching::Root
		return true
	}
	// Matching::Logins: both facilities, then a term per tag, in order.
	want := []string{"SYSLOG_FACILITY=4", "SYSLOG_FACILITY=10"}
	for _, t := range authTags {
		want = append(want, "SYSLOG_IDENTIFIER="+t)
	}
	if len(rest) != len(want) {
		return false
	}
	for i, w := range want {
		if rest[i] != w {
			return false
		}
	}
	return true
}

// validLogTime accepts a "log show" --start/--end value: the UI's since forms
// or the darwin timestamp the plugin derives from a cursor.
func validLogTime(s string) bool {
	return validSince(s) || reDarwinTS.MatchString(s)
}

// matchLogDarwin accepts `log show` in the darwin plugin's emission order: the
// fixed head, then an optional --start <time> or --last boot, an optional
// --end <time>, an optional --predicate (a composed read-only query string, a
// value that cannot be read as an option), and the required --max <n>.
func matchLogDarwin(args []string) bool {
	head := []string{"show", "--style", "ndjson", "--info", "--debug"}
	if len(args) < len(head)+2 {
		return false
	}
	for i, h := range head {
		if args[i] != h {
			return false
		}
	}
	rest := args[len(head):]
	i := 0
	if i < len(rest) && rest[i] == "--start" {
		if i+1 >= len(rest) || !validLogTime(rest[i+1]) {
			return false
		}
		i += 2
	} else if i+1 < len(rest) && rest[i] == "--last" && rest[i+1] == "boot" {
		i += 2
	}
	if i < len(rest) && rest[i] == "--end" {
		if i+1 >= len(rest) || !validLogTime(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i < len(rest) && rest[i] == "--predicate" {
		if i+1 >= len(rest) || !reGrep.MatchString(rest[i+1]) {
			return false
		}
		i += 2
	}
	if i >= len(rest) || rest[i] != "--max" {
		return false
	}
	if i+1 >= len(rest) || !reLines.MatchString(rest[i+1]) {
		return false
	}
	i += 2
	return i == len(rest)
}

// cutPrefix is strings.CutPrefix, inlined to keep this file's imports minimal.
func cutPrefix(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):], true
	}
	return "", false
}

// allWords reports whether every comma-separated piece of s is in set, and
// there is at least one. An empty piece (a stray or trailing comma) fails.
func allWords(s string, set map[string]bool) bool {
	if s == "" {
		return false
	}
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			if !set[s[start:i]] {
				return false
			}
			start = i + 1
		}
	}
	return true
}
