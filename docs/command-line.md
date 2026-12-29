# Command line

`platypus-cli` works with your hosts from your own computer, and in scripts:
run commands, copy files, open a terminal, read alerts, forward ports. It talks
to the server only, and may do what your account may do.

[中文](zh/command-line.md)

- [Install](#install)
- [Sign in](#sign-in)
- [What it can do](#what-it-can-do)
- [Run a command](#run-a-command)
- [Copy files](#copy-files)
- [Open a terminal](#open-a-terminal)
- [Leave a terminal and come back](#leave-a-terminal-and-come-back)
- [In scripts](#in-scripts)
- [Several servers and projects](#several-servers-and-projects)
- [Complete with the Tab key](#complete-with-the-tab-key)

## Install

On Linux and macOS:

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh -s -- --cli
```

On Windows, take `platypus-cli_windows_amd64.exe` or `platypus-cli_windows_arm64.exe`
from the [releases](https://github.com/WangYihang/Platypus/releases), rename it
to `platypus-cli.exe` and put it into a folder of your `Path`.

Use the version of your server.

## Sign in

```console
$ platypus-cli login https://platypus.example.com
Opening https://platypus.example.com/account/cli?…
Code from the web UI of https://platypus.example.com: …
```

The page in your browser shows what `platypus-cli` may do. Press **Get a code**
and paste it into the terminal. If you did not just sign in, the page asks first who you are: with a
[passkey](passkeys.md), or with your password and the code of your second factor. It works once, for a minute, and names the
server it is for: `platypus-cli` sends it to no other. So a server that only
looks like yours gets nothing. The terminal has to show the address that the
page says; if the server has several, sign in with the one that you open. This works over SSH
too: open the address in the browser of any computer.

The sign-in lasts 90 days. It is an access token, so you see it in the web UI
under *Account → Tokens*, and can revoke it there. `platypus-cli logout` revokes
it as well.

The token is kept in the key store of your system: Keychain, Windows Credential
Manager, or on Linux the Secret Service (GNOME Keyring, KWallet). Where there is
none, as on a server without a desktop, it goes to a file that only you can read,
and `login` says where that is.

**If the server has a certificate of its own**, download its CA certificate in
the web UI under *Account → AI agents*, and sign in with
`--ca platypus-ca.pem`. Nothing turns the check off: whoever is in between
could then read the token.

## What it can do

| Command | |
|---|---|
| `login`, `logout`, `status` | Sign in and out; where you are signed in |
| `project list`, `project use NAME` | Your projects; choose the one to work with |
| `host list`, `host show HOST` | Hosts, by `--tag`, `--status` or a text with `-q` |
| `exec` | [Run a command](#run-a-command) on one host or many |
| `cp` | [Copy files](#copy-files) |
| `terminal HOST` | [Open a terminal](#open-a-terminal) |
| `terminal list`, `attach`, `end` | [Come back to a terminal](#leave-a-terminal-and-come-back) that goes on |
| `ssh setup` | [Use your own `ssh`, `scp`, `rsync` and VS Code](ssh-tools.md) |
| `task list`, `show`, `follow`, `cancel`, `retry` | What runs on many hosts |
| `alert list`, `show`, `ack`, `take` | [Alerts](alerts.md) |
| `problem list` | What is broken on hosts now |
| `forward` | [Forward ports](port-forwarding.md) |
| `plugin install`, `plugin search` | [Install plugins](#install-a-plugin) by their name |
| `plugin new`, `keygen`, `sign`, … | [Make your own plugins](plugins/AUTHORS.md) |

`HOST` is the name of a host or its ID. If two hosts have the same name, the
command says so and lists both IDs. `platypus-cli COMMAND --help` explains every
option.

## Run a command

The command comes after two dashes:

```console
$ platypus-cli exec web-1 -- uname -r
6.12.41
$ platypus-cli exec --tag role=web -- systemctl is-active nginx
Run on 2 hosts of shop (platypus.example.com): systemctl is-active nginx? [y/N] y
web-1 | active
web-2 | offline, nothing was sent
1 succeeded, 1 offline. To try the others again: platypus-cli task retry 5aae2c54-…
```

- **On one host** that you name, the output and the exit code are those of the
  command. 125 means that it could not be run, or that its output is too long.
- **On many**, name them, or use `--tag KEY=VALUE` or `--all`. With a tag or
  `--all` it asks first; `--yes` answers. An empty value, such as `--tag role=`
  from a variable that is not set, is an error and not every host. Hosts that
  still wait for approval are left out.
- **Pipes and variables of the host** need its shell:
  `platypus-cli exec web-1 --shell -- 'df -h | tail -1'`.
- `--detach` does not wait. `platypus-cli task follow ID` shows the results later.
- **Ctrl+C only stops waiting.** A command that runs goes on, on the host.

A command is stopped after 5 minutes. A host sends at most 900 KiB of its output
and 100 KiB of its errors; several hosts 16 KiB each. If there is more, `exec` says
so: write it to a file on the host and get that with `cp`, or use `terminal`.

**The output is text**, and what is no text gets lost. For every byte, from one
host, add `--raw`:

```bash
platypus-cli exec --raw web-1 -- tar -cz /etc/nginx > nginx.tar.gz
```

The host needs an agent of this version for that. From a Windows host, `--raw` does not
translate the characters of older programs.

**In Windows PowerShell 5**, `>` and `|` turn the output of any program into
text of another encoding, so the file is damaged. Have `cmd` write it:

```powershell
cmd /c 'platypus-cli exec --raw web-1 -- tar -cz /etc/nginx > nginx.tar.gz'
```

It also reads text in the code page of the console, so letters of other
alphabets come out wrong in a variable or behind a `|`. This line before the command
sets that right:
`[Console]::OutputEncoding = [Text.UTF8Encoding]::new()`. And it passes a `"` within
an argument on only as `\"`.

## Install a plugin

```console
$ platypus-cli plugin install fail2ban --tag role=web
io.github.wangyihang.fail2ban 1.1.0: Fail2ban
  Shows the jails of fail2ban and who is banned.
  By WangYihang, signed with key 7d0c25864907930f

It asks to:
  Write to its log
  Run exactly these commands:
    status, as user root, up to 5 s: /usr/bin/fail2ban-client status

Hosts of shop (platypus.example.com):
  2 new: web-1, web-2
Install io.github.wangyihang.fail2ban 1.1.0 on 2 hosts of shop (platypus.example.com)? [y/N] y
web-1 | installed
web-2 | installed
2 succeeded.
```

- **The name** is the ID of the plugin or its last part. If two plugins have the same last part, the command
  installs neither and lists both IDs. `platypus-cli plugin search [WORD]` lists what there is:
  the [marketplace](plugins/USERS.md#the-official-directory) of the server, and the plugins that
  [come with the server](plugins/USERS.md#included-with-the-server) but are not on every host.
- **The hosts** are named with `--host`, which can be repeated, or chosen with `--tag KEY=VALUE` or `--all`.
- **It always asks first**, and shows every command, path and address that the plugin asks for. All of it is
  granted. To grant less, install it in the web UI. The server installs only the files that were shown. If a
  host has the plugin and the new version asks for more, that is listed under *New against*.
- **In a script**, `--yes` approves all of this without a question, also what an update adds. To know what you
  approve, name the version too. Without a terminal and without `--yes`, nothing is installed.
- **The version** is the newest that all of these hosts can run, or the one after `--version`. A host with a
  newer version keeps it, unless you name an older one. Hosts that have the version already are left alone, so the
  command can be repeated.
- A host that is offline or whose agent is too old gets nothing. The others get the plugin, and the exit code is 5.
- **A withdrawn version** on a host stays, and the exit code is 5. The command says why the version was withdrawn, and
  how to replace it with the newest one that is offered. If there is none, uninstall the plugin in the web UI.

You need the permission `plugins:manage`. A file or directory with the name comes first: it is
[a plugin that you built](plugins/USERS.md#cli).

## Copy files

`HOST:/path` is on a host, and everything else on your computer:

```bash
platypus-cli cp nginx.conf web-1:/etc/nginx/nginx.conf
platypus-cli cp -r ./site web-1:/var/www/site
platypus-cli cp web-1:/var/log/syslog web-2:/var/log/dmesg ./logs
```

- If the target is a directory, the copy goes into it. `-r ./site/.` copies only
  what is in `site`.
- **A file that is there already stays**, unless you add `--force`. In a
  directory the others are copied, and the exit code is 1.
- A file goes on after a broken connection, and appears under its name once it is
  complete. A directory from a host comes in one piece: if it breaks, run the
  command again.
- The copy of a program can be run, too. Other permissions, owners and times are
  not copied.
- To a host, a link to a file is copied as that file, and a link to a directory
  is left out. From a host, links that lead out of the directory are left out,
  and on Windows files with names that it does not have, such as `a:b` or `aux.txt`.
- `cp` does not copy from host to host.

A file name with a colon needs a slash in front, such as `./a:b`.

### Large files, directly

A large file can go directly between your computer and the host, so the line of the
server does not slow it down. This is off until an admin turns it on in two places:
*Admin → Server settings → Direct copies*, and *Settings → Direct copies* of the project.
Then `cp` does it by itself:

- The copy begins through the server. If the rest would still take 15 seconds or more,
  `cp` looks for a direct way meanwhile, and uses it only if it is at least a quarter
  faster. If it breaks or gets slow, the copy goes on through the server.
- In a terminal `cp` says at the end how much went directly.
- It works through most home routers, and with a cloud host. It does not where UDP is
  blocked, as in many offices, and seldom between a phone's hotspot and a host behind a router.
- The two find each other with the help of the server's UDP port
  ([STUN](configuration.md)), so open 9443 for UDP too, or name other
  STUN servers in the server settings.
- The server still decides who may copy what, and writes it in the activity log, with the
  address that the computer connected from. The bytes are encrypted from end to end.
  Your computer and the host learn each other's IP addresses.
- Directories from a host (`cp -r host:…`) go through the server.

`cp --no-direct` uses the server only. An agent started with `--no-direct`
(`PLATYPUS_AGENT_NO_DIRECT`) never connects directly.

## Open a terminal

`platypus-cli terminal web-1` opens the usual shell of the host;
`--shell /usr/bin/fish` chooses another. It ends with the shell and has its exit
code. The server records it like a [terminal in the web UI](terminal.md), if that
is turned on.

`--container shop-web` opens it [in a container](inventory/software.md#container-terminal) of the
host, by its name or full ID: `bash`, or else `sh`.

`sz` and `rz` do not work in it: use `cp`. To work with your own `ssh`, `scp` or VS Code
instead, run [`platypus-cli ssh setup`](ssh-tools.md) once.

## Leave a terminal and come back

```console
$ platypus-cli terminal web-1 --keep
Terminal 8f3c21d0 on web-1. It goes on without you. To leave it, press Ctrl+] three times.
```

With `--keep` the shell goes on without your computer. **Close the window, lose the connection or let the
computer sleep: nothing ends, and there is no key to press before.** To leave it and keep the window, press
Ctrl+] three times within a second. Programs still get that key, too. Without `--keep` the shell ends with the connection.

```console
$ platypus-cli terminal list
ID        HOST   CONTAINER  SHELL      TITLE         SINCE             ON A DEVICE
b71e90aa  db-2              /bin/bash  psql          2026-12-28 17:40  no, since 2026-12-28 18:05
8f3c21d0  web-1             /bin/bash  make release  2026-12-29 09:12  yes
$ platypus-cli terminal attach 8f3c
```

- **The list** has those of the web UI too, and the web UI has yours. `TITLE` is what a program gave the window.
- **`terminal attach`** shows the screen as it is now. The first characters of the ID are enough.
- **One device has it at a time**, the last one. The other says so and stops: `platypus-cli` with exit code 7, the
  browser with a button to take it back.
- **`terminal end 8f3c`** ends one, as `exit` in it does.
- The [limits](terminal.md#how-long-a-terminal-stays-open) are those of the web UI: 16 for each user, and an end after 24 hours without a device.

**The first time**, `platypus-cli` asks for another code from the web UI. An access token, which `login` makes, cannot
open these terminals, so they have a sign-in of their own. It can open, list and end terminals and do nothing else. It ends when you do not
use it for a day, and 30 days after it began at the latest; then `platypus-cli` asks for a new code. You see it under *Account → Command
line*, and can end it there. In a script and with `PLATYPUS_TOKEN` it does not work.

**Signing out ends terminals.** `platypus-cli logout`, or *End* in the web UI, ends those that were last used with this
sign-in. `logout` names them and asks first, unless you add `--yes`.

## In scripts

With an [access token](api.md) nothing needs a sign-in:

```bash
export PLATYPUS_SERVER=https://platypus.example.com
export PLATYPUS_TOKEN=pat_…
export PLATYPUS_PROJECT=shop   # not needed if there is only one
export PLATYPUS_CA=platypus-ca.pem   # only for a certificate of its own

platypus-cli alert list --json | jq -r '.[] | select(.severity == "critical").title'
```

**`--json`** writes the objects of [the API](api.md), so
[what stays stable](api.md#what-stays-stable) holds for them; a list is one
array. Without it, the output is made to be read and may change. Only the result
goes to the standard output. Questions, progress and errors go to the standard
error, with `--json` as `{"error": "…", "code": "…"}`.

`exec --json` is an array with one object for each host:

```json
[
  {
    "host": "web-1",
    "host_id": "198886b7-a4bf-4fdb-9f31-9cb77ec2e302",
    "state": "succeeded",
    "exit_code": 0,
    "stdout": "6.12.41\n",
    "stderr": ""
  }
]
```

| Exit code | |
|---|---|
| 0 | Done |
| 1 | It failed |
| 2 | The command is written wrong |
| 3 | Refused: you are not signed in, or may not do this. Trying again does not help |
| 4 | It does not exist |
| 5 | Not on every host: one failed or was offline |
| 6 | The server was not reached, or its certificate is not trusted |
| 7 | Another device has the terminal now; it goes on |
| 130 | You pressed Ctrl+C |

`exec` on one host that you name, and `terminal`, end with the code of the
command or the shell instead, which may be 3 as well. With `--json`, only an error
of Platypus itself writes a `code` to the standard error.

Nothing asks a question where there is no terminal to answer in: it is an error
then, and says which option answers.

## Several servers and projects

Each sign-in is a profile, with the name of the server or the one of
`login --profile NAME`. `platypus-cli profile list` shows them,
`profile use NAME` changes to another, and `--profile NAME` or
`PLATYPUS_PROFILE` does that for one command. In the same way `project use NAME`
chooses the project, and `--project NAME` or `PLATYPUS_PROJECT` names it once. An
empty `--project` or `--profile`, from a variable that is not set, is an error.

`PLATYPUS_SERVER` and `PLATYPUS_TOKEN` win over a profile, but `--profile` beside
a token or the address of another server is an error. The token of a profile
is never sent to another address.

## Complete with the Tab key

Commands, options and names of hosts:

| Shell | Put this into | |
|---|---|---|
| bash | `~/.bashrc` | `source <(platypus-cli completion bash)` |
| zsh | `~/.zshrc`, after `compinit` | `source <(platypus-cli completion zsh)` |
| fish | `~/.config/fish/config.fish` | `platypus-cli completion fish \| source` |
| PowerShell | `$PROFILE` | `platypus-cli completion powershell \| Out-String \| Invoke-Expression` |

For programs of your own, there are
[SDKs for Python, Go and TypeScript](sdk.md).
