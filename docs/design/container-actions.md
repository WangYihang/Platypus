# Logs, start, stop and restart of a container (#617)

**Status: built** for #617, not merged. For users:
[containers](../inventory/software.md#container-logs).

**Example.** The shop is down. *web-1 → Containers* says `shop-web`, *exited 5
minutes ago*. **Logs** shows its last lines, `cannot read /etc/shop/tls.key`,
and **Start** in the same panel starts it.

For Docker and Podman on Linux. The runtime, the ID, the name and the state come
from the [inventory of containers](autostart-containers.md#containers-complatypussys-containers-linux),
which stays read-only.

| | List | Logs |
|---|---|---|
| 1440 | ![](container-actions/list-1440.webp) | ![](container-actions/log-1440.webp) |
| 390 | ![](container-actions/list-390.webp) | ![](container-actions/log-390.webp) |

## What runs the command

| | New method in a system plugin | **Command from the server**, chosen |
|---|---|---|
| Who fixes the arguments | the plugin | the server; the caller gives an ID, an action and a number of lines |
| Right on the host | may run `docker`, which it has already, but now to change things | none new: `sys-process` runs any command for `hosts:exec` today |
| Works | after signing and an upgrade of the plugin on each host | with every agent that has `sys-process` |
| Without `sys-process` | works | does not; the page says which plugin is missing |
| Activity log | the server's row | the same |
| Effort | plugin, manifest, signature, server, UI | server, UI |

A plugin would only be safer against a caller that can choose arguments, and none
can. It would add a second way to change a host.

The command has the environment that the collector uses, so it reaches the same
runtime, never one that `DOCKER_HOST` or `CONTAINER_HOST` of the agent names:

```
/usr/bin/env -i LC_ALL=C TZ=UTC PATH=… DOCKER_HOST=unix:///var/run/docker.sock
  docker start|stop|restart <id>
  docker logs --timestamps --tail <n> [--since <time>] <id>
```

- **No shell.** The ID must be 64 hex digits *and* in the inventory of this host, so
  it is no option and no other host's. The runtime is taken from there. The number
  and the time are parsed and written again by the server. Names are only shown.
- **Rootless**: what the agent's user sees is listed, and exactly that can be
  used. Containers of other users are not listed, as today.
- **Kubernetes (`crictl`)** has no buttons: the kubelet would undo them.
  **Windows and macOS** have no inventory of containers, so nothing here either.

## Start, stop, restart

- `POST …/hosts/:hid/containers/:cid/start`, `/stop`, `/restart`. Needs `hosts:exec`,
  as for services. Rate limited like commands.
- Start is offered when the container does not run; Stop and Restart when it does, and
  they ask first. The runtime's own time to stop applies (10 s unless set); after 2
  minutes the server answers that it is still not done. An error is shown as the runtime wrote it.
- **Stop can delete.** A container made with `--rm` is gone after a stop (tested with
  both), not after a restart. The inventory does not know it. So before a stop the server asks
  `inspect --format '{{.HostConfig.AutoRemove}}'` and answers 409 `would_delete`, unless
  the request has `delete: true`; the UI then asks again, and says it.
- **It goes on without the page.** The question closes at once and the row says what is being done,
  to everybody who looks at the host (`actions` of the inventory status, from `host_work`). While
  it lasts, another start, stop or restart of the same container is a 409. The same goes for services.
- Afterwards the server collects the containers of the host again, so list and state are true.
- **Compose**: project and service, already collected, stand below the name. One
  container is started or stopped, not what depends on it.
- **systemd** (Quadlet) may start again what was stopped. The label `PODMAN_SYSTEMD_UNIT` is
  in the inventory, and the question then says to use *Services*.

## Logs

- `GET …/hosts/:hid/containers/:cid/logs?lines=200&since=`, 1 to 5000 lines. Needs `files:read`:
  the log is a file on the host and can hold what files hold. Viewers do not see it.
- **Live** is the same request every 2 seconds with the time of the last line, as for the agent's
  log, while the panel is visible. The answer replaces the lines from that time on, so none is
  missing or double. No open stream: `logs --follow` of a quiet container would stay on the host
  after the browser is gone, as the agent notices only at the next line.
- **`--tail` always goes with `--since`.** With 700,000 lines `--since` alone took 1.4 s (Docker) and
  2.4 s (Podman), with `--tail 1000` under 0.05 s. If more than 1000 lines came in 2 seconds, the
  panel says that some were left out.
- **Limits.** The output is read as a process stream, which ends by itself, not as one answer: `sys-process`
  has 16 MB for that. The server cuts a line at 8 KB, keeps the last 2 MB, and stops after 30 s;
  it says what was cut. The browser keeps 5000 lines.
- **Order**: standard output and errors arrive apart and are sorted by time. Lines of standard error have a
  mark at the side, no colour: many programs write everything there.
- **Text**: the server removes escape sequences and control characters, also those that turn the
  direction of text, and keeps what follows the last `\r`. The browser shows plain text, never HTML.
- A `masked` inventory policy masks what it recognizes in a line. That is not all: a secret without a
  name, or over several lines, stays. The page and the guide say that logs can hold secrets. Nothing is stored.

## Activity log

- `container.start`, `.stop`, `.restart`: runtime, name, ID, exit code, error. Category *command*.
- `container.logs`: name and ID, one row in 5 minutes per person and container, as for parts of a
  file. Category *file*. Never the lines.

## The list must be true

Containers are collected on connect and every 24 hours, so the list may say *running* for a shop
that is down. Opening the page collects them again if the last time is over a minute ago and
the person may (`inventory:refresh`). It is the page that asks, with `?opened=true`, so the activity log
has no row for it; a refusal still has one. The state says since when.

## Many containers

The list is paged, filtered and searched by the server, as today. Only the open panel asks for logs.

## Not in scope

Creating, deleting and pausing containers, images, whole Compose projects,
several at once. No MCP tools: a client that may act has `exec`. No migration, no new plugin, no
new permission. A shell in a container came later: [container-terminal.md](container-terminal.md).

## Tried for real

A server and an agent as root with Docker 29.10 and Podman 4.9, and an agent of an ordinary user with
rootless Podman 4.9 (Docker is `denied` there): logs, live, start, stop, restart, `--rm`, a port that
is taken, a program that does not exist, a container that is gone. The last 5000 of 670,000 lines
came in 0.1 s. Not tried: Quadlet, log drivers other than the default, Podman 5.

## Before the merge

- No migration, no new plugin, no new permission. An agent needs `sys-process`, which it has by default.
- New code `would_delete` in the API, and `WouldDelete` in the Python client.
- `docs/swagger.*` and `schema.gen.ts` are generated: after a conflict run `scripts/task gen -- swagger`.
- `internal/apierror/apierror.go` and `internal/server/access/fixture_test.go` conflict with the base: both
  sides added lines, keep both.
- The view is loaded by itself, as the page of a host had reached its size limit. It has a limit of its
  own in `vite/sizeLimits.json`.
- `ops_disk_space.go`: `diskSpaceCut` is now `streamCut`, as both use it.
