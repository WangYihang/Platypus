# Credential files (#478) and network security (#477)

Two more Linux collectors in the shape of
[autostart and containers](autostart-containers.md): a wasm plugin that
pages bounded JSON, an inventory kind with a policy switch, rules in Go,
findings that also show in Security, a host view, and one operation each
behind REST and MCP. Only what differs from that page is written here.

| | Credential files | Network security |
|---|---|---|
| Plugin | `com.platypus.sys-credential-files-linux` | `com.platypus.sys-net-security-linux` |
| Kind | `credential_files` | `network_security` |
| Capability | `fs.read` | `fs.read` |
| Answers | Which credential files are here, and who can open or change them? | What can be reached from outside, what filters it, who answers DNS, which certificates run out? |

## Shared

- **Storage.** The tables of #443 and #446 are typed per kind and do not
  fit. One migration adds two generic tables, which also serve later kinds:
  `host_audits` (the head, by host and kind) and `host_audit_items` (`type`,
  `username`, `name`, `flags`, `details` as JSON), and the two switches
  `collect_credential_files` and `collect_network_security`. Findings go
  into `host_inventory_findings` as before.
- **Server.** One repository, one collect function and one set of
  operations take a kind's item type and rules; a kind adds its rules, its
  filters and its view.
- **Plugins.** What `sys-autostart-linux` has for paging over named
  sources and for reading with warnings moves to the `collector` crate, and
  so does the `/proc/net` parser of `sys-net-linux`. Both get a new version
  and behave as before.
- **Permissions.** `inventory:read` and `inventory:refresh`. Nothing here is
  a secret value, so there is nothing to mask.
