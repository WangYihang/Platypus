# Backing up and restoring the server

One command writes everything that belongs to a server into one encrypted file,
while the server runs. Another one puts it back.

```bash
platypus-server backup -o platypus.tar.gz.age
platypus-server restore platypus.tar.gz.age
```

> **Without its password a backup is worthless.** Nobody can recover the password,
> we cannot either. Keep it in a safe place that you can reach when the
> server is gone, such as a password manager, and not beside the backup.

* [What is in it](#what-is-in-it)
* [Make a backup](#make-a-backup)
* [In the web UI](#in-the-web-ui)
* [Every night](#every-night)
* [Restore](#restore)
* [PostgreSQL and S3](#postgresql-and-s3)
* [Open a backup without Platypus](#open-a-backup-without-platypus)

## What is in it

The database, the files in the data directory, the TLS key and the KEK, which
decrypts the private keys of the CAs. You do not need a copy of the KEK of its
own any more. The whole file is encrypted, because the database also has
password hashes, the tokens of alert channels and all that was collected
from your hosts.

**Not in it:**

- recordings of terminals and desktops, as they can be large: add `--recordings`;
- what the server fetches or makes again: agent binaries from GitHub, geo data, the
  downloaded lists of known vulnerabilities;
- files on their way to [many hosts](transfers.md#one-file-to-many-hosts), which the server deletes after 7 days;
- a PostgreSQL database and the objects in an S3 bucket: [see below](#postgresql-and-s3).

The command lists what is in the backup, with the number of files, and what it left out.
Look at that list once: what you miss there is not in the file.

## Make a backup

The command asks for the password on a terminal. Elsewhere give it in the
variable `PLATYPUS_BACKUP_PASSWORD` or in a file with `--password-file`. It needs at
least 12 characters. Encrypting takes about 320 MB of memory for a moment, on top of
what the server uses: mind that where the container has a memory limit.

**Docker Compose**, in the folder of the Compose file:

```bash
read -rs PLATYPUS_BACKUP_PASSWORD && export PLATYPUS_BACKUP_PASSWORD
docker compose exec -T -e PLATYPUS_BACKUP_PASSWORD platypus-server \
  platypus-server backup > platypus.tar.gz.age
```

**Docker**, with the `docker run` of [Install](install.md#docker):

```bash
read -rs PLATYPUS_BACKUP_PASSWORD && export PLATYPUS_BACKUP_PASSWORD
docker exec -e PLATYPUS_BACKUP_PASSWORD platypus \
  platypus-server backup > platypus.tar.gz.age
```

**systemd**, after `platypus-server install`:

```bash
sudo platypus-server backup --data-dir /var/lib/platypus \
  --ca-kek-file /etc/platypus/ca.kek -o platypus.tar.gz.age
```

**Kubernetes**, with the password in the file `password`:

```bash
kubectl -n platypus exec -i platypus-0 -- \
  platypus-server backup --password-file /dev/stdin < password > platypus.tar.gz.age
```

Look at the end of the output, or at the exit code: when a backup breaks off, the
file is incomplete. `restore` recognises such a file and refuses it.

For a moment the command needs free space in the data directory, as much as the
database is large. In a test with 1.6 GB the server went on working, and
the copy took 5 seconds.

`--no-encryption` leaves out the password **and the keys**. Such a file can only be
restored on the same server, which still has its keys. It is meant for a
copy just before an upgrade; do not take it elsewhere, as anyone can
read it.

## In the web UI

A server administrator can also make a backup under *Admin → Server status*, for
example before a change, or to move to another machine:

1. **Back up now** asks for a password for the file, of at least 12 characters, and then for the
   password of your account, with a code if you have a [second factor](hardening.md#a-second-factor).
2. The server makes the backup in the background, one at a time. You can leave the page.
3. **Download** asks for the password of your account again, and for the next code of the
   app: each works once. A browser can go on with a
   download that broke off, as long as you are signed in and begin again within five minutes.

The server deletes the file after 24 hours, or when you do. Until then it lies in the folder
`.backup-web` in the data directory. The server needs free space there: twice the
size of the database, plus that of the files. It does not keep the password. If it stops while it makes the
backup, the page says so and you make a new one.

This takes a full administrator who signed in with the browser: an
[access token](api.md) or an AI agent cannot do it. Start, end, download and
deletion are in the activity log. With PostgreSQL the page shows no button: use
[`pg_dump`](#postgresql-and-s3).

It does not replace a backup every night on another machine. The warning about an old
backup goes away once a download is complete, not before.

## Every night

Let the machine do it, and take the files to another one: a backup on the disk of
the server is lost with that disk. Put the password into
`/root/platypus-backup.password` (`chmod 600`), and this into
`/etc/cron.daily/platypus-backup` (`chmod 755`):

```sh
#!/bin/sh
set -eu
umask 077
cd /opt/platypus # the folder of the Compose file
out=/var/backups/platypus-$(date +%F).tar.gz.age
PLATYPUS_BACKUP_PASSWORD=$(cat /root/platypus-backup.password)
export PLATYPUS_BACKUP_PASSWORD
docker compose exec -T -e PLATYPUS_BACKUP_PASSWORD platypus-server platypus-server backup > "$out.part"
mv "$out.part" "$out"
find /var/backups -name 'platypus-*.tar.gz.age' -mtime +30 -delete
# Copy $out to another machine here.
```

With systemd instead of Compose, use the command from above in place of the
`docker` line, with `--password-file /root/platypus-backup.password` and
`-o "$out"`; the lines with `cd`, `PLATYPUS_BACKUP_PASSWORD` and `mv` go.

**The server warns you** when the last encrypted backup is more than 7 days old. Administrators
see it in the status bar and in *Admin → Server status*. The number of days is a setting,
`backup.warn_days`; 0 switches the warning off, for example if you make snapshots of the
volume. With PostgreSQL the page says *not known*, as the server cannot see its backups. For monitoring there is the metric
[`platypus_last_backup_timestamp_seconds`](observability.md#server-metrics).

Try a restore now and then, on another machine: only then do you know that the
backup and the password are good.

## Restore

Use the version that made the backup, or a newer one. The server must be
stopped. `restore` checks the whole file before it changes anything.

If the server has data already, it refuses. With `--replace` it moves that data into the folder
`before-restore-<time>` in the data directory, for you to delete when
everything works.

A new server without accounts can also restore [in the web UI](#restore-in-the-web-ui).

**Docker**, with the `docker run` of [Install](install.md#docker). On a new machine leave out the
second line:

```bash
read -rs PLATYPUS_BACKUP_PASSWORD && export PLATYPUS_BACKUP_PASSWORD
docker stop platypus && docker rm platypus
docker run --rm -i -v platypus_data:/app/data -e PLATYPUS_BACKUP_PASSWORD \
  ghcr.io/wangyihang/platypus-server:<version> restore < platypus.tar.gz.age
```

Then start the server with the command of Install.

**Docker Compose, with [the one file](install.md#docker-compose)**, on a new machine or on the old one:

```bash
read -rs PLATYPUS_BACKUP_PASSWORD && export PLATYPUS_BACKUP_PASSWORD
docker compose stop
docker compose run --rm -T --no-deps -e PLATYPUS_BACKUP_PASSWORD platypus-server \
  restore < platypus.tar.gz.age
docker compose up -d --wait
```

**Docker Compose, [with the full setup](deploy-compose.md)**: the KEK is a file of yours there, which the container cannot
write. On a new machine, take it out of the backup first:

```bash
read -rs PLATYPUS_BACKUP_PASSWORD && export PLATYPUS_BACKUP_PASSWORD
(umask 077 && mkdir -p secrets && docker run --rm -i -e PLATYPUS_BACKUP_PASSWORD \
  ghcr.io/wangyihang/platypus-server:<version> restore --print-kek \
  < platypus.tar.gz.age > secrets/ca.kek)
sudo chown 65532:65532 secrets/ca.kek
```

Then go on as above.

**systemd**: on a new machine, run `platypus-server install` first
([quickstart](quickstart.md#4-keep-it-running-linux)).

```bash
sudo systemctl stop platypus-server
# only on a new machine:
sudo sh -c 'umask 077 && platypus-server restore --print-kek platypus.tar.gz.age > /etc/platypus/ca.kek.new && mv /etc/platypus/ca.kek.new /etc/platypus/ca.kek'
sudo platypus-server restore --replace --data-dir /var/lib/platypus \
  --ca-kek-file /etc/platypus/ca.kek platypus.tar.gz.age
sudo systemctl start platypus-server
```

**Kubernetes**: see [the Helm guide](deploy-kubernetes.md#backup-and-restore).

Agents reconnect by themselves if the server has the same address as before. For
another address, see [The server gets a new address](agent-link.md#the-server-gets-a-new-address).

What happened after the backup is gone:

- Hosts that were added since have to be installed again: their agent stops with
  `certificate serial … was not issued by this server`. All others connect by themselves.
- Hosts, users, tokens and certificates that were removed or revoked since are valid
  again: remove or revoke them once more.
- Passwords and [second factors](hardening.md#a-second-factor) are those of the backup. Who has set up a second factor
  since signs in without one until they set it up again, and recovery codes that were used
  since work again.

Everybody has to sign in again, as `restore` ends all sessions. It also ends the open
[links to join or for a new password](permissions.md#links-to-join-and-for-a-new-password): make new ones.
Access tokens go on working. With PostgreSQL the sessions and links of the dump stay, also links that
were used since: take them back under *Admin → Users*.

So the newer the backup, the better.

### Restore in the web UI

A new server that has no accounts yet can take the backup in the browser, instead of
creating the first admin:

1. Switch the old server off, and leave it off: two servers with the same data take the
   agents from each other.
2. Install the new server, in the version that made the backup or a newer one. Open it and
   choose **Restore a backup instead** where it asks for the first admin.
3. Enter the secret from [`bootstrap.secret`](install.md), the file and its password. The
   server takes no upload without that secret.
4. The page shows the version, the date and the number of hosts in the backup. Nothing has
   changed so far.
5. **Restore and start again** puts the data in place, and the server starts with it. Then sign in with
   an account of the old server.

The file is sent in parts of 8 MiB, which a proxy must let through. When the connection breaks, the upload
goes on by itself while the page stays open. The data directory needs free space for the
file and for what is in it.

If something is wrong with the file, the page says so and the new server stays as it was. If the restore
fails at the end, the server starts again with its old data and a new `bootstrap.secret`.

With systemd, Kubernetes or Compose from a checkout, the server cannot replace its own KEK. The page then
shows the command that reads it from the backup: put the KEK in place as described above, start the
server again and begin once more. PostgreSQL has no restore in the web UI.

## PostgreSQL and S3

**PostgreSQL** has its own tool, or your provider makes the backups. Dump the
database first, then the rest:

```bash
pg_dump -Fc "$PLATYPUS_DATABASE_URL" > platypus.dump
platypus-server backup --without-database -o platypus.tar.gz.age
```

With the [PostgreSQL of our Compose files](deploy-compose.md#postgresql) the dump runs in its container.
`pg_dump` must be at least as new as the PostgreSQL server. The dump is not
encrypted. To restore, stop all servers, run `pg_restore -d "$PLATYPUS_DATABASE_URL"
platypus.dump` into an empty database, and then `platypus-server restore`.

**Several replicas** have nothing of their own on disk: the dump and the KEK are all
there is to back up.

**S3**: the objects in the bucket are not copied. Turn on versioning or
replication of the bucket.

## Open a backup without Platypus

The file is a `tar.gz`, encrypted with [age](https://age-encryption.org):

```bash
age -d platypus.tar.gz.age | tar xz
sha256sum -c SHA256SUMS
```

`backup.json` has the version, the time and what was left out; `platypus.db` is the
SQLite database, `files/` the data directory, and `keys/` the KEK and the
TLS key.
