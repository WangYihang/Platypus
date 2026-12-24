# A terminal in a container (#648)

**Status: built** for #648, not merged. For users:
[a terminal in a container](../inventory/software.md#container-terminal).

**Example.** The log of `shop-web` says `cannot read /etc/shop/tls.key`. The
button beside **Logs** opens a shell in it, and `ls -l /etc/shop` shows why.

For Docker and Podman on Linux, beside [logs, start and stop](container-actions.md).

| | A terminal | No shell |
|---|---|---|
| 1440 | ![](container-terminal/terminal-1440.webp) | ![](container-terminal/noshell-1440.webp) |
| 390 | ![](container-terminal/terminal-390.webp) | ![](container-terminal/noshell-390.webp) |

## The command comes from the server

No agent and no plugin changes, as for the [other buttons](container-actions.md#what-runs-the-command):
the server takes the ID and the runtime from the inventory of the host and opens a process
with `sys-process`, as for any terminal:

```
/usr/bin/env -i LC_ALL=C … docker exec --interactive --tty --env TERM=xterm-256color
  --detach-keys=… <id> sh -c '<script>' sh bash sh
```

- The script prints one line, `platypus-shell <process ID> <path>`, and becomes the first of
  `bash` and `sh` that the container has. The server reads the line and removes it.
- If the runtime ends before that line, what it printed says why: no shell, stopped or paused,
  gone. The server sends a fixed sentence for each, and the web UI translates it. Anything else
  is shown as the runtime wrote it. After 30 seconds the server stops waiting.
- A shell of your own choice works with `?shell=`, but `sh` must be there to start it.
- **Detach keys**: the runtimes take Ctrl-P, which shells use for the last command. Podman can
  switch that off. Docker cannot; it gets Ctrl-\ Ctrl-^ Ctrl-\, so only Ctrl-\ waits for the next key.

## Only nohup stays behind

`docker exec` and `podman exec` leave the shell running in the container when they are killed, and
closing a terminal kills them. Tried with both.

| | Kill from the host by process ID | `exec` a `kill` when the terminal closes | **A guard**, chosen |
|---|---|---|---|
| How | find the shell among the host's processes | one more command at the end | a second `exec` without a terminal, open as long as the shell |
| The agent or the server is killed, the link is lost | stays | stays | ends: its input ends |
| Rootless, user namespaces | other process IDs | works | works |

The guard is a small `sh` in the container that waits for the end of its input. Then it ends the
session of the shell: first a hangup, as when a terminal closes, a second later a kill.

- **What ignores the hangup goes on**, as on a host: that is what `nohup` is for. `SigIgn` in
  `/proc/<id>/status` tells it from what only survives the hangup, which is killed. What
  made a session of its own (`setsid`, a daemon) goes on too.
- After `exit` nothing is ended, as on a host. On a host a plain `job &` also outlives a closed tab, as
  the agent kills the shell before it can pass the hangup on; in a container it ends.
- A container engine that was itself started with `nohup` hands the ignored hangup to some of its
  shells, and their jobs then count as started with it.
- If the page is left while the shell still starts, the server waits for it and then ends it.
- The guard shows as one more `sh` in `docker top` while a terminal is open.
- A job that had to be killed can stay as a dead entry (`Z`, no memory, no CPU) if the first
  process of the container does not clean up. `docker run --init` does.

## Otherwise a terminal

Tab, size, recording, `rz` and `sz`, the end of access and what happens when the link is lost are those
of a host's terminal: it is the same code.

- **Permission**: `hosts:exec`. Who may run commands on the host may run `docker exec` anyway.
- **Activity log**: `shell.open` and `shell.close` have name, ID, image and runtime.
- **Recording**: its title is the container, such as `shop-web (nginx:1.27)`. No migration.
- **By name**: `?container=` takes the full ID or a name, for `platypus-cli` and the clients. For a
  name the server collects the containers first, as one that was made again has another ID. Several
  with the name (one in Docker, one in Podman) is 409.
- **Rootless Podman**: the containers of the agent's own user work. Those of another user are not
  in the list, so there is no button; by name the answer is that the host has no such container.
  Entering them would need the agent to become that user.

## Not in scope

Kubernetes (`kubectl exec` has its own permissions), choosing the user or the directory in the
container, a debug container for images without a shell, MCP tools.

## Tried for real

A server and an agent as root with Docker 29.10 and Podman 4.9, with Debian and Alpine in the
containers, and an agent of an ordinary user with rootless Podman 4.9: size and resizing, Ctrl-P, exit
code, an image without a shell, a container that is stopped, paused or unknown. With jobs running:
the client, the agent and the server killed, and the agent stopped; nothing was left. With a `nohup`
job as well: the agent killed, and 120 terminals closed, 24 at a time; only that job was left.
`sz` and `rz` with 5 MB each. Not tried: Podman 5.