- New findings open alerts under the rule *New security finding*, like those of
  autostart and containers (#467).

## Credential files

### What it reads

**The plugin opens one file, `/etc/passwd`.** Of everything else it asks
only for owner, mode, size and time. The agent has no capability for that
alone: `fs.read` would allow it to open them, so a test runs the collector
on a host where opening any other file fails. A credential is recognised by
its path; whether one is really in the file is not known, and said.

| Kind | In each home | System |
|---|---|---|
| `cloud` | `.aws/credentials`, `.azure/{accessTokens,msal_token_cache,service_principal_entries}.json`, `.config/gcloud/{application_default_credentials.json,credentials.db,access_tokens.db}`, `.aliyun/config.json`, `.config/doctl/config.yaml`, `.config/rclone/rclone.conf`*, `.s3cfg`, `.boto`* | |
| `cluster` | `.kube/config`, `.vault-token`, `.terraform.d/credentials.tfrc.json`, `.terraformrc`* | `/etc/kubernetes/*.conf`, `/etc/kubernetes/pki/{,etcd/}*.key`, `/etc/rancher/k3s/k3s.yaml` |
| `registry` | `.docker/config.json`*, `.config/containers/auth.json`, `.npmrc`*, `.pypirc`, `.cargo/credentials{,.toml}`, `.gem/credentials`, `{.composer,.config/composer}/auth.json`, `.m2/settings.xml`*, `.gradle/gradle.properties`* | `/var/lib/kubelet/config.json` |
| `git` | `.git-credentials`, `.config/git/credentials`, `.netrc`, `.config/gh/hosts.yml`*, `.config/glab-cli/config.yml`* | |
| `database` | `.pgpass`, `.my.cnf`*, `.mylogin.cnf` | `/etc/mysql/debian.cnf` |
| `gpg` | `.gnupg/private-keys-v1.d/*.key`, `.gnupg/secring.gpg` | |
| `mail` | `.msmtprc` | `/etc/postfix/sasl_passwd{,.db}`, `/etc/exim4/passwd.client` |
| `tls_key` | | `/etc/ssl/private/*`, `/etc/pki/tls/private/*`, `/etc/letsencrypt/archive/*/privkey*.pem` |
| `network` | | `/etc/wireguard/*.conf`, `/etc/openvpn/{,client/,server/}*.key`, `/etc/NetworkManager/system-connections/*`*, `/etc/ipsec.secrets`*, `/etc/ppp/{chap,pap}-secrets`*, `/etc/krb5.keytab` |
| `env_file` | `.env`*, `.env.{local,prod,production,staging,dev,development,test}`* in the home and in the directories directly in it | the same in `/srv`, `/opt` and `/var/www` |

\* may hold a credential, often does not. The names of `.env` files are fixed,
because finding others would take the right to list those directories.

### Scopes

`/etc/passwd`; `/hom?`, `/home/*`, `/roo?` and, for `.env`, `/sr?`, `/op?`,
`/var/ww?` (names and modes in these directories, not what is below); each
file above by its name, in homes as `/**/.aws/credentials`; and each
directory on the way to one, also by name (`/**/.aws`), because a closed
directory protects an open file. The `.env` names, as `/**/.env`, are the only
wide ones. No directory is allowed with everything below it.

### Item

`type` (the kind above), `path`, `user` (whose home), `uid`, `gid`, `owner`,
`mode`, `size`, `mtime_unix`, `certain` (false for *), `closed_by` (the
directory that keeps others out), `flags`. No content, no part of it, no
hash. Size stays because an empty file is no credential: those are skipped
and counted.

### Rules (`credential_files.<rule>`)

| Severity | Rule | When |
|---|---|---|
| high; medium for * | `readable_by_everyone` | other users can read it, and every directory above lets them in |
| high | `writable_by_everyone` | the file, or a directory above it without the sticky bit |
| high | `owned_by_other` | in a home, and the owner is neither root nor that user; not for `.env` files |
| medium; low for a system group (gid under 1000) | `readable_by_group` | the group is not root's nor the owner's own (a primary group that several accounts share is not) |
| medium | `writable_by_group` | the same groups |
| medium | `owner_has_no_account` | the uid is not in `/etc/passwd`; the next account with it gets the file |
| low | `protected_by_directory_only` | open to everyone, but a directory above is closed: a copy or a move opens it; not for * |

A home outside `/home` and `/root` is not in scope itself, so whether it is
closed is unknown: the finding then has confidence medium and says so. A
home that is `/` is not looked at. Age is shown, not judged: a file's time is not when its key
was issued.

### Next to the other audits

- **`sys-config-audit`** opens files and searches their text for secrets, on
  demand. Its question is *what is in there*, this one's *who can get at it*,
  collected every day without opening anything. Three of its checks look at
  modes too (`cloud.aws.world_readable`, `webapp.config.world_readable`,
  `ssh.private_keys.private_world_readable`). They stay: they rate a file
  whose secret it has just seen. The view links to it for the content.
- **SSH audit** has `~/.ssh` and the host keys. They are not repeated here;
  the view links to it.
- **Command history** has the shell history.

### Not covered, and said in the view

Files under other names or in other places, `.env` files deeper than one
directory, ACLs (only the mode is read), files inside containers, keyrings,
instance metadata, and whether a file really holds a credential or the
credential still works.

## Network security

### What it reads

| Part | From | By |
|---|---|---|
| Listeners, TCP and UDP | `/proc/net/{tcp,tcp6,udp,udp6}`; the program, its user and its systemd service from `/proc/<pid>/{fd,status,cgroup}` | the plugin |
| Resolver | `/etc/resolv.conf`, `/run/systemd/resolve/resolv.conf` (what is behind the stub), `/etc/systemd/resolved.conf` and `.d` | the plugin |
| Certificates | the directories below | the plugin; the server parses them |
| Firewall | the rules in the kernel | `sys-firewall-linux`, new method `firewall_state` |

- **Firewall.** The rules are not in `/proc`; reading them takes `nft` or
  `iptables-save`, which `sys-firewall-linux` already may run. It gets a
  method that sums up what it already reads: per address family, does the
  input chain drop what no rule allows (`default_deny`: a policy, or a last
  rule without a condition), drop some of it (`partial`), or nothing
  (`open`)? The new plugin therefore needs no `exec`. Without
  that plugin, or without root, the state is `unknown` with the reason.
- **Listeners** come from the code `sys-net-linux` uses too (`sockets` and
  `owners` in the shared crate). Command lines are not read: they may hold
  secrets.
- **Certificates.** The plugin takes the first `CERTIFICATE` block of a file
  and nothing else; Go's `crypto/x509` parses it on the server, so there is
  no new library and no ASN.1 of our own. The server keeps subject, names,
  issuer, validity, key type and signature algorithm, not the block.
- Nothing is looked up and no connection is made.

### Scopes

- `/proc/net/tcp`, `tcp6`, `udp`, `udp6`, `if_inet6`; `/pro?`, `/proc/*/fd`,
  `/proc/*/fd/*`, `/proc/*/status`, `/proc/*/cgroup`, `/etc/passwd` (names
  of users). The agent follows a link before it checks
  the path, so a descriptor's file cannot be opened through these.
- `/etc/resolv.conf`, `/run/systemd/resolve/{resolv,stub-resolv}.conf`,
  `/run/NetworkManager/{resolv,no-stub-resolv}.conf`,
  `/run/{resolvconf,netconfig}/resolv.conf` (where `/etc/resolv.conf` leads
  on some distributions), `/etc/systemd/resolved.conf`,
  `/etc/systemd/resolved.conf.d`.
- Certificates, each directory by name and in it `*.crt`, `*.cer`, `*.pem`:
  `/etc/ssl`, `/etc/ssl/certs`, `/etc/pki/tls/certs`, `/etc/nginx/{ssl,certs}`,
  `/etc/apache2/ssl`, `/etc/httpd/ssl`, `/etc/haproxy/certs`,
  `/etc/kubernetes/pki{,/etcd}` (`*.crt` only),
  `/etc/letsencrypt/archive/*/cert*.pem` (the newest of each name). Not
  `/etc/ssl/private`, `*.key` or `privkey*`. A `.pem` may hold a key next to
  the certificate; the plugin skips it.

The system's CA store (links into `/usr/share/ca-certificates`, the bundle
files) is counted, not listed.

