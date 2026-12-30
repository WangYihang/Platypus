# Look-only end-to-end in containers (#710)

`run.py` stands up a real `platypus-server` and a real `platypus-agent` — the
agent in **look-only** mode — in throwaway Docker containers, and drives plugin
methods through the public REST API (`/api/v1`). Because the call goes
server → agent over the real link, the request gate, the per-(plugin, method)
command gate and the version floor are all in the path, exactly as on a real
host. It is a script you run by hand or nightly, not a `go test`.

```
# build the binaries first (static, so they run in a plain debian image)
cd <repo> && CGO_ENABLED=0 go build -o build/platypus-server ./cmd/platypus-server
             CGO_ENABLED=0 go build -o build/platypus-agent  ./cmd/platypus-agent
# then
python3 scripts/lookonly-e2e/run.py          # --keep leaves the containers up
```

Needs Docker reachable from the shell (start `dockerd` if it is not running).
Everything it creates is named `lo-e2e-*` and removed at the end.

## What it checks

- **Allowed readers answer.** Every allowed Linux (plugin, method) is driven —
  the "live list" ones through `POST /agents/bulk/plugin_call`, the collector
  ones through their own `.../<collector>/refresh` endpoint, the file reads
  through `GET .../fs/list|stat` — and none comes back `host_look_only`.
- **Refused methods are refused.** `unit_action`, `config_audit`, and the file
  byte readers (`file_contents`/`hash_files`, via the file-integrity collector)
  come back `host_look_only`; so do an arbitrary `exec` and an `fs/write`. This
  is also the "lying server" case: the server asks the method straight over the
  link and the agent's gate refuses it regardless.
- **No side effect.** The `fs/write` leaves no file, and the recording shims
  show the refused calls ran no command at all (the gate stops them before the
  plugin runs).
- **Refused-only plugins are never installed** on a look-only host
  (`sys-mounts-linux`, `sys-env-linux`, `sys-command-history-linux`,
  `sys-cron-reboot-linux`, `sys-process`, `sys-files-write`).
- **Scenarios:** the mark survives an agent restart (methods still refused),
  and look-only lifts only from the host itself (`platypus-agent look-only off`).

## Recording shims

The agent container runs `shim-setup.sh` first, which installs a recording
shim at each absolute tool path the command table names. A shim appends its
path + argv (NUL-delimited) to `/lo/shim.argv`, then execs the real tool if the
image has one (so `df`, `dpkg-query`, `dpkg`, `apt*` return **real** data) or
prints a canned read-only answer if it does not (`systemctl`, `journalctl`,
`nft`, `iptables`, `crictl`, `psql`, … return **canned** data). Either way the
exact argv is recorded, so "the command that reached the host is the one the
table allows" is checked directly, and no acting command can slip through
because the gate refuses it before the shim is ever reached.

## What this does NOT cover (run it on a real host)

The container is **unprivileged**, so there is no systemd as PID 1: the
`systemctl`/`journalctl` readers answer from stand-ins here, not a booted
system. `MANUAL-systemd-check.md` is a ten-minute by-hand check on one ordinary
Linux host with systemd that confirms those readers return **real** service and
log data on a look-only host, and that actions are refused. Run it once before
the 2.13.0 release.
