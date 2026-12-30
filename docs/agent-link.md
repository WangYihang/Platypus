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
  It starts off; [the certificate status](#when-the-certificate-is-not-checked) says when to turn it on.
- While the command runs, administrators of the host can see the token in the
  list of processes, on Linux other users too. Windows writes it to the
  security log if it logs command lines.
- The script compares the program with a checksum from the server, and does not
  run one that differs.
- For an agent that you start by hand, `GET /api/v1/install/trust` has the
  values of `--server-key` (`PLATYPUS_SERVER_KEY`) and `--tls-ca`
  (`PLATYPUS_TLS_CA`; or `--tls-ca-file`). Write `--server-key=KEY` with an
  equals sign, as a key may start with a hyphen. The CA is there only when the
  host would not trust the server's certificate by itself.

### When the certificate is not checked

When you make an install command, the server connects to the address in it, as a new host would, and looks
at the certificate there. It remembers the answer for a minute. The command checks the server either way,
so the switch *Skip TLS verification* starts off; the page says what the certificate is and when you would
turn it on. You can always change it.

| Certificate at the address | What the command does |
| --- | --- |
| The server's own | Carries the server's CA, so a new host trusts the server through it |
| From a public authority, valid, names the address | Checks it with the system's roots |
| Expired, for another name, or one the server cannot hand over here | The check would fail — turn the switch on, or fix the certificate |
| The server cannot reach the address to look, but it is one of [its own](#the-server-gets-a-new-address) | Carries the server's CA if it has one, so a host that can reach the address still trusts the server; the status is `unknown` |
| Not one of the server's own addresses | Carries nothing; the page says so |

- The command carries the server's CA when the certificate at the address is the server's own, and
  also when the server cannot reach the address to look but has a CA of its own — so a new host that
  can reach the address still trusts the server. Behind a public-certificate proxy, or a plaintext
  listener, it carries nothing and checks the server with the system's roots.
- When the command carries the CA in the `unknown` case and a public-certificate proxy is in fact in
  front, the download may fail, because the carried CA does not vouch for the proxy's certificate. Fix
  how the server reaches the address, or its certificate, rather than reaching for the skip switch; the
  quick way out is to let the server reach its own address and then make a **new** link after a minute —
  the look is kept that long. The "through another host" command needs no such fix: it tries the carried
  CA first and then the system's roots, both checking the name.
- The carried CA is added to what checks the server, and the name is always checked. On many systems
  (Debian's curl and wget among them, which keep the system store alongside `--cacert`/`--ca-certificate`)
  the system's roots stay in play as well, so a certificate under a public authority is also accepted;
  on Windows PowerShell 5.1 the carried CA alone is trusted.
- A BusyBox `wget` cannot verify TLS (and does not know `--ca-certificate`), so the `wget` command
  refuses it and names `curl`; use the `curl` command on a host that has only BusyBox.
- In the API, `certificate`, `carries_server_ca` and `skip_tls_verify` of a new install link have the
  answer, and `install_command` follows it.
- Commands that go [through another host](hosts-behind-hosts.md#add-a-new-host) always check
  the certificate: they carry the server's own CA whenever the server has one — the gateway reaches
  the server over its own link and ignores the command's address, so they try the carried CA first and
  then the system's roots, both checking the name.

### One agent per data directory

To move a host to another server or replace the agent by hand, stop the running
agent first (`kill <pid>`, or stop its service), then run the new command. A
second agent with the same data directory waits five seconds, says which
process runs, and exits with code 1. It changes nothing and uses no token.
Only the install command of the same server does more: it gives the running agent
[the new address](#the-server-gets-a-new-address).

If the host has the Windows service or, on Linux, an agent of root, the install
command of a user without these rights changes nothing and says so. Run a new
one as administrator or root: each run counts as a use of the command.

Upgrades from the web UI need none of this. For a second agent on purpose, use
`--data-dir`.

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

1. Stop it, and its task.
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

When you revoke a certificate, or reject, archive or [remove](#stopping-an-agent-or-removing-a-host) a host, its connection is
closed at once. All certificates of the same agent and key are revoked with it.

### Recovering an agent whose certificate expired

The agent logs this and tries again every hour:

```
certificate expired at <time> (offline longer than its lifetime, or installed by a version without renewal); it cannot renew itself; re-run the install command from the web UI to re-enroll this host
```

1. Make a new install command in the web UI and run it on the host. The old
   agent notices and exits.
2. The host appears as a new one, and waits for approval if that is required.
3. Open its page, and let it [replace the old host](#when-an-agent-was-installed-again),
   which keeps the id, name, tags and history.

## Host records and approval

A new host waits in *Hosts → Approvals*, unless its token approves by itself or
approval is not required. Until then the agent cannot connect.

The machine id that an agent sends is only its own claim, and whoever has a
token can send any. So a new agent never takes over a host by itself: a person
decides.

An enrollment token can be restricted to one machine, by the content of its
`/etc/machine-id`. An agent on another machine is refused, and so is one that
sends no id because it is older than this check or its host has none; its log
says why. That prevents mistakes, not attacks. The id is used for this check
only: a cloned machine does not become a conflict by it.

### When an agent was installed again

An agent that is installed again without its old data directory is a new host.
It works at once, or after its approval. When it connects, it reports its
machine id and [what tells its hardware](#how-a-machine-is-recognised). If either is
that of a host that is offline or archived, the page of the new host says so, and the list shows
*Installed again?*. A host that waits for approval shows it too if the hardware is
the same. With `hosts:manage` you choose:

- **Replace the old host** X, if it is the same machine: X keeps its id, name, tags and
  history and gets the new agent. The certificates of its old agent are revoked.
  The sessions, recordings, transfers and jobs of the new host move to X; its
  own tags, note and what was collected for it are deleted. The agent connects once
  more, which ends open terminals and transfers. While a task is not
  finished on the new host, the server refuses.
- **Keep both**, if this machine is a copy of X, such as a cloned virtual
  machine or a restored image. You are not asked again.

While both are online they are two machines, whatever their ids say: nothing is
offered, and X cannot be replaced. The page of the new host says *Shared machine
ID* and whose it is, also after *Keep both*. A copy that you start while X is off does get
the offer if its hardware is the same or not known, so look before you replace.

There is no offer if you [removed](#stopping-an-agent-or-removing-a-host) the old
host: the new one gets the machine id then. A new operating system has a new machine
id, so there the hardware has to tell.

Older agents may send the machine id of the host when they enroll. If it is that
of another host, the new one waits for approval, also with a token that approves
by itself. The agents of this version send it only for the check of the token.

### How a machine is recognised

Two hosts are the same machine if they report the same hardware ID: the UUID in the
firmware, as `dmidecode -s system-uuid` shows it. If one of them has none, the same model
and serial number count instead, on physical machines only.

This is **a hint, never a proof**: an agent can report what it likes. A hint changes nothing
about the approval, the agent is not told of it, and only a person can replace a host.

- **What several hosts report that are online together counts for none of them.** It is a
  copy, or a value that a vendor gives to all its machines.
- **No values**: from an agent on Linux that does not run as root, in a container (it
  would be the ID of the machine below), and on VMs whose hypervisor gives none, such as QEMU without
  `-uuid`. Values that vendors leave unset, such as `Default string`, count as none. The page of the host says why.
- **The agent reports them when it enrolls**, so that whoever approves sees the hint.
  *Reject* deletes them.
- To see them, or search for them, you need `inventory:secrets`.

If a host reports other hardware than before, such as a disk that was moved to another
server, it goes on working. The [timeline](inventory/changes.md#changes) gets an entry
*Different machine*, at most one a day, and an [alert rule](alerts.md) for it is off by default.

What a copy of a virtual machine gets depends on the platform. **Only QEMU and Firecracker were tried by us.** The
others are what the vendors, their source code, or others, say:

| Platform | A copy gets |
|---|---|
| QEMU without `-uuid`, Firecracker | no hardware ID (tried) |
| Azure, Google Cloud, VirtualBox | a new one (vendor's documents) |
| libvirt `virt-clone` | a new one (source code) |
| AWS, Proxmox | a new one (others say so) |
| VMware | a new one after *I copied it*; a copied vApp keeps the old one (vendor's documents) |
| Hyper-V | **the old one** (others say so) |

### Online or offline

A host is online while its agent is connected and was heard from in the last
minute. It is offline at once when the connection closes, and within a minute
when the agent goes silent. [Messages about hosts](alerts.md#hosts-online-and-offline) and the offline
[alert](alerts.md) go by the last minute only, so a short reconnect, as after
an upgrade, is not announced.

## Stopping an agent or removing a host

With `hosts:manage`, in the **⋯** menu of a host's page, or with
`POST …/hosts/:hid/stop` and `…/remove`:

| | Host is online | Host is offline |
|---|---|---|
| **Stop agent** | The agent ends. It stays stopped, also after a reboot | not possible |
| **Remove host** | The agent deletes its files and ends. Its certificate is revoked, the host is archived | The certificate is revoked, the host is archived. **The files stay on the host** |
| **Archive host** | not offered | The host leaves the lists. If the agent comes back, so does the host |

Both close the host's terminals, transfers and forwarded ports, and are in the
activity log.

**A stopped agent** is started on the host only. The page shows the command:
for an agent of the install command it deletes the file `stopped` in the data
directory and starts the agent, for a service it is
`systemctl enable --now` or `Start-Service`. A new install command does it too.
While the file `stopped` is there, the service fails to start.

**What the agent deletes**: its program, identity, settings, plugins and logs in
its data directory; its job in `/etc/cron.d`; `~/.platypus/proof.json`; and its
service on Windows, or the [systemd unit above](#as-a-systemd-service). If
somebody changed the unit, it is turned off and stays. A changed job stays as it
is, so delete its line yourself. What belongs to another agent on the host
stays too. It goes by a
list in its own code, follows no links, and deletes a directory only when
nothing else is in it. The web UI names everything it left:

- a file that is not the agent's, and with it the directories around it;
- the program, if it is not in the agent's own directory: a package, an image
  or a person put it there;
- on Windows the program that is running. Windows deletes it at its next
  restart.

**In a container**, as the service of a normal user that may not change it, or
run by another program such as supervisord, something else would start the agent
again. Then *Stop* is refused and says what to stop instead, and *Remove* says
what else to delete. A container that
starts again with a token that can still be used enrolls as a new host, which
waits for approval unless the token approves by itself: revoke the token.

**When the agent did not delete its files**, because the host was offline or its
agent is older than this function, the server refuses the agent from then on,
and an agent that is refused exits. Delete the files on the host, as the user
that the agent ran as:

```sh
systemctl disable --now platypus-agent 2>/dev/null; pkill -u "$(id -u)" platypus-agent; rm -rf ~/.platypus/agent ~/.platypus/proof.json /etc/cron.d/platypus-agent /etc/systemd/system/platypus-agent.service
```

With `--data-dir`, delete that directory instead. If you install the agent there
again, you need not delete them: a new install command enrolls the host anew.
Only on Windows without administrator rights, delete the data directory first.
For the commands on Windows, see [As a Windows service](#as-a-windows-service).

**With several agents on one host**, this command also stops every other agent
of the same user: start those again. If a second agent runs the program of the
first with its own `--data-dir`, removing the first deletes that program: give
each agent its own copy.

## Running behind a TLS-terminating proxy

1. Give the proxy a certificate that hosts trust, and let it pass WebSocket
   upgrades on `/api/v1/agent/link`.
2. Let the proxy connect to the server's own TLS port. Or start the server with
   `--listen-plain` (`PLATYPUS_LISTEN_PLAIN=1`) and set `--listen` to an address
   that **only the proxy can reach**: the web UI and API then have no TLS of
   their own.
3. Set `--external-addr` to the public `host:port`. Add other addresses under
   *Admin → Server settings → Addresses of the server*, or other names with
   `--agent-hostname` (repeatable; `PLATYPUS_AGENT_HOSTNAMES`, with commas).
   Agents that use any other name are refused.
4. Give the agents that are there [the new address](#the-server-gets-a-new-address).

## The server gets a new address

Hosts that know only the old address go offline. They keep their records:

1. Open the web UI at the new address and sign in as an administrator. Above the
   page it asks whether the address has changed. Choose *Use … from now on*. If
   you set the new `--external-addr` and start the server again, it does not ask.
2. If all hosts are offline, *Hosts* says so and has *Make the command*. Run that
   command on each host, as the user the agent runs as. Any new install command
   does the same.

The agent on the host takes the new address and connects within seconds. The
command says so, and does not use up its install token. If the agent belongs to another
server, nothing is changed.

| The agent runs | What to do |
|---|---|
| in the background, from the install command | run the command. On macOS an agent of v2.2.0 or older says what to change instead |
| as a systemd service | run the command. An agent of v2.2.0 or older says what to change instead |
| as the Windows service | run the command for Windows as administrator |
| in a container | set `PLATYPUS_SERVER` of the container to the new address and create it again |
| behind [another host](hosts-behind-hosts.md) | nothing, once that host is back, if both have v2.8.0 or later |

**[Passkeys](passkeys.md#another-domain)** work only at the name they were added at. Before the name
changes, make sure that everybody knows their password; afterwards they add new ones.

**With two addresses** nothing has to be done when one is lost. Under *Admin →
Server settings → Addresses of the server*, enter one per line, for example that of a
tunnel and that in your own network. The server tells them to every connected
agent of v2.8.0 or later, and an agent that cannot reach one tries the next. New
install commands use the first. **Remove an address that is no longer yours**: the
hosts would go on trying it.

**Cloudflare quick tunnels** (`trycloudflare.com`) get a new random name each time
`cloudflared` starts. When another address takes the place of such a name, the
server removes the old one from its list, as it may go to somebody else; other
addresses stay until you remove them. For a name that stays, use a named tunnel with a domain of
your own: `cloudflared tunnel create`, then `cloudflared tunnel route dns`. See
[Cloudflare's guide](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/).

What an address means for security is in the
[design](design/server-addresses.md#what-an-address-can-do-for-an-attacker).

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