### Items

- `firewall`: the state per family with backend and number of input rules.
  An item like the others, so the head stays the same for all kinds.
- `setting`: search domains, DNSSEC and DNS over TLS as configured;
  `resolver_file`: mode, owner and where a link leads.
- `listener`: `proto`, `address`, `port`, `scope` (`all`, `public`,
  `private`, `link_local`, `loopback`), `programs`, `service` (by port).
- `resolver`: `address`, `scope`, `path`, `line`, `operator` when well known.
- `certificate`: as above, with `path`, `self_signed`.

### Rules (`network_security.<rule>`)

"Exposed" is a listener on all addresses or on one that is not loopback or
link-local.

| Severity | Rule | When |
|---|---|---|
| high; medium behind `default_deny` | `data_service_exposed` | an exposed port of a service that often runs without a login: Docker API, Redis, Memcached, MongoDB, Elasticsearch, etcd, CouchDB, ZooKeeper, kubelet read-only |
| medium; low behind `default_deny` | `database_exposed` | MySQL, PostgreSQL, SQL Server, Oracle and the like |
| medium; low behind `default_deny` | `cleartext_service_exposed` | Telnet, FTP, TFTP, rsh, rlogin, rexec |
| medium | `no_firewall` | nothing is dropped, and something is exposed |
| medium | `ipv6_not_filtered` | IPv4 is `default_deny`, IPv6 is not, and the host has a global IPv6 address |
| low | `firewall_allows_the_rest` | `partial`, and something is exposed |
| medium | `certificate_expired`, `certificate_expires_soon` | past, or within 14 days (low within 30), but not before three quarters of its lifetime are over: a certificate for six days is not always about to expire |
| medium | `weak_certificate` | RSA under 2048 bits, or signed with MD5 or SHA-1 and not self-signed |
| high | `resolver_file_writable` | others can write `resolv.conf` or `resolved.conf` |
| low | `resolver_unknown` | a public resolver that is not a well-known one: check who runs it |

Ports published by Docker (`docker-proxy`) do not pass the input chain, so
`default_deny` does not lower them. A port says what usually runs there, so
these findings have confidence medium. A low port alone, a self-signed
certificate or a well-known public resolver is shown, not judged.

### Not covered, and said in the view

Firewalls outside the host (cloud security groups, routers) and so whether a
port can really be reached; whether a rule allows one port; listeners in
other network namespaces (Containers has the published ports); rules
of iptables-legacy where `iptables-save` is the nftables variant; certificates
in other places, in Java or PKCS #12 stores or served from memory; whether a
certificate is in use; `/etc/hosts`. Proxies are in Environment, SSH port
forwarding is in SSH.

## Limits, per collection

| | Credential files | Network security |
|---|---|---|
| Items | 20 000, 500 an account | 5 000, of them 2 000 listeners, 50 resolvers of a file |
| One directory | 1 000 entries | 1 000 entries |
| One file | – | 256 KiB; `/proc/net/*` 8 MiB |
| Descriptors looked at for the program | – | 50 000 |
| Time | no new page after 75 s | the same |

## Views

Both under *Security & network*, on the shared head, findings and
`DataTable`. **Credential files**: one table with search and filters for
kind, user and flag. **Network security**: the firewall and the resolver as
lists, a table of listeners (exposed ones first) and one of certificates (by
expiry).

## Open questions

1. A number for the one migration (both kinds, so #477 needs none).
2. Names: the issue says `sys-secret-surface`; `sys-credential-files-linux`
   says what it lists. OK?
3. New versions of three signed plugins (`sys-autostart-linux`,
   `sys-net-linux`, `sys-firewall-linux`) in the same signing round. Without
   the first two, about 200 lines would exist twice; the third is needed for
   the firewall state.
