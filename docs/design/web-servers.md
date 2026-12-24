# Web servers: sites, configuration, certificates, errors (#604)

**Status: built**, for v2.1.0, as the plugin `com.platypus.sys-web-servers-linux`. It is in the server like
the other system plugins, but no host gets it by itself. How to use it is in
[Web servers](../plugins/WEB_SERVERS.md); how it is shown in [plugins with a report](optional-plugin-pages.md).

One method, `report`, for Nginx and Caddy that are installed on the host. Those in a container are not seen.

## What the programs really do

Tried with nginx 1.18 and 1.27, Caddy 2.6 and 2.10:

| Command | Writes |
|---|---|
| `nginx -t` | **Yes.** It creates log files, temporary directories and the pid file that are missing, owned by root, and opens the ports if they are free |
| `caddy validate` | **Yes.** It creates log files, and with `tls internal` a certificate authority with its private keys |
| `caddy adapt` | Nothing |

So:

- **Nginx**: the plugin reads the configuration itself. It runs `nginx -t` only if nginx runs,
  every file and directory that the test would create exists, and every port is open already. Then
  the test finds all of it and changes nothing. Otherwise it says *not tested*, and why.
  It also has to be so that only root may change each file of the configuration and its directory: the test runs as root and
  loads the modules named there, so whoever may write one could run code as root.
  An agent that is not root is refused the pid file and the keys, which nginx itself may open. If the test
  names nothing else, the answer is *not tested*; a mistake in the configuration is told all the same.
- **Caddy**: `caddy adapt`, with `/dev/null` as home: every command of Caddy 2.6 creates `~/.step`. It finds what is wrong in the Caddyfile, not a certificate file that is missing. The answer is
  *syntax is right*, not *valid*.

## The rest

- **Certificates**: of `ssl_certificate`, of `tls` with files, and those Caddy got by itself for
  its sites. Only the end is read. A warning comes when a sixth of its time is left, at
  most 14 days: whoever renews by itself does so at a third.
- **5xx**: the answers in the access logs of the last 24 hours, read from the end, with `.1` when the log is younger.
  At most 8 MiB of each log and 24 MiB in all; the page says since when it counted. For nginx the
  `log_format` says where status and time are.
- **Secrets**: from a configuration come names, addresses and paths, and nothing else. The message of a failed
  test has all between its first and last quote taken out, since that is text of the configuration; file and line stay. Of a log only numbers leave the host.

## Decisions taken for the owner

| Decision | Price |
|---|---|
| `nginx -t` only when it changes nothing | After a change that adds a log or a port the answer is *not tested*, until nginx was reloaded |
| No test if others than root may change the configuration | *Not tested* where a deploy user owns `conf.d` |
| [Fixed commands](fixed-commands.md), not `exec`, which would allow `nginx -s stop` | Agents of this release only. A program that others than root may change is not started |
| `/etc/nginx` is read whole, and certificates below `/etc` by their usual names | Keys may lie beside them. Only blocks of certificates are decoded, nothing of them is returned |
| Access logs under `/var/log` only, `*.log` and `*.log.1` | Others are named with *outside the plugin's read scope* |
| No Apache, no `stream` of nginx, no configuration of Caddy that came over its API | They are missing on the page, and the guide says so |

## For the changelog

- **Web servers** (#604), a plugin to install where it is needed: sites and addresses of Nginx and Caddy, whether the configuration
  is valid, when certificates end, and the share of 5xx answers of the last day. It changes nothing on the host.
- (plugins) A plugin that is not built in and has a method `report` can show what it found: *Plugins*,
  **Show report**. `GET …/agents/{id}/plugins` has `methods`. Agents have to be upgraded.
