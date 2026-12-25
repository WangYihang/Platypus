# Your own SSH tools for a host (#669)

**Status: proposed**, for v2.5.0. "Tried" means: throwaway code, a real server and agent on Linux, OpenSSH 9.6 and VS Code 1.151.

**In one sentence: `platypus-cli ssh setup` once, then `ssh web-01`, `scp`, `rsync`, `git` and VS Code work, as the user that your role names, on a host without an SSH server, an open port or a key.**

## What the user types

```console
$ platypus-cli login https://platypus.example.com     # as today
$ platypus-cli ssh setup
Added 12 hosts of the project shop to ~/.ssh/config. Try: ssh web-01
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
  ProxyCommand "/usr/local/bin/platypus-cli" ssh proxy --profile platypus.example.com --project 7c1e… --user %r %n
  StrictHostKeyChecking no
  UserKnownHostsFile /dev/null
  LogLevel ERROR
```

- **Names are those of Platypus**, written out, so VS Code shows them. After new hosts, run `setup` again.
- **No host by mistake.** Profile and project are fixed in the entry. For a second project with a `web-01` too, `setup` leaves the name out and proposes `--prefix shop-`, which gives `ssh shop-web-01`.
- **`User platypus` stands for the user of your role.** `ssh root@web-01` is refused with "your role decides the user: ssh web-01", instead of being somebody else silently.
- **No question about a host key.** Platypus knows the host by the agent's certificate, so a key of SSH adds nothing.

## The choice: an SSH server inside the agent

For each connection the agent starts its own program again as the user of the role, and that speaks SSH on its input and output.
`ssh proxy` carries the bytes through the server, as for a terminal. SSH asks for no key, as Platypus has let the user in already.
The program (`/root/.platypus/agent/bin`, mode 0700) is root's alone, so it starts as root and becomes `deploy` before it reads a byte.

| | A. The host's own sshd, through a tunnel | B. `sshd -i`, started by the agent | **C. In the agent** |
|---|---|---|---|
| Must be on the host | sshd running, an account, your key, `host:22` in the project's targets | OpenSSH server installed | **Nothing** |
| Who you become | Whoever the key opens. Tried: a role that names `deploy` got root | The role's user | **The role's user** |
| Tried | Works once a key is there; without: `Permission denied` | As `deploy` yes. Fails for accounts with `nologin`, and as root if sshd never ran | **All tools below** |
| Platypus can record | Host, time, bytes. The rest is encrypted for it | The same | **Also commands and forwarded ports** |
| Windows hosts | Where sshd is installed | Not tried | Later, see question 3 |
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

**Not tried**: macOS and Windows as the user's computer, macOS and BSD as a host (it compiles), Windows as a host, losing a tag while connected.

## Rights and limits

- The permission is `hosts:exec`, as for the terminal: SSH can do nothing that a terminal cannot. The sign-in of `platypus-cli` has it already.
- Tags (#612), the role's user (#618), losing access and the checks while connected are those of the terminal, as it is the same operation.
- Forwarding (`-L`, `-D`) reaches **only localhost of the host**, which VS Code needs. Everything else stays with
  [`platypus-cli forward`](../port-forwarding.md) and the project's list of targets. An agent with `--no-forwarding` refuses localhost too.

## What is recorded, and what is not

- **Recorded** in the activity log: who, which host, as which user, from when to when; each command that a tool starts, such as
  `rsync --server … /srv/site/`; that a shell or a file transfer (SFTP) was opened; each forwarded port. Secrets are masked as in other commands.
- **Not recorded**: what is typed in a shell and what it prints, names and content of files sent by `scp`, and what happens in VS Code, which appears as `bash`
  and a port. The server passes on encrypted bytes; the list comes from the agent. The page and the guide say so.

![The page of a host](ssh-tools/1-host-1440.webp)

## What is new, in lines without tests

| Part | Lines |
|---|---|
| Agent: SSH server with terminal, commands, SFTP and localhost; starting it as the user. Uses `golang.org/x/crypto/ssh` (there already) and `github.com/pkg/sftp` (new; both make the agent 0.7 MB larger) | 430 |
| Server: a new kind of stream, the WebSocket, rows of the activity log | 220 |
| CLI: `ssh setup`, `ssh setup --remove`, `ssh proxy` | 220 |
| Web UI: the page above | 180 |

The throwaway code has 690. **No plugin changes, no migration.** Server and agent need v2.5.0. A direct connection (#646) would carry it without a change here.

**Out**: an SSH port on the server, `ssh -R`, your SSH agent on the host (`ssh -A`), X11, containers, choosing the user.

## Tests

- Agent: OpenSSH, `scp` and `rsync` against the built agent, as root and as a user; exit codes; end of input; no process left after a cut.
- Server: the existing tests over all routes for the role's user, tags and lost access get the new route. One more: an old agent refuses.
- CLI: `setup` twice changes nothing; own entries stay; doubled and odd names (`-x`, `a b`, `*`) never reach the file.
- By hand before the release: VS Code, and the OpenSSH of macOS and Windows.

## Questions for the owner

1. **Is an SSH shell recorded where terminals are?** The server records terminals. Li works with `ssh web-01`, and later you want to see what Li did.
   (a) The activity log only: "Li opened a shell, 14 minutes". (b) The screen of `ssh` shells too, about 60 lines more; VS Code and `scp` still leave gaps.
   **Recommended: a**, and the page says it. A recording with gaps looks complete and is not.
2. **Does SSH need a switch of its own?** Port forwarding is off in the project shop, and Li types `ssh -L 5432:localhost:5432 web-01`.
   (a) No switch: it works, as Li can use that database from the terminal anyway. (b) SSH is off until an admin turns it on for the project.
   **Recommended: a.** With b, the one step of setup becomes two people and two steps.
3. **Windows hosts in v2.5.0?** Li types `ssh win-01`. (a) "Not for Windows hosts yet", and `platypus-cli terminal win-01` works as today.
   (b) Also Windows, about 350 lines more and tests on a real machine, without a role that names a user (#618 refuses that there).
   **Recommended: a**, and b when somebody asks.
