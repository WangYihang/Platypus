# Look-only (#710): where a reviewer should attack first

Look-only is enforced **by the agent**, on the link, regardless of what the
server asks (the server mark is advisory; see `internal/api/handler_hosts_v1.go`
`look_only`). The `serve_link_lookonly_test.go` "lying server" tests prove a
server that skips its own checks gains nothing. So the attack surface is the
agent's own gate and tables, in this order of risk:

1. **The command table** (`internal/agent/lookonly/command_table_data.go`) — the
   crux. For every allowed `(plugin, method)` it pins the program's absolute
   path and an argument matcher. The danger is an argument matcher that is too
   loose: one that still accepts an argument which turns a read into an action,
   a write, or an arbitrary-command/arbitrary-file read. Attack each
   pattern-based matcher hardest, because fixed-arg ones are easy to verify:
   - `matchLogDarwin` (`log show … --predicate <text>` via `reGrep`) — can a
     predicate value do more than filter?
   - the journald query args (`journalctl … --until=@… SYSLOG_IDENTIFIER=… -o
     json`) — field/selector injection, or an arg that writes.
   - anything using `reGrep` / `reLines` / a regex with a bounded repeat — try
     to smuggle a second token, a shell metacharacter, or a path traversal
     past the pattern.
   - the package/firewall/container readers that take a name or filter
     (`dpkg-query -W -f=…`, `crictl`, `nft`) — a crafted plugin config or host
     state that makes the reader emit an argument the matcher still passes.
   The CI test (`lookonly_gate_e2e_linux_test.go`) only proves allowed methods
   are **not self-refused**; it does **not** prove the matchers are tight.

2. **The method allowlist vs. what the plugin really does**
   (`allowedPluginMethods` in `gate.go`). A method classified "allowed" is
   trusted to only look. `config_audit` and `show_unit` are already refused for
   leaking secrets; re-audit every *other* allowed method for a hidden write,
   exec, outbound connection, or secret in its output — especially collectors
   that read file **contents**, `security_scan`, and any `list_*` that shells
   out. "Allowed" is a promise the reviewer should try to break.

3. **Gate ordering / bypass** (`internal/agent/serve_link.go`). The look-only
   stream check in `dispatchStream` runs before `takeNotice`, the
   `TCP_CONNECT`/`AGENT_END`/`AS_USER`/`DIRECT` special-cases, and
   `dispatchAgentStream` (which asks `deps.PluginStream` first). Confirm no
   handler can run ahead of the gate — in particular a **plugin-claimed
   stream** (`PluginStream`) for a stream type that is `Allow`/`Inspect`, and
   the `PLUGIN_MGMT` path (`lookOnlyAllowsMgmt`) for operations other than
   install/uninstall (enable, configure, get_logs).

4. **Version floor coverage** (`version_floor.go`). A plugin with **no** floor
   entry is not refused by the floor — only the method allowlist stops it. The
   test keeps every *allowed* plugin in the floor map; check that invariant
   holds and that no allowed plugin can slip in without a floor.

5. **host_funcs backstop.** The command table replaced the blunt host_funcs
   barrier. Confirm a plugin that reaches a host function to run a command is
   still gated (the command table is consulted on that path too), so the table
   is the single chokepoint, with no second way around it.

## Two behaviours to decide on (found during e2e, not bugs in the gate)

- **`off` vs the environment.** A host provisioned with `PLATYPUS_LOOK_ONLY=1`
  re-enables the mark from the environment on **every** start
  (`resolveLookOnly`: `if !state.Set && env -> Enable`). So
  `platypus-agent look-only off` does **not** stick across a restart on such a
  host. Intended (the env means "this host is look-only"), but it makes `off`
  only temporary there. Decide whether an explicit off-state should win over
  the env.
- **Foreground vs service restart.** `look-only on|off` restarts the agent in
  place only when it can find the agent's pid (a **service**-installed agent).
  A **foreground** agent has no such pid: the command sets the mark and reports
  that it takes effect at the next start. So "turning on ends open terminals,
  commands and forwarded ports" is immediate for a service agent and
  next-restart for a foreground one. The e2e demonstrates the effect by
  restarting explicitly.

## Not reproducible unprivileged (see MANUAL-systemd-check.md)

Real systemd/journald **data** needs a systemd PID 1; the e2e uses recording
stand-ins for `systemctl`/`journalctl` (argv recorded == table). Run the
ten-minute by-hand check on one real systemd host before 2.13.0.
