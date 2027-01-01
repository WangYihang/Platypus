# Your own SSH tools

Use `ssh`, `scp`, `rsync`, `git` and VS Code on your computer with the hosts of
Platypus. A host needs no SSH server and no open port, and you need no key:
`platypus-cli` carries the connection, and the agent answers it.

[中文](zh/ssh-tools.md)

- [Set it up](#set-it-up)
- [What works](#what-works)
- [Who you are on the host](#who-you-are-on-the-host)
- [Windows hosts](#windows-hosts)
- [What is recorded, and what is not](#what-is-recorded-and-what-is-not)
- [Ports of the host](#ports-of-the-host)
- [Turn it off for a project](#turn-it-off-for-a-project)
- [What ends a connection](#what-ends-a-connection)
- [When it does not work](#when-it-does-not-work)

## Set it up

Once on each computer. You need its `ssh`, which Linux, macOS and Windows have,
and [`platypus-cli`](command-line.md#install) in the version of your server:

```console
$ platypus-cli login https://platypus.example.com
$ platypus-cli ssh setup
Your SSH configuration has 12 hosts of the project now. Try: ssh web-01
$ ssh web-01
```

The page of a host has both commands under **SSH tools**.

![SSH tools on the page of a host](screenshots/ssh-tools-host.webp)

- **After new hosts, or new names, run `setup` again.** It replaces what it wrote before.
- **It leaves out** hosts whose name you use already in your SSH configuration,
  that two hosts have, or that SSH cannot take, and says so. `--prefix shop-` puts
  something before every name: `ssh shop-web-01`.
- **A name with capitals** works in small letters too: `ssh win-01` for `WIN-01`, unless another
  host has that name.
- **For another project** run it once more with `--project NAME`.
- `platypus-cli ssh setup --remove` takes everything out again.

`setup` writes a file of its own, `~/.ssh/platypus_config`, and one line at the top of
`~/.ssh/config` that includes it. In that file is `StrictHostKeyChecking no`. This is
right here: Platypus knows the host by the certificate of its agent, and the connection
to the server is encrypted and checked, so a key of the host would add nothing. It holds
for the hosts in this file only.

## What works

| | |
|---|---|
| `ssh web-01`, `ssh web-01 uptime` | A shell, or a command with its exit code |
| `scp`, `sftp`, `rsync` | `rsync` has to be on the host as well |
| `git clone web-01:repos/shop.git` | `git` has to be on the host |
| VS Code: *Remote-SSH: Connect to Host…* | The names are in its list. VS Code installs its own server on the host, for which that needs access to the internet, or your computer does |
| `ssh -L 8080:localhost:8080 web-01`, `ssh -D` | [Ports of the host](#ports-of-the-host) itself |

**What does not**: `ssh -R`, your SSH agent on the host (`ssh -A`), windows of the host (`ssh -X`),
and containers, for which there is [`platypus-cli terminal --container`](command-line.md#open-a-terminal).

## Who you are on the host

The same user as in a [terminal](terminal.md) of Platypus: the one that
[your role names](permissions.md#a-user-of-the-hosts-for-a-role), and else the user of the agent,
often root. You cannot choose one: `ssh root@web-01` is refused if you would be somebody else there.
To name the right one works too, if the server and the agent have v2.14.0 or later.
You need the same permission, `hosts:exec`, and you reach the hosts that you see in the web UI.
`scp` and `sftp` may do with files what this user may do on the host: the permissions and limits of
the page *Files* do not apply to them.

## Windows hosts

`ssh win-01` opens PowerShell, as a terminal of Platypus does, and a command runs in it too. `scp`
takes paths as `win-01:C:/logs/app.log`; within `sftp` write `/C:/logs`. There is no `rsync`, unless
you install one. A role that names a user of the hosts is refused, as for terminals.

Without a terminal, Windows PowerShell writes in the old code page of Windows, so letters such as `ä` or `你` can arrive
broken. For UTF-8, put one line before the command:

```console
$ ssh win-01 '[Console]::OutputEncoding = [Text.Encoding]::UTF8; Write-Output "你好 äöü"'
你好 äöü
```

Leave it out for a command that gives back text from its input, which arrives right without it. Files are copied
as they are. After an error, as from `Write-Error`, PowerShell may show lines that you did not write, such as
`$platypus_ok = $?`: Platypus puts them after the command, for the exit code.

VS Code opened a folder on Windows Server 2022. It waits only a few seconds for its server on the host to start.
Our test machine was very slow and took longer, so it worked only after we raised that limit. VS Code looks on Windows for a process with the name `sshd`, so the agent runs a
connection as `ssh\sshd.exe` in its data directory. That is a copy of the agent, made at the first
connection and deleted with the agent. It listens on no port. Security software may ask about it.

## What is recorded, and what is not

If the server [records terminals](terminal.md#recordings), it records in the same way what has a terminal in
`ssh`: a shell, and a command with `ssh -t`, such as `ssh -t web-01 htop`. The recording has the
picture and what was typed, and the same people may see it. If the recording cannot begin,
the shell still opens and says so, and the activity log has a row `shell.unrecorded`.

**No recording has:**

- **VS Code**, also not its terminal. The activity log shows that it started a shell and used a port.
- **`scp` and `sftp`.** The activity log shows that files were opened to somebody, not their names and not what is in them.
- **Commands without a terminal**, such as `ssh web-01 uptime`, `rsync` and `git`. The activity log has the
  command, not what it printed.

The activity log also has each connection with its user, host and duration, and each forwarded port.
Who needs all of it recorded turns SSH tools off for the project.

## Ports of the host

`ssh -L` and `ssh -D` reach **only the host itself**, by `localhost`, `127.0.0.1` or `::1`. VS Code needs this.
It also works where [port forwarding](port-forwarding.md) is off for the project or the server:
whoever has a shell on the host reaches its own ports anyway. Only an agent that runs with
`--no-forwarding` refuses it, as whoever runs the host decided so. **VS Code does not work with
such a host**; shells, commands and `scp` do. For everything else in the network of the host there is `platypus-cli forward`, with the list of the project.

`ssh -L` with another target opens the port on your computer, but connections to it end at once. `ssh -v` shows why.

## Turn it off for a project

It is on by default. *Settings → SSH tools* in the project turns it off (permission `projects:settings`). Open
connections end at once, and a new one says why it is refused. Terminals in the web UI go on.

## What ends a connection

- You lose access: you are removed from the project, your role loses `hosts:exec`, the sign-in of `platypus-cli` ends
  after its 90 days or is revoked. That is noticed within about 15 seconds.
- An administrator turns SSH tools off, or the agent or the server restarts.

What was started in the connection ends with it. What detached itself goes on, as with every SSH:
`tmux`, `screen`, `nohup setsid …`. So does the server of VS Code for a while.

## When it does not work

| `ssh` says | |
|---|---|
| `Could not resolve hostname web-01` | The name is not in your SSH configuration: run `platypus-cli ssh setup` again |
| ssh is turned off in this project | A project admin [can turn it on](#turn-it-off-for-a-project) |
| the agent of this host is too old for ssh | [Upgrade the agent](upgrading.md) |
| on this host you are deploy, as your role decides | Leave out the user: `ssh web-01` |
| the agent of this host is too old to check the user | Leave out the user, or [upgrade the agent](upgrading.md) |
| not another user: leave out the user | The server is older than your `platypus-cli`. Leave out the user |
| the user … was not found on this host | Your role names a user that this host does not have |
| the agent cannot become another user on Windows | Your role names a user. Windows hosts take only roles without one |
| the agent of this host runs with --no-forwarding | [Its ports are closed to `ssh`](#ports-of-the-host), so VS Code and `ssh -L` do not work |

`platypus-cli status` says whether you are still signed in.

**Not tried yet**: macOS as the host, and macOS as your computer.

The design, with the ways that were not taken: [SSH tools](design/ssh-tools.md).
