# Web servers (Nginx, Caddy)

A plugin of Platypus for Linux hosts, to install where you need it. It shows:

- the sites of Nginx and Caddy with their addresses
- whether the configuration is valid
- when the certificates expire
- the share of 5xx answers in the access logs of the last 24 hours

It changes nothing and stores nothing. It looks when you ask.

## Install and use

The plugin comes with the server, but no host gets it by itself. Press **Install** beside it under **Plugins** on
the host, or start in the **Marketplace** under *Included with the server*. What it asks for is ticked
([more](USERS.md#included-with-the-server)). From a terminal:
`platypus-cli plugin install sys-web-servers-linux --host HOST`. Its report is then in the side list of the host. Installing needs `plugins:manage`, the
report `rpc:invoke`, and both an agent of v2.1.0 or later.

The agent has to run as root to read most logs and to test Nginx.

## Is the configuration valid?

| Answer | Meaning |
|---|---|
| Valid | `nginx -t` accepted it |
| Syntax is right | `caddy adapt` accepted the Caddyfile. Caddy finds some mistakes only when it loads it, such as a certificate file that is missing |
| Invalid | With file and line. A restart would fail now |
| Not tested | The test would have changed something, was not safe, or was refused a file because the agent does not run as root; the notes say what |

`nginx -t` is not harmless: it creates log files and directories that are missing, and opens free ports.
So the plugin runs it only if Nginx runs and all of them exist. After you add a site with a new
log or port, reload Nginx, and the next report tests again.

The test runs as root and loads the modules that the configuration names. So it is not run either if others than
root may change a file of the configuration or its directory; the notes name it.

Text from the configuration can be a secret, so it is left out of the message: `unknown directive …`.

## Certificates

*Warning* means that less than a sixth of the time of the certificate is left, at most 14 days. Certbot and Caddy
renew when a third is left, so a warning means that renewing fails. *Critical*: it has ended.

The plugin may read certificates below `/etc` that are named `*.crt`, `*.cer`, `cert*.pem` or
`*chain*.pem`, and those of Caddy in `/var/lib/caddy`.

## 5xx answers

From 1 % it is a *warning*, from 5 % and 10 answers *critical*. **Since** says from when on it counted:
at most 8 MiB of each log and 24 MiB in all are read, so on a busy server it may be less than a day.
Logs have to be in `/var/log` and be named `*.log`. Caddy writes an access log only if the site has `log`.

## What it does not see

- web servers in containers, and Apache
- `stream` blocks of Nginx
- a configuration of Caddy that is not in `/etc/caddy`, such as one loaded over its API

## What it may do

Four fixed commands: `nginx -V`, `nginx -t -q`, `caddy version` and `caddy adapt`. The dialog shows them, and the plugin
cannot change them ([more](SECURITY.md#fixed-commands-commands)). The programs have to be in directories that only root can change;
otherwise the agent does not start them, and the notes say that. Caddy from its release archive or Docker image
belongs to the user 1001: `chown root:root /usr/bin/caddy`.
