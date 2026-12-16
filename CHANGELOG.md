# Changelog

Notable, breaking, or operator-facing changes.  Grouped by sprint
phase tag (e.g. M0, I3a) so commits are easy to locate.

## Unreleased

### Breaking changes

- **#427** The activity log coalesces repeated reads. Listing a
  directory (`file.list`), stat-ing a path (`file.stat`) and reading
  host info (`agent.sysinfo`) by the same actor (user or token, from
  the same IP) on the same host and target, with the same parameters,
  within 5 minutes of the first call now update one row instead of
  adding one per call. Only these allow-listed reads coalesce, and only
  when they succeed; writes, deletes, uploads, downloads, command
  execution, sessions, auth and permission changes and denied or failed
  calls are still recorded one row per call. Retention is unchanged
  (kept forever by default). The activities API and JSONL export add
  `count`, `first_at` and `last_at` to every item (`at` stays the first
  call; `count` is 1 on an ordinary row); CSV export appends the same
  three columns. Search (`q`) is now full-text (SQLite FTS5) over
  action, target label and meta: each word matches as a word prefix
  ("pass" finds `/etc/passwd`, "asswd" no longer does) and all words
  must match. `include_total` counts at most 10,000 rows and sets
  `total_capped` beyond that; the UI shows "10,000+". Migration
  000041 builds the search index for existing rows on first start.
  The search box waits 300ms after typing before it queries.

- **#411** Archiving a host cancels its running and paused resumable
  jobs, with the reason `host archived` on each; they used to stay
  paused forever. Project-wide schedules skip archived hosts. The agent
  now refuses a plugin install whose manifest's `requires_features`
  names a feature it does not support (error code
  `needs_agent_upgrade`, message `<id>@<version>: needs agent upgrade:
  missing feature X`), covering installs that bypass the server's gate.
  `docs/swagger.{json,yaml}` is regenerated and now also documents the
  plugin install routes and their 409 responses, host logs, activity
  listing and install trust/platforms; `task lint -- docs` fails when
  the spec is out of date with the handler annotations.

- **#418** Server logs go to **stdout** (they went to stderr), as JSON
  (including lines from libraries that used Go's default logger), and
  the server no longer writes `./platypus.log` by default:
  `--log-file` / `PLATYPUS_LOG_FILE` now defaults to empty. Set it to
  keep a file; it is now rotated by size (`--log-file-max-size`, 100
  MiB, `--log-file-max-backups`, 5). The agent logs JSON to stderr by
  default; `--log-format text` restores text. Agents forward their own
  and their plugins' warnings and errors to the server over the agent
  link (level per project in Settings, default `warn`), the server
  writes them to its log with project/host/plugin labels and can
  export logs over OTLP (`OTEL_LOGS_EXPORTER`, off by default). The
  plugin **Logs** drawer and the new host **Logs** panel read the
  server's recent window; `GET .../agents/:agent_id/plugins/:id/logs`
  is no longer used by the UI. See docs/observability.md#logging.

- **#428** The Makefile is gone; builds run through `Taskfile.yml`
  (go-task v3.55.0, via `scripts/task`). The verbs `build`, `dev`,
  `test`, `lint`, `fmt`, `check`, `gen`, `plugins`, `image`,
  `release` and `clean` cover Go, the frontend, the docs site and the
  plugins; `task test -- go` style arguments narrow them.
  `make check` is `task check`, `make check-complexity` is
  `task complexity:check`, `make complexity-baseline` is
  `task complexity:baseline`, `make releases` is `task release:dev`,
  `make stage-system-plugins` is `task plugins:stage`, and the
  `desktop-*`, `web-ui-serve` and `e2e*` targets moved under the
  `desktop:`, `web-ui:` and `e2e:` namespaces. `scripts/task --list`
  shows them all.

- **M0** Plugin id `com.platypus.sys-procs` renamed to
  `com.platypus.sys-procs-linux`.  The Go variant
  `com.platypus.sys-procs-go` renamed to
  `com.platypus.sys-procs-linux-go`.  The plugin's RPC and
  capabilities are unchanged; only the id moved to align with the
  per-OS naming convention now used across `sys-disk-linux`,
  `sys-systemd-linux`, `sys-journald-linux`.

  Operators with `baseline_plugin_ids` referencing the old id
  must update their host config / install tokens to the new id;
  an unmigrated reference will surface as `plugin_not_installed`
  on the next reconcile.  No compat shim is installed.

  Sibling plugins `sys-procs-darwin` and `sys-procs-windows` ship
  in the M1a / M1b commits later in Sprint 2.

- **I3a** Plugin id `com.platypus.sys-tunnel-pull` (and its Go
  counterpart `com.platypus.sys-tunnel-pull-go`) deleted; the TCP
  forwarding role is now owned by `com.platypus.sys-tunnel-tcp`
  with the same wire stream type (`STREAM_TYPE_TUNNEL_PULL`).
  Operators using the old id in their baseline must update.

### New plugins (Sprint 1)

- `com.platypus.sys-systemd-linux` — three RPCs over `systemctl`
- `com.platypus.sys-journald-linux` — `query` over `journalctl -o json`
- `com.platypus.sys-tunnel-tcp` — replaces `sys-tunnel-pull`
- `com.platypus.sys-disk-linux` — filesystem usage via `df -B1 -T -P`

### New REST endpoints (Sprint 1, K-phase)

- `POST /api/v1/projects/:pid/agents/bulk/plugin_call`
- `POST /api/v1/projects/:pid/agents/bulk/exec`
- `POST /api/v1/projects/:pid/agents/bulk/sys_info`
