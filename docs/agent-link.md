# The agent and its connection

Each agent connects to the server over one HTTPS address. Inside HTTPS, agent
and server prove who they are with keys of their own, and encrypt everything
once more. So a reverse proxy, an Ingress or a CDN that ends TLS can be between
them: it cannot read the link or change it unnoticed.

## Install commands

*Hosts → Enrollment* makes the install command for a host. It has the key of the server, so the
agent talks only to that server. Every token works once.

- **Do not use "skip TLS verification" on a network that you do not trust.**
  Anyone on the way can then replace the script and the program. It counts for
  the download only and is not kept.
- While the command runs, administrators of the host can see the token in the
  list of processes, on Linux other users too. Windows writes it to the
  security log if it logs command lines.
- The script compares the program with a checksum from the server, and does not
  run one that differs.
- For an agent that you start by hand, `GET /api/v1/install/trust` has the
  values of `--server-key` (`PLATYPUS_SERVER_KEY`) and `--tls-ca`
  (`PLATYPUS_TLS_CA`; or `--tls-ca-file`). The CA is there only when the host
  would not trust the server's certificate by itself.

### One agent per data directory

To move a host to another server or replace the agent by hand, stop the running
agent first (`kill <pid>`, or stop its service), then run the new command. A
second agent with the same data directory waits five seconds, says which
process runs, and exits with code 1. It changes nothing and uses no token.

Upgrades from the web UI need none of this. For a second agent on purpose, use
`--data-dir`.

