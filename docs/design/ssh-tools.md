# Your own SSH tools for a host (#669)

**Status: built**, for v2.8.0, see the [guide](../ssh-tools.md); the answers of the owner are at the end. "Tried" means: a real server and agent on Linux, OpenSSH 9.6 and VS Code 1.151.

**In one sentence: `platypus-cli ssh setup` once, then `ssh web-01`, `scp`, `rsync`, `git` and VS Code work, as the user that your role names, on a host without an SSH server, an open port or a key.**

## What the user types

```console
$ platypus-cli login https://platypus.example.com     # as today
$ platypus-cli ssh setup
Your SSH configuration has 12 hosts of the project now. Try: ssh web-01
Left out: db-1 (your SSH configuration has this name already), old-3 (two hosts have this name)

$ ssh web-01
deploy@web-01:~$ exit
$ scp nginx.conf web-01:/tmp/
$ rsync -a ./site/ web-01:/srv/site/
$ git clone web-01:repos/shop.git
$ code --remote ssh-remote+web-01 /srv/site           # or web-01 in the list of VS Code
$ ssh -L 8080:localhost:8080 web-01                   # a service on the host itself
```

`setup` writes a file of its own and puts one line, `Include platypus_config`, at the top of `~/.ssh/config`:

```
Host web-01 web-02 cache-01
  User platypus
  StrictHostKeyChecking no
  UserKnownHostsFile /dev/null
  LogLevel ERROR
Match originalhost web-01,web-02,cache-01 user platypus
  ProxyCommand /usr/local/bin/platypus-cli ssh proxy --profile=platypus.example.com --project=7c1e… --user=platypus %n
Host web-01 web-02 cache-01
  ProxyCommand /usr/local/bin/platypus-cli ssh proxy --profile=platypus.example.com --project=7c1e… --other-user %n
```

- **Names are those of Platypus**, written out, so VS Code shows them. After new hosts, run `setup` again.
- **No host by mistake.** Profile and project are fixed in the entry. For a second project with a `web-01` too, `setup` leaves the name out and proposes `--prefix shop-`, which gives `ssh shop-web-01`.
- **`User platypus` stands for the user of your role.** `ssh root@web-01` is refused with "on this host you are deploy, as your role decides", instead of being somebody else silently. `ssh` tells the name to the agent, which passes it to the server with the first thing that starts.
- **No question about a host key.** Platypus knows the host by the agent's certificate, so a key of SSH adds nothing.

## The choice: an SSH server inside the agent

Since then the server and the writing of the configuration are packages for any Go program, in [`pkg/ssh`](../../pkg/ssh/README.md). What only Platypus needs, such as the change of the user and the questions to the server, is in `internal/agent/sshserve`.

For each connection the agent starts its own program again as the user of the role, and that speaks SSH on its input and output.
`ssh proxy` carries the bytes through the server, as for a terminal. SSH asks for no key, as Platypus has let the user in already.
The program (`/root/.platypus/agent/bin`, mode 0700) is root's alone, so it starts as root and becomes `deploy` before it reads a byte.

| | A. The host's own sshd, through a tunnel | B. `sshd -i`, started by the agent | **C. In the agent** |
|---|---|---|---|
| Must be on the host | sshd running, an account, your key, `host:22` in the project's targets | OpenSSH server installed | **Nothing** |
| Who you become | Whoever the key opens. Tried: a role that names `deploy` got root | The role's user | **The role's user** |
| Tried | Works once a key is there; without: `Permission denied` | As `deploy` yes. Fails for accounts with `nologin`, and as root if sshd never ran | **All tools below** |
| Platypus can record | Host, time, bytes. The rest is encrypted for it | The same | **Also shells, commands and forwarded ports** |
| Windows hosts | Where sshd is installed | Not tried | **Yes**, without a role that names a user |
| New lines | 200 | 300 | **1,050** |

**C, because only it has one step for the user, the right user on the host and nothing to install.** A stays possible by hand:
`platypus-cli forward -L 2222:localhost:22 --host web-01`. An SSH server inside the CLI was not tried: files, `rsync` and VS Code
would each need a way of their own to the host, and still a new agent.

## What was tried with C

| | Result |
|---|---|
| `ssh`: command, exit code, input to its end, terminal, new window size, Ctrl+C | Works. A connection takes 0.07 s |
| `scp` of 50 MB both ways | Works, 0.8 and 0.9 s on one machine (A: 1.2 s up) |
| `rsync` with `--delete`, `git push` and `clone`, `tar` through a pipe | Works |
| VS Code Remote-SSH, the real program | Opens the folder, its server runs as `deploy` |
| Role names `deploy`; or a user that the host does not have | uid and groups of `deploy`, `/etc/shadow` refused; or nothing starts, never root |
| Role without a user, agent runs as root | root, like the terminal today |
| Host hidden from the member by tag; member removed while connected | "not found"; cut after 14 s, no process left |
| An agent of today | Refused. The real text will be "upgrade the agent" |

