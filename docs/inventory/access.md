# SSH, logins and credential files

## SSH audit

*SSH* shows the settings sshd runs with, for ordinary users and for root, the
keys of the host, who can log in with which key, and
[findings](../host-inventory.md#findings).

![SSH view of a host: what could not be read, two findings, and the effective sshd settings with their value for root](../screenshots/host-ssh.webp)

**Private keys are never collected.** Of a user's private key, the collector
reads the first 512 bytes on the host, to see whether it is encrypted.

Without `inventory:secrets`, the options before a key (`command=`, `from=` and
others) and the settings that name a command are masked.

| Check (`ssh_audit.…`) | Severity |
|---|---|
| sshd accepts empty passwords `permit_empty_passwords` | critical; medium while password login is off |
| sshd offers SSH protocol 1 `protocol_1` | critical |
| root can log in with a password `root_password_login` | high |
| sshd does not check file permissions `strict_modes_off` | high |
| The sshd configuration can be changed by others `config_file_permissions` | high |
| A configuration file holds a private key `private_key_in_config` | high |
| A host key is weak `weak_host_key` | high |
| The host key is also on other hosts `shared_host_key` | high |
| A private host key is open to others `host_private_key_permissions` | high; info if only a group may read it |
| A weak key is authorized `weak_authorized_key` | high |
| Others can change an authorized keys file `authorized_keys_permissions` | high; medium if only a group has the access |
| Others can write to a .ssh directory `ssh_dir_permissions` | high; medium if only a group has the access |
| A private key is open to others `private_key_permissions` | high; medium if only a group has the access |
| sshd accepts passwords `password_authentication` | medium |
| sshd trusts other hosts to authenticate users `hostbased_authentication` | medium |
| Users can set environment variables for their login `permit_user_environment` | medium |
| Forwarded ports are open to the network `gateway_ports` | medium |
| Unauthenticated connections are never closed `login_grace_time_unlimited` | medium |
| Others can write to a home directory `home_dir_permissions` | medium |
| A private key has no passphrase `unencrypted_private_key` | medium |
| sshd offers weak ciphers `weak_ciphers` | medium or low, by algorithm |
| sshd offers weak key exchange `weak_kex` | medium or low, by algorithm |
| sshd offers weak MACs `weak_macs` | medium, low or info, by algorithm |
| sshd accepts weak signatures `weak_signature_algorithms` | medium or low, by algorithm |
| root can log in over SSH `root_login` | medium; info when keys or forced commands only |
| Passwords may be accepted through PAM `keyboard_interactive` | low |
| Many authentication attempts per connection `max_auth_tries` | low |
| Users can open network tunnels `permit_tunnel` | low |
| X11 forwarding is on `x11_forwarding` | low |
| sshd does not log logins `log_level_quiet` | low |
| A certificate authority is not limited to principals `cert_authority_without_principals` | low |
| A from= option lets every address in `key_from_matches_everyone` | low |
| A key sets environment variables `key_sets_environment` | low |
| A key has an option OpenSSH does not know `unknown_key_option` | low |
| An authorized keys file has lines that are not keys `invalid_key_lines` | low |
| A key is authorized for several users `shared_authorized_key_users` | low |
| A key is authorized on other hosts too `shared_authorized_key_hosts` | info |
| Keys are also accepted from other sources `external_key_sources` | info |
| Unrestricted keys can log in as root `root_key_unrestricted` | info |

- The findings on shared keys compare the host with the last collection of the
  others. The other host shows them after its own next collection. The number
  of hosts can be 10 minutes old for a key on 100 hosts or more.
- When `sshd -T` does not work, the settings are worked out from the files, the
  confidence is `medium` or `low`, and the algorithms are not checked.
- In *Security*, these findings take the place of the check `ssh.config` of
  the security scan. When the audit is more than 48 hours older than the scan,
  both are shown.

With `inventory:history`, each key shows when it was last used, on this host
and in the project. Before you remove a key as
unused, check the [coverage](#coverage) of the logins, where this comes from.
sshd logs the key only from `LogLevel INFO` on.

### Adding and removing keys

When somebody leaves, search for their keys in *Inventory → SSH keys*, tick them and choose **Remove keys…**.
The keys go from every account of every host that is known to have them. **Also look on the other Linux
hosts** finds keys that were added since the last collection. For somebody new, tick hosts under *Hosts* and
choose **Add SSH keys…**: paste the content of the `.pub` file and name a user who exists on each host.

Both need `hosts:exec` and become a [task](../hosts.md#tasks), for at most 500 hosts and 20 keys. The page of the
task lists each file. For Linux hosts whose agent runs as root.

- A key is found by its fingerprint, in the files that sshd reads (`AuthorizedKeysFile`, also inside `Match User` and
  `Match Group`). Every copy goes, with or without options. The other lines stay as they are, and so do owner, rights and SELinux label.
- **The last way in stays.** Where nobody who can become root could sign in by SSH afterwards, the host is not changed
  and shows as **Needs approval**: root, or a member of `sudo`, `wheel` or `admin`. **Remove there too…** removes the key
  all the same. If the host cannot tell, it asks as well.
- **Open SSH sessions are not ended**, and the account itself stays, with its password.
- The old file stays beside the new one, as `.authorized_keys.platypus-20261224-201500~`. **Restore…** on the page of the
  task puts it back, unless the file was changed since. Nothing deletes these copies.
- Keys that sshd gets from an `AuthorizedKeysCommand`, and certificates of a `TrustedUserCAKeys`, are in no file. The
  result says that they were not looked at. It says the same of an `AuthorizedKeysFile` that holds only for some
  connections (`Match Address`, `Match LocalPort`), and where `sshd -T` fails; then only `~/.ssh/authorized_keys` and
  `authorized_keys2` were searched.
- Afterwards the keys of the host are collected again. **Not checked afterwards** means that this did not happen, because
  the collection is off or failed.
- cloud-init, Ansible or the agent of a cloud may write a key again. Remove it there too. The alert
  [*New SSH key*](../alerts.md) reports a key that comes back.
- A key with options (`from=`, `command=`), a certificate, a DSA key and RSA under 2048 bits cannot be added.

| Code | What to do |
|---|---|
| `not_writable` | The file is as it was. The reason is beside it: a disk that is full or read-only, a link to a file that the user may not write, or a file with the key that the user has made unreadable |
| `changed_since` | Somebody changed the file meanwhile. Look at it, then retry |
| `still_there` | The next collection found the key again, in the named file. A tool may have written it |
| `no_user`, `no_key_file` | Make the user first; sshd is set to read no key file for them |
| `not_root`, `unsupported` | The agent has to run as root, on Linux |

## Login timeline

*Logins* shows logins and logouts, failed logins, sudo, su, boots and
shutdowns, by user, source, address, kind, result and time. The summary has
counts by day, the addresses and names with the most failures, and last logins.

![Logins view of a host: counts and last logins, the logs and times not covered, and the timeline of logins, sudo and failed attempts](../screenshots/host-logins.webp)

| Source | Has |
|---|---|
| `wtmp` | logins, logouts, boots, shutdowns |
| `btmp` | failed logins |
| `journal` | what sshd, sudo and su logged |
| `auth_log` (`/var/log/auth.log`, `/var/log/secure`) | the same, for the time the journal does not cover |
| `utmp` | who is logged in now; shown in the summary, not in the timeline |

Rotated files are read too. systemd's newer `wtmpdb` is not. The lines of the
logs are not stored, only what was read from them. The commands of sudo and su
are stored with the secrets in them; a `masked` [policy](../host-inventory.md#policy) masks these.

<a id="what-is-stored-and-for-how-long"></a>The first collection goes back 30
days. Events are then **kept for good**, without a limit per host, unless an
admin [sets one](../host-inventory.md#storage-lifecycle). A host with sshd open to the internet can
add tens of thousands of failed logins a day.

**One attempt counts once**, however many lines the logs have for it. A connection that ends before the login, such
as with a key that the host does not know, counts as one failed login. If the log names no user for it, it is not
counted.

<a id="sums-of-old-failed-logins"></a>**Failed logins older than a month are summed**: one row per hour, address,
user and kind, with the number of attempts and the times of the first and the last. The view says so
("Sum of one hour"), and in the API and in exports such a row has `sum_from_us` or `sum_from`. The
port, the process and the method of the single attempts are gone then. Logins that worked stay one by one.

Times are those of the host's clock. The end of a session is shown when the
logs have it.

<a id="one-event-in-two-logs"></a>sshd writes a login to `wtmp` and to the
journal. It is shown once, with both sources, when user and address are the
same and the times are at most 5 seconds apart. If one log writes the name in
another way, both show.

### Coverage

The view says since when the timeline is complete, which logs could not be
read, and which gaps it has. A gap is time that a limit or an error left out.
The next collections fill it, the newest first; logins that worked and sudo
come before failed logins. A gap stays when the log was rotated away.

Two things cannot be seen: a rotated file that is missing, and records that an
intruder removed. A local user can write lines to a text log, so an event from
`auth_log` proves nothing.

### Names that may be passwords

People type their password where the user name goes, and sshd logs it. A name in
a failed login that is not an account in `/etc/passwd` is therefore shown as
`[redacted]` without `inventory:secrets`, and cannot be searched for. This also
hides the failed logins of accounts from LDAP or SSSD.

## Credential files

*Credential files* lists the files in which tools keep credentials, and says
who can read or change them.

**None of them is opened.** The collector knows them by their path, and reads
only owner, permissions, size and time. So it does not know whether a
credential is in the file, or still valid.

| Kind | In each home | Of the system |
|---|---|---|
| `cloud` | AWS, Azure, Google Cloud, Alibaba Cloud, doctl, rclone, s3cmd, boto | |
| `cluster` | `.kube/config`, Vault, Terraform | `/etc/kubernetes`, k3s |
| `registry` | Docker, Podman, npm, PyPI, Cargo, RubyGems, Composer, Maven, Gradle | the kubelet's `config.json` |
| `git` | `.git-credentials`, `.netrc`, `gh`, `glab` | |
| `database` | `.pgpass`, `.my.cnf`, `.mylogin.cnf` | `/etc/mysql/debian.cnf` |
| `gpg` | private keys in `.gnupg` | |
| `mail` | `.msmtprc` | Postfix, Exim |
| `tls_key` | | `/etc/ssl/private`, `/etc/pki/tls/private`, Let's Encrypt |
| `network` | | WireGuard, OpenVPN, NetworkManager, IPsec, PPP, `/etc/krb5.keytab` |
| `env_file` | `.env` and `.env.{local,prod,production,staging,dev,development,test}` in the home and in the directories directly in it | the same in `/srv`, `/opt` and `/var/www` |

Empty files are only counted.

| Check (`credential_files.…`) | Severity |
|---|---|
| Any user can read a credential file `readable_by_everyone` | high; medium when not `certain` |
| Any user can replace a credential file `writable_by_everyone`: the file, or a directory above it without the sticky bit | high |
| Another user owns a credential file in a home `owned_by_other`: neither its user nor root | high |
| A group can change a credential file `writable_by_group` | medium |
| A group can read a credential file `readable_by_group` | medium; low for the group of a service (gid under 1000) |
| A credential file belongs to an account that is not there `owner_has_no_account` | medium |
| Only a closed directory protects a credential file `protected_by_directory_only`: open to everyone in a closed directory; only for files that are `certain` | low |

`certain` is a file that has credentials for sure, by its name; `.npmrc`, for
example, is not. The permissions of all directories above count: a file that
is open to all in a closed directory cannot be reached.

**Not covered**: files with other names or in other places, `.env` files
deeper in a directory, access control lists (ACL), files in containers,
keyrings, the metadata service of a cloud machine, and accounts whose home is
`/`.