Agents up to v2.0.0-rc.1 are noticed only on Linux. Elsewhere two agents can
run, and the server
[notices](terminal.md#when-a-terminal-closes-by-itself).

### Reboot persistence and self-upgrade

**After a reboot**, an agent of root on Linux is started by cron, which must
read `/etc/cron.d`. On Windows the agent is [a service](#as-a-windows-service).
Otherwise the host stays offline, and the install command says so: install
cron, or use a [systemd unit](#as-a-systemd-service). Nothing is downloaded at
boot.

**An upgrade** from the web UI checks the signature of the release and the
checksum of the program, and takes only a newer version. The agent first tries
whether the new program starts on this host, then replaces its own and keeps
the old one as `.bak`. If a step fails, the old agent stays. If the new one
starts but cannot connect, it does not go back by itself.

Two kinds of agents are not upgraded, and say so:

- one that may not write its own program, such as the image
  `ghcr.io/wangyihang/platypus-agent`. Start a container of the new image, with
  the data directory on a volume. A container of your own is upgraded, but has
  the old agent again when it is created anew;
- one on Windows that is not a service. Make it one.

### As a systemd service

Run the install command, then stop its agent and let systemd start it. For
root, in `/etc/systemd/system/platypus-agent.service`:

```ini
[Unit]
Description=Platypus agent
Wants=network-online.target
After=network-online.target

[Service]
Environment=HOME=/root
ExecStart=/root/.platypus/agent/bin/platypus-agent
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
pkill platypus-agent
rm -f /root/.platypus/agent/reboot-command /etc/cron.d/platypus-agent
systemctl daemon-reload
systemctl enable --now platypus-agent
```

The two files that are deleted are the job of cron. With it, cron would start
the agent too. For a normal user, set `User=` and put that user's home in both
lines.

### As a Windows service

Run the install command in a PowerShell that was started with *Run as
administrator*. The agent becomes the service `platypus-agent` and starts with
Windows. Without administrator rights it runs in the window and does not come
back after a reboot; then run a new install command as administrator.

| | |
|---|---|
| Program | `C:\Program Files\Platypus\platypus-agent.exe` |
| Data: identity, plugins | `C:\ProgramData\Platypus\agent` |
| Log | `logs\agent.log` in the data, 10 MB and two older files; crashes in `logs\stderr.log` |
| Account | `LocalSystem` |
| When it fails | Windows starts it again after 5 seconds, twice, then after a minute each time |

**The service runs as `LocalSystem`**: whoever may use a terminal or run
commands on the host in Platypus is SYSTEM there. With a lesser account it
could not control services, see all files and processes, or upgrade itself.

Only SYSTEM and the administrators can read or change these directories and the
service. If `C:\ProgramData\Platypus` belongs to somebody else, can be written
by others or is a link, the installation stops.

If the power fails in the middle of an upgrade, the program can be missing.
Put the old one back:

```powershell
Move-Item "$env:ProgramFiles\Platypus\platypus-agent.exe.bak" "$env:ProgramFiles\Platypus\platypus-agent.exe"; Start-Service platypus-agent
```

To remove the service, its data and its program:

```powershell
& "$env:ProgramFiles\Platypus\platypus-agent.exe" --service remove; Remove-Item -Recurse -Force "$env:ProgramFiles\Platypus"
```

**To make a service of an agent that was started by hand** or by a scheduled
task:

1. Stop it, and its task. An agent from before v2.0.0-rc.2 is not noticed if
   you forget.
2. Run a new install command as administrator. The host stays the same: the
   identity is copied from `.platypus\agent` in your profile. If the data is
   elsewhere, run the program with
   `--service install --data-dir <directory>` instead.
3. Delete the old directory once the host is online. It still has the key of
   the host.

## Certificate lifetime and renewal

A host's certificate lasts 90 days (`--agent-cert-ttl`,
`PLATYPUS_AGENT_CERT_TTL`, at least 1 hour; a change counts for new
certificates). A connected agent renews it after about two thirds of that time.
When a renewal fails, it tries again, and logs an error when less than 3 days
are left. An expired certificate cannot be renewed: a host that was offline
longer must be [enrolled again](#recovering-an-agent-whose-certificate-expired).

When you revoke a certificate, or reject or archive a host, its connection is
closed at once. All certificates of the same agent and key are revoked with it.

### Agents enrolled by v2.0.0-rc.1

**Replace them before their certificates expire**, as in
[upgrading](upgrading.md#agents-of-v200-rc1). Their certificates last 30 days
and are not renewed, and those that the install command started cannot upgrade
themselves.

### Recovering an agent whose certificate expired

The agent logs this and tries again every hour:

```
certificate expired at <time> (offline longer than its lifetime, or installed by a version without renewal); it cannot renew itself; re-run the install command from the web UI to re-enroll this host
```

1. Make a new install command in the web UI and run it on the host. The old
   agent notices and exits.
2. The host waits for approval and is marked as conflicting with the old one.
   Choose **Replace host** to keep the old host's id, name, tags and history.

## Host records and approval

A new host waits in *Hosts → Approvals*, unless its token approves by itself or
approval is not required. Until then the agent cannot connect.

The machine id that an agent sends is only its own claim, and whoever has a
token can send any. So a new agent never takes over a host by itself: if its
machine id or fingerprint is that of another host, it waits for approval, also
with a token that approves by itself, and shows the conflict. With
`hosts:manage` you choose:

- **Approve as a new host**: both stay.
- **Replace host X**, after the agent was installed again: X keeps its id, name,
  tags, history and recordings and gets the new agent. The certificates of its
  old agent are revoked.
- **Reject**.

A token can be bound to a machine id. That prevents mistakes, not attacks.

### Online or offline

A host is online while its agent is connected and was heard from in the last
minute. It is offline at once when the connection closes, and within a minute
when the agent goes silent. [Notifications](notifications.md) and the offline
[alert](alerts.md) go by the last minute only, so a short reconnect, as after
an upgrade, is not announced.

## Running behind a TLS-terminating proxy

1. Give the proxy a certificate that hosts trust, and let it pass WebSocket
   upgrades on `/api/v1/agent/link`.
2. Let the proxy connect to the server's own TLS port. Or start the server with
   `--listen-plain` (`PLATYPUS_LISTEN_PLAIN=1`) and set `--listen` to an address
   that **only the proxy can reach**: the web UI and API then have no TLS of
   their own. The [mesh](#the-mesh) does not work in that mode.
3. Set `--external-addr` to the public `host:port`. Add other names that agents
   use with `--agent-hostname` (repeatable; `PLATYPUS_AGENT_HOSTNAMES`, with
   commas). Agents and tokens with any other name are refused.
4. Make new install commands and install the agents again.

## Keys

The server makes its key at the first start and stores it in the database,
encrypted with the [KEK](configuration.md). `platypus-server link-key` lists
the keys.

An agent keeps its key, its certificate, the server's key and address in its
data directory. Only its user can read them; on Windows also SYSTEM and the
administrators.

### Rotating the server key

```
platypus-server link-key rotate   # new primary; the old key stays accepted
# wait until every agent has connected at least once
platypus-server link-key retire   # stop accepting non-primary keys
```

**Wait until every agent has connected before you retire the old key.** An agent
that did not connect in between must be installed again. Nothing has to be
restarted.

If the key may be known to somebody else, rotate and retire at once and install
every agent again.

## The mesh

Leave it off: no host needs it, and it does not reach hosts that cannot reach
the server. It is a second network beside the links described here, and for now
only the server takes part, whatever `--mesh-*` and `--peers` of an agent say.

It is off in a new deployment. One that is older than this setting keeps it on
after the upgrade. To switch it off, set *Admin → Settings → Mesh overlay → Run the mesh*
and restart every replica of the server. While it is on, the server accepts mesh
links at `/api/v1/mesh/link` and announces itself in its local network (mDNS,
unless *LAN discovery* is off).