**Windows** (Server 2022 in a virtual machine). As a host: command, exit code, terminal, new window size, Ctrl+C, a recording, `scp`, `sftp`
and VS Code work, and nothing is left after a cut. (VS Code waits a few seconds for its server to start; this slow machine needed a longer limit.) VS Code walks up from its script to a process named `sshd` and waits for ever without one: so
the agent runs a connection there from a copy of itself with that name. As the user's computer: `ssh` and `scp` of Windows work.

**Tried and given up: UTF-8 for every command on Windows.** Without a terminal, Windows PowerShell 5.1 writes in the code page of its
console, 437 on our machine. We gave the programs of a connection one hidden console with code page 65001. The text was right then, but with that
code page for input, PowerShell puts a byte-order mark before all that it pipes into a program: `"x" | findstr "^x"` finds nothing, without an error.
A statement before the command (`[Console]::InputEncoding`, without the mark) repairs that only for this PowerShell, not for one that the command starts, as `powershell -File x.ps1`,
and it cannot stand before `param`. Broken letters can be seen and a broken pipe cannot, so the code page stays and the guide has the line for UTF-8.

**Not tried**: macOS as the user's computer, macOS and BSD as a host (it compiles), VS Code that runs on Windows, losing a tag while connected (the code is that of terminals).

## Rights and limits

- The permission is `hosts:exec`, as for the terminal: SSH can do nothing that a terminal cannot. The sign-in of `platypus-cli` has it already.
- Tags (#612), the role's user (#618), losing access and the checks while connected are those of the terminal, as it is the same operation.
- Forwarding (`-L`, `-D`) reaches **only localhost of the host**, which VS Code needs, also where port forwarding is off in the project:
  a shell on the host reaches it anyway. An agent with `--no-forwarding` refuses it, as the owner of the host decided so; VS Code does not work there. Everything else stays with [`platypus-cli forward`](../port-forwarding.md) and the project's list of targets.
- **A switch for each project**, on by default, in the project's settings. Off refuses new connections with the reason and cuts open ones.
- A host without the plugin for terminals has no SSH either.

## What is recorded, and what is not

- **Recorded like a terminal**, where the server records terminals: every shell or command with a terminal (`ssh web-01`, `ssh -t web-01 htop`), picture and input,
  with the same rules for who may see it. If the recording cannot begin, the shell still opens, says so, and has the row `shell.unrecorded`, as a terminal does.
- **In the activity log only**: who, which host, as which user, from when to when; each command without a terminal, such as
  `rsync --server … /srv/site/`; that a file transfer (SFTP) was opened; each forwarded port. Secrets are masked as in other commands.
- **Nowhere**: names and content of files sent by `scp`, and what happens in VS Code, which appears as `bash` and a port.
- The agent ends the encryption, so it says what is started and sends picture and input of a terminal. It starts nothing before the server has answered.
- What a connection started ends with it. Only if its process on the host is killed by force, as when memory runs out, programs stay on Linux and macOS.

![The page of a host](ssh-tools/1-host-1440.webp)

## What is new, in lines without tests

| Part | Lines |
|---|---|
| Agent: SSH server with terminal, commands, SFTP and localhost; starting it as the user; Windows. Uses `golang.org/x/crypto/ssh` (there already) and `github.com/pkg/sftp` (new; both make the agent 0.7 MB larger) | 750 |
| Server: a new kind of stream, the WebSocket, recording, the switch, rows of the activity log | 450 |
| CLI: `ssh setup`, `ssh setup --remove`, `ssh proxy` | 220 |
| Web UI: the page above, the switch | 250 |

**No plugin changes.** One migration, 149, for the switch. Server and agent need v2.8.0. A direct connection (#646) would carry it without a change here.

**Out**: an SSH port on the server, `ssh -R`, your SSH agent on the host (`ssh -A`), X11, containers, choosing the user.

## Tests

- Agent: OpenSSH, `scp` and `rsync` against the built agent, as root and as a user; exit codes; end of input; no process left after a cut.
- Server: the existing tests over all routes for the role's user, tags and lost access get the new route. One more: an old agent refuses.
- CLI: `setup` twice changes nothing; own entries stay; doubled and odd names (`-x`, `a b`, `*`) never reach the file.
- By hand before the release: VS Code, and the OpenSSH of macOS and Windows.

## Answers of the owner

1. **Shells of SSH are recorded where terminals are**, by the same rules; the page and the guide say what is not in a recording.
2. **A switch for each project**, on by default, that an admin of the project can turn off.
3. **Windows hosts too, in v2.8.0**: `ssh`, `scp` and VS Code, with the shell that a terminal of Platypus opens there. A role that names a user stays refused there (#618).
