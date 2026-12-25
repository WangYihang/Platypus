# Port forwarding

Reach a service in a host's network from your own computer: a database, an
admin page, an SSH port. `platypus-cli` listens on a port of your computer,
and the agent on the host connects to the service. The host needs no open
port for this.

[中文](zh/port-forwarding.md)

- [Turn it on](#turn-it-on)
- [Allowed targets](#allowed-targets)
- [What to know before](#what-to-know-before)
- [Open a tunnel](#open-a-tunnel)
- [With an access token](#with-an-access-token)
- [A whole network, as with a VPN](#a-whole-network-as-with-a-vpn)
- [What ends a tunnel](#what-ends-a-tunnel)
- [When it does not work](#when-it-does-not-work)

## Turn it on

It is off until both are on:

1. **For the server**: *Admin → Settings → Port forwarding* (permission
   `admin:settings`). The limits are there too: tunnels per user, per host
   and in all, and how long they last.
2. **For the project**: *Settings → Port forwarding* in the project
   (permission `projects:settings`). List the [targets](#allowed-targets)
   there as well: without any, a tunnel leads nowhere.

![The port forwarding settings of a project](screenshots/port-forwarding-settings.webp)

Then everyone whose role has `tunnels:open` can open tunnels through every
host of the project to every target in the list. The built-in roles
**operator and admin have it**, and roles you made only if they hold all
other permissions of admin; add it to others under *Admin → Access control*. See [permissions](permissions.md#built-in-roles).

To keep a host out, whatever the server says, start its agent with
`--no-forwarding`. For the [Windows service](agent-link.md#as-a-windows-service),
run this in the same PowerShell before the install command, also when an agent
that was started by hand becomes the service:

```powershell
$env:PLATYPUS_AGENT_NO_FORWARDING = 'true'
```

The service keeps the option when you run a later install command without it.

**The ports of the host itself stay reachable by `ssh`.** Whoever may open a terminal can use
`ssh -L` of [their own SSH tools](ssh-tools.md#ports-of-the-host) to `localhost` of the host, also where port forwarding
is off for the project or the server: a shell there reaches those ports anyway. An agent with `--no-forwarding` refuses
this too, and VS Code then does not work with the host. The switch for it is *Settings → SSH tools* in the project. No other address can be reached in this way.

## Allowed targets

An entry is an address or a name, and its ports:

| Entry | Allows |
|---|---|
| `10.0.3.7:22` | one address, one port |
| `10.0.3.0/24:443,8000-8100` | a range of addresses, several ports |
| `[fd00:1::/64]:443` | IPv6, in brackets |
| `db.internal:5432` | one name, as the host resolves it |
| `*.internal:443` | every name under `internal` |
| `host:5432` | the host itself: its loopback and its own addresses |
| `10.0.3.0/24:*` | all ports |

The agent checks the address that it connects to. The host itself needs an
entry with `host`: a range that includes its addresses is not enough. A name
does not lead to the host itself or to a cloud metadata address either.
Link-local, multicast and reserved addresses are refused, except for the
metadata addresses below.

A change applies to open tunnels at once: connections that the list no
longer allows end.

## What to know before

**A wide address range can include the cloud's metadata address.** A cloud
machine gets its own credentials from an address such as `169.254.169.254`.
An entry such as `0.0.0.0/0` includes it, whatever else you meant by it.
Whoever can open a tunnel, **so every operator**, can then take the
credentials of any cloud machine in the project and use the cloud account as
that machine, also after the tunnel has ended. Platypus does not prevent
this. It marks such an entry in the project's settings, and connections to
those addresses in the activity log. List only the addresses you need.

**The port on your computer has no password.** While a tunnel with `-L` is
open, every user of your computer can use it. The SOCKS proxy (`-D`) has a
password; `--no-auth` takes it away. By default only your own computer can
connect; `--allow-remote` lets you listen on an address that others reach.
SOCKS is not encrypted, so with `-D --allow-remote` the password and the
traffic cross your local network in clear.

**Web pages that you visit can reach that port too.** As with `ssh -L`, a page
in your browser can send requests to it, and with a trick of DNS also read the
answers. End a tunnel when you no longer need it, and take special care with
services that ask for no password.

**Who connected where is in the activity log**: each tunnel with its user,
host and duration, and each target it was used for, with the number of
connections, bytes and failures, and the addresses a name led to. What was
sent is not.

## Open a tunnel

[Install `platypus-cli`](command-line.md#install) in the version of your
server. Then, on the host's page under **Port forwarding**:

![Opening a tunnel on the page of a host](screenshots/port-forwarding-host.webp)

1. Choose **One target** and write it as the host sees it, such as
   `db.internal:5432`, or `localhost:5432` for the host itself. Or choose
   **SOCKS proxy**, and your programs name the target.
2. Copy the command and run it on your computer. If the server uses its own
   certificate, the page offers the file `platypus-ca.pem`, which the
   command needs in the same folder.
3. Press **Get a code** and paste the code when the command asks for it. It
   works once, for a minute, and only for the server that it names.

```console
$ platypus-cli forward -L 5432:db.internal:5432 --server https://platypus.example.com
Code from the web UI of https://platypus.example.com: platypus.example.com/9a3f6af4-….HGTCXHCE…
Forwarding 127.0.0.1:5432 to db.internal:5432
```

Now `psql -h 127.0.0.1 -p 5432` reaches the database. The tunnel lasts until
you press Ctrl+C.

With `-D` the command prints the address of the proxy:

```console
$ platypus-cli forward -D 1080 --server https://platypus.example.com
Code from the web UI of https://platypus.example.com: …
SOCKS proxy at socks5h://platypus:<password>@127.0.0.1:1080
$ curl --proxy 'socks5h://platypus:<password>@127.0.0.1:1080' http://wiki.internal/
```

The `h` in `socks5h` lets the host resolve the names. The proxy carries TCP
only.

`-L` and `-D` may be repeated in one command. `[BIND:]` before the port
chooses the address to listen on, and port `0` a free port.

## With an access token

If you are [signed in](command-line.md#sign-in) with `platypus-cli login`, name
the host and leave out the code:

```bash
platypus-cli forward -L 5432:db.internal:5432 --host app-1
```

Scripts use a personal access token. The scope `tunnels:open` has to be written
in it: a token without scopes is refused.

```bash
export PLATYPUS_SERVER=https://platypus.example.com
export PLATYPUS_TOKEN=pat_…
platypus-cli forward -L 5432:db.internal:5432 --project shop --host app-1
```

`--project` takes a name or an ID, and is not needed if you have only one.

If the connection breaks, the command connects again. With a code it cannot,
as the code works once: get a new one and start it again.

## A whole network, as with a VPN

With `--vpn` the services of a network open under their own addresses, in every
program and without a proxy. **It is tried on Linux only so far**, not yet on
macOS and Windows.

```console
$ sudo --preserve-env=PLATYPUS_SERVER,PLATYPUS_TOKEN \
    platypus-cli forward --vpn 10.0.5.0/24 --project shop --host app-1
Forwarding TCP connections to 10.0.5.0/24, through the network card platypus0
```

Now `psql -h 10.0.5.20` and `http://10.0.5.30/` work until you press Ctrl+C.
`--vpn` may be repeated, and used together with `-L` and `-D`. With a code
instead of a token, choose **SOCKS proxy** on the host's page.

- **The project's list still decides.** `--vpn` only says which connections of
  your computer go through the host. An address or port that is not in the
  [list](#allowed-targets) refuses the connection, and the command says why.
- **TCP only.** No ping, no UDP, and the names of that network do not resolve.
  Use the addresses, a line in the `hosts` file, or `-D`.
- **It needs root or administrator rights** to make a virtual network card.
  Started with `sudo` on Linux or macOS, the command gives them up before it
  connects to the server. On Windows, start it in a terminal that runs as
  administrator, with `wintun.dll` from [wintun.net](https://www.wintun.net)
  in the folder of `platypus-cli.exe`.
- **With `sudo` your sign-in is not found**, as it belongs to your user. Use an
  access token as above, or leave out `--host` and use a code.
- **Every user of your computer can use it** while it runs, and so can web pages
  that you visit, as with `-L`. Containers on it may too. Other computers cannot.
- **A network that your computer is in, or reaches through another VPN, is
  refused**, and so is one with the address of the Platypus server or larger
  than a `/8`. Take a smaller network, or `-L` or `-D`.

When the command ends, also when it is killed, the system removes the card and
its routes.

## What ends a tunnel

- **End** in the list of open tunnels, on the host's page or in the
  project's settings. You see your own; with `projects:settings` those of
  everyone.
- Losing access: you are removed from the project, your role loses the
  permission, the token is revoked, or port forwarding is turned off.
- With a code: signing out of the browser session that made it. The session
  itself ends 24 hours after you last used the web UI and at the latest 30
  days after you signed in. An open terminal or desktop counts
  as use, an open tunnel does not. With a token: the token's end.
- The limits of the server: by default a tunnel ends after 30 minutes
  without a connection, and a connection after 30 minutes without a byte.
  A longest life can be set; by default there is none.

Its connections end with it, also in the middle of a transfer. Cut
connections look like a reset to your programs, never like a complete
answer.

## When it does not work

| The command or the page says | |
|---|---|
| port forwarding is turned off on this server, or in this project | [Turn it on](#turn-it-on) |
| the project does not allow … | The target is not in the project's list. For the host itself the list needs `host:<port>`, and you connect to `localhost` |
| the agent of this host does not forward ports | The agent is older than the server, so upgrade it, or it was started with `--no-forwarding` |
| the code is wrong, too old or was used before | Get a new code |
| this code is for … | `--server` has another address than the page. Use the one of the page, if it is your server |
| the code does not say which server it is for | Copy all of it. If that is all, the server is older than `platypus-cli` |
| … overlaps …, or this computer already reaches … | `--vpn` does not take a network that your computer uses itself. Use `-L` or `-D` |
| want an https:// URL | The command sends your token or code only encrypted. Use the `https://` address of the server |
| an error about the certificate | Pass the server's CA with `--ca`; the host's page has the file |

Many connections at once are slowed down, not lost: a tunnel starts 50
connections a second. A user can have 128 connections open through one host,
and all users together 256; further ones are refused.

The design, with its limits and measurements:
[port forwarding](design/port-forwarding.md) and [`--vpn`](design/vpn-mode.md).
