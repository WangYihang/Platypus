# Hardening a server

What the defaults already do, and what is left to you before the server
faces a network you do not trust. *Admin → Protections* [shows what is off](#the-page-protections). Whoever controls the server can run
commands on every host, so treat it like a jump host.

## Do these first

1. **Create the first admin at once**, with a long random password. Until
   then anyone who has the one-time secret (`bootstrap.secret` in the data
   directory) can do it. The secret is removed once an admin exists.
2. **Keep the KEK apart from the data**: together they decrypt every CA
   private key. [A backup](backup.md) has both, encrypted with a password. `platypus-server install`, Compose and Helm
   do this; a bare `platypus-server` keeps `ca.kek` in the data directory
   and warns (`ca_kek_in_data_dir`). See
   [the KEK](configuration.md#the-ca-key-encryption-key).
3. **Turn on a second factor** for yourself, and require it of everybody
   ([below](#a-second-factor)). The setup of a new server offers both.
4. **Give browsers a certificate they can check** ([below](#tls)).
5. **Limit who reaches port 9443.** Agents and browsers share it. If all
   your hosts are on one network or VPN, open it only there
   (`--listen 10.0.0.5:9443`, `PLATYPUS_BIND` in Compose,
   `networkPolicy.ingressFrom` in Helm, or a firewall). Where the hosts are, open it
   for UDP too: there the server only tells agents
   [their public address](hosts.md#the-public-address).

## The defaults

| | Default | To do |
|---|---|---|
| Port 9443 | every interface, TLS 1.2 or newer | limit it as above |
| Port 9443, UDP (STUN) | tells whoever asks the address they come from, nothing else. An answer is never longer than the question, and each address gets at most 50 a second | `--stun-listen=off` if you do not need it |
| Ops port 9464 (metrics, pprof, probes; no sign-in) | single binary: 127.0.0.1. Compose: its own network. Helm: the namespace and `networkPolicy.metricsFrom` | never publish it |
| User | `install`: an unprivileged system user, sandboxed. Images: uid 65532, no capabilities, read-only root filesystem | do not run a bare `platypus-server` as root |
| Files | the data directory is created 0700; keys and the one-time secret are 0600 | keep the directory's mode when you restore a backup |
| New passwords | 12 characters or more; servers from before v2.14.0 keep 8. Common passwords are refused | *Shortest password* in *Admin → Server settings*, 8 to 64 |
| New hosts | wait for an admin's approval | keep *Require admin approval* on |
| Grafana of the Compose profile | `127.0.0.1:3000`, `admin` / `admin` | set `GRAFANA_ADMIN_PASSWORD` in `.env` before the first start |
| Outgoing, agents | the server; `api.ipify.org` or `ident.me` if a host's [public address](hosts.md#the-public-address) is not found otherwise | turn off *Ask websites* in *Admin → Server settings* |
| Outgoing | agent binaries, geo data from github.com, checked against the release key | `PLATYPUS_RELEASE_URL=off`, or a mirror |
| Outgoing, [usage statistics](usage-statistics.md) | nothing. One message a week once an administrator agrees, and only in a release that has an address for it | `PLATYPUS_USAGE_STATISTICS=off`, so that nobody can agree |

## The page Protections

*Admin → Protections* lists six of them, those that are off first, each with a button to the place where it is changed: a second factor for everybody,
passwords of 12 characters or more, no plugins of unknown publishers, a server channel that tells of [accounts and rights](alerts.md#accounts-and-rights), a KEK apart from the data, and the approval of new hosts.
The page is for whoever has `admin:settings`. It is a list to look at, not an alarm: nothing else in the web UI reminds you of it.

An upgrade changes none of your settings, so a server from before v2.14.0 can have more of them off than a new one.

## A second factor

**The setup of a new server offers one**, right after the first administrator is created, with *Require this of everybody* ticked. It is required only after your own one has
worked, so you cannot lock yourself out. *Not now* requires nothing of anybody.

With it, signing in takes the password and a six-digit code of an
authenticator app. Each user turns it on under **Account → Sign-in**. A
[passkey](passkeys.md) takes the place of both, and unlike a code it cannot be passed on by a false
sign-in page.

- **Require it** under **Admin → Server settings**: *Require a second factor* of
  nobody (the default), administrators or everybody. An administrator is
  somebody whose role on the server is `admin` or has an `admin:` permission.
  It applies at once: somebody without one sees only the page that sets it up,
  and their terminals and tunnels end. You need one yourself first.
- **Recovery codes**, ten, are shown at setup. Each replaces the app for one
  sign-in. Keep them where the phone is not.
- **Somebody lost the phone and the codes**: an administrator removes the
  second factor under **Admin → Users**. A
  [link for a new password](permissions.md#links-to-join-and-for-a-new-password)
  does not remove it. Make sure who is asking, for example
  by calling them.
- **The last administrator lost them**: run
  `platypus-server user remove-second-factor NAME` on the server, with its
  configuration and account, for example after
  `docker compose exec platypus-server`. The server can keep running. It ends
  the sessions of that user, within 30 seconds.
- **Access tokens are not affected**, also where it is required. Look through
  them when you turn it on: a token still works without a code. But it cannot
  remove anybody's second factor or change who must have one.
- **Changing administrators, changing your own second factor and backing up the
  server** take the password of your account and a code again, also when you are signed in. So somebody who finds
  your browser open, or steals a session, cannot stay as an administrator.
  See [permissions](permissions.md).
- **A new access token asks as well**, and so do a new secret, more rights for a token and the code for
  [`platypus-cli`](command-line.md). A token works on when the session has ended, up to a year. The page asks once
  in 5 minutes, and not right after signing in. This needs no second factor: without one it is the password.
- **Giving somebody else access asks in the same way**: a new user, an invitation, a password for somebody else or a link for one, a wider role,
  a new member of a project, and removing a second factor or passkeys. One answer is enough for several people in a row.
  [What asks](permissions.md#what-asks-who-you-are).
- **What a stolen session can still do** without the password: run commands on hosts, make schedules and enrollment tokens, delete ordinary users. An access token with
  `admin:users` that exists already also still creates ordinary users. *Admin → Activity* shows all of it: look there if a session or a token may have been stolen.
- **If somebody may know your password**, change it. That revokes your access tokens and links
  too, unless you tick *Keep these tokens and links*.
- **Be told**: a channel under *Admin → Server channels* can tell of [new administrators, removed second factors, tokens with wide
  rights and sign-ins from new networks](alerts.md#accounts-and-rights). Stopping these messages asks who you are too.
- **The clocks** of the server and the phones must agree to about 30 seconds.
- The secrets are sealed with the KEK. If it is lost, only recovery codes
  work.

A code does not stop a false sign-in page that passes it on at once, nor
does it protect a browser that is signed in already from anything else.

### Administrators from a script

No access token can [change an administrator](permissions.md). A script makes one,
or sets the password, on the server, with the configuration and the account of the server, for example
after `docker compose exec platypus-server`:

```sh
platypus-server user make-admin alice --password-file /run/secrets/alice
platypus-server user set-password alice --password-file /run/secrets/alice
```

- `make-admin` gives a user that exists the role `admin`. For a new user it takes
  the password from the file, or asks for it on the terminal.
- `set-password` works for every user. It ends their sessions and access tokens. With
  `--remove-passkeys` it also removes their [passkeys](passkeys.md#somebody-else-had-the-account).
- Both are in the activity log as `system:command-line`. The server can keep
  running; it notices within 30 seconds. With `--password-file /dev/stdin` the password
  need not be in a file.
- To take the role away from somebody, or to delete an administrator, sign in and
  use **Admin → Users**.

## TLS

Agents recognise the server by a pinned key inside the connection
([agent link security](agent-link.md)), but like browsers and the install
command they also need a valid certificate around it. Either:

- **A reverse proxy or Ingress** with a public certificate: Compose has a
  [proxy profile](deploy-compose.md#reverse-proxy-profile), Kubernetes an
  [Ingress](deploy-kubernetes.md#tls-termination). Keep the server's own port
  private, and name the proxy in `PLATYPUS_TRUSTED_PROXIES`, and only it:
  the sign-in throttle and the activity log take the client's address from
  its headers.
  The proxy must write `X-Forwarded-For` itself, or remove the one that the client
  sent. In nginx: `proxy_set_header X-Forwarded-For $remote_addr;`. With only
  `X-Real-IP` set, a client can claim any address.
- **Your own certificate**: put `cert.pem` (with its chain) and `key.pem`
  (0600, readable by the server's user) in the data directory. It must name
  the host of `--external-addr`. The server never changes these files, and
  takes over renewed ones within a minute. If the certificate comes from a
  private CA, renew it from the same CA: agents trust the one that was in
  use when they were installed.
- **The server's own certificate** (the default) is not known to browsers.
  Compare the SHA-256 fingerprint your browser shows with the log line
  `ingress_tls_cert_fingerprint` before you accept it. It lasts 30 days and
  the server renews it 10 days before the end, so browsers ask again about
  every 20 days. Agents, install commands and the CLI's `--ca` trust the
  project CA that signs it, and notice nothing.

Do not use the install commands that skip TLS verification outside a
network you trust. With a certificate that hosts trust, the web UI makes commands
that check it ([how it decides](agent-link.md#when-the-certificate-is-not-checked)).

## Secrets

- Give secrets as files (`*_FILE`), not as values in `.env` or on the
  command line ([list](configuration.md#secrets-and-_file-variants)).
- `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN` as shown in the Compose guide never
  expires, has no limit of uses and approves hosts by itself. Set
  `..._TTL` and `..._MAX_USES`, or leave out `..._AUTO_APPROVE`.
- Never use `--dev` in production.

## People

- An operator can run commands on a host as the user of its agent: usually
  root on Linux, and SYSTEM where the agent is a
  [Windows service](agent-link.md#as-a-windows-service).
- Few global admins; everyone else gets a role in the projects they need.
  An operator can read and change files and run commands on the hosts of a
  project; a viewer cannot ([roles](permissions.md#built-in-roles)).
- Give scripts and MCP clients a personal access token of their own, with
  few scopes and an end date.
- Set hosts that you only want to watch to [look only](look-only.md): their agents
  refuse terminals, commands and changes, whatever the server asks.
- [Port forwarding](port-forwarding.md) is off. Once it is on for the server
  and a project, operators can open tunnels to every target in the project's
  list. A wide address range can include the
  [cloud's metadata address](port-forwarding.md#what-to-know-before), and with
  it the credentials of cloud machines: list only what is needed. An agent
  started with `--no-forwarding` never forwards.
- [Remote desktop](remote-desktop.md) is off. Once it is on for the server and a
  project, only administrators can open desktops, until you give another role
  `desktops:open`. A desktop may be the open session of somebody else. Leave
  *Send the clipboard* off where text must not leave the hosts.
- [Hosts behind other hosts](hosts-behind-hosts.md) is off. Once it is on for the
  server and a project, every host of the project listens on port 7420: open it
  between the hosts only. An agent started with `--no-relay` never connects others.
- [Direct copies](command-line.md#large-files-directly) are off. Once they are on for the server
  and a project, a user who may copy a file learns the IP addresses of the host, and
  the host sends a few small UDP packets to the addresses that the user's computer names. Nobody else can
  connect: the keys are for one copy. An agent started with `--no-direct` never does it.
- [Join keys](join-key.md) are off. Once they are on for a project, whoever has a good key can add
  machines to it without approval. Limit a key to your networks and to few days and hosts, and revoke it afterwards.
- *Admin → Server settings → Recordings* sets whether terminals and
  [desktops](remote-desktop.md#the-recording) are recorded. Changes are in the activity log; it can be downloaded.

## Stay up to date

- Watch the repository's releases and
  [security advisories](https://github.com/WangYihang/Platypus/security/advisories).
  Only the [latest minor release](../SECURITY.md#supported-versions) gets
  fixes.
- Check what you download: [how](quickstart.md#1-get-the-binary). Each
  release has a list of what is inside (`sbom.cdx.json`).
- [Back up the server](backup.md) every night to another machine, keep the password
  of the backup elsewhere, and try a restore.
