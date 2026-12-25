# Backup, upgrade and the notice of a new version

**Status: built** on a branch that waits for v2.0.0, see [Before the merge](#before-the-merge). [#620](https://github.com/WangYihang/Platypus/issues/620) backup and restore, [#640](https://github.com/WangYihang/Platypus/issues/640) upgrade, [#639](https://github.com/WangYihang/Platypus/issues/639) notice, in this order, all after v2.0.0.

## In short

- `platypus-server backup` writes one encrypted file to stdout or a path while the server runs.
- `platypus-server restore` reads it into a stopped server.
- `scripts/upgrade.sh` runs on the machine, outside the container: back up, change the version, wait, and go back by itself.
- The server asks GitHub once a day for the newest release. It tells administrators and does nothing else.

## What we tried

On 4 cores, December 2026, with data of `scripts/loadtest` (1,000 hosts). The commands do not exist yet: a small Go program and a shell script stood in for them.

| Tried | Result |
|---|---|
| `VACUUM INTO`, 1.6 GB, from a second process, with about 460 writes a second | 4.6 s; the slowest write took 11 ms; the copy is sound |
| SQLite's backup API in one step, same load | 2.7 s, but the slowest write took 73 ms and the copy keeps the free space |
| The same API in small steps, same load | **Does not end**: each write of the server starts it again. 8 MB after 12 s |
| `VACUUM INTO`, 4.9 GB, nothing writing | 28 s, 4.5 GB; `quick_check` 12 s |
| tar and gzip (level 1) of that copy, beside other work | 24 s, 1.2 GB. For 1.6 GB: gzip 9.6 s and 413 MB, zstd 10.0 s and 384 MB |
| 1.6 GB through `docker compose exec -T` / `run -T` | 2.5 s out, 3.4 s in, same checksum |
| A key encrypted with `filippo.io/age`, then opened with the `age` program | Works; 0.6 s for each try of a password |
| `pg_dump` 16 against PostgreSQL 17 | Refuses: "server version mismatch" |
| `pg_dump -Fc` and `pg_restore` 17 of the 1.6 GB data (2.4 GB in PostgreSQL) | 13 s and 157 MB; 30 s back |
| rc.1 → rc.2 → `main`, then rc.2 and rc.1 again on that database (release binaries) | All start and are ready, rc.1 (schema 50) on schema 112 too |
| rc.2 on a database with a newer contract migration | Refuses to start and says why |
| Upgrade in Compose to an image that exits at once | `up --wait` fails within seconds; the old version was back 9 s after the start of the script |
| The same, after the new version applied a contract migration | The old version refuses, the backup is restored, the old version runs: 7 s |
| Upgrade in Compose from rc.2 to `main` | 4 s with the backup, for a small database |
| `PLATYPUS_VERSION=v2.0.0-rc.2@sha256:…` in `.env` | Compose accepts it: version and exact image in one value |
| Image `v2.0.0-rc.1` on ghcr.io | **Is not rc.1**: it reports `main-9daf17f9`, built on 24 December. The tag was moved |

Tried after building: the commands of the guide in Compose, with systemd (in a container) and in Kubernetes (kind). Not tried: arm64, a real S3 bucket.

## Backup

```bash
docker compose exec -T -e PLATYPUS_BACKUP_PASSWORD platypus-server platypus-server backup > platypus.tar.gz.age
sudo platypus-server backup --data-dir /var/lib/platypus --ca-kek-file /etc/platypus/ca.kek -o platypus.tar.gz.age
kubectl exec -i platypus-0 -- platypus-server backup --password-file /dev/stdin < password > platypus.tar.gz.age
```

The command runs beside the server, as a second process, and needs nothing from it. The file is a tar.gz inside one [age](https://age-encryption.org) file:

```
backup.json          version, schema, time, a mark of the KEK, what is left out and why
platypus.db          made with VACUUM INTO
files/…              the data directory
keys/                ca.kek, cert.pem and key.pem
SHA256SUMS           last, as it is made while writing; `sha256sum -c` reads it
```

- **Files.** Everything in the data directory except a short list, so that a folder that comes later is not forgotten. Left out: what the server fetches or makes again (`release-cache`, `geo`, `spool`), files sent to many hosts (`bulk-files`, gone after 7 days), `bootstrap.secret`, and `recordings` unless `--recordings` is given. Plugins and your own `releases/` are in.
- **Order.** The database first, then the files. A file deleted in between is only missing; a recording without its file already answers `410 Gone`.
- **Space.** The copy of the database lies in the data directory for a moment, because `/tmp` in the container has 64 MB. The command checks the free space first and deletes the copy also after an error.
- **Keys.** The command reads the KEK from where the server has it, so it works for a Compose secret, a systemd credential and a key in the data directory. Without a password it stops. A forgotten password cannot be recovered; the command says so before and after.
- **The whole file is encrypted** (question 1): the database has password hashes, and the tokens of alert channels in the clear. `--no-encryption` is for the short-lived backup of the upgrade: without the keys, mode 0600.
- **A backup that breaks off** has no end that age accepts, and no SHA256SUMS. `restore` refuses it (tried with a client that was killed).
- **PostgreSQL.** We leave the database to `pg_dump`. It must be at least as new as the PostgreSQL server, our image has none, and managed databases have backups of their own. `backup` then stops and shows the `pg_dump` command; `--without-database` writes the rest. Dump the database first.
- **S3.** Files in the bucket are not copied. `backup.json` and the output name the bucket. The output has the version, the time and the schema too, so nobody has to open the file for them. Versioning or replication of the bucket is the right tool.
- **Library.** `filippo.io/age`, which adds one more module (`filippo.io/hpke`). Its own program opens the backup without Platypus. gzip and tar are in Go; zstd saved 7% and is not on every machine.

### A schedule, and the warning

The schedule belongs to cron or a systemd timer on the machine; the guide has one line for each. A backup that the server puts on its own disk is lost with that disk.

After a complete backup the command stores the time in the database. *Admin → Server status* shows it, and the status bar warns after 7 days (a setting, 0 switches it off). There is a metric too. Who makes snapshots of the volume instead switches the warning off.

### In the web UI

[#642](https://github.com/WangYihang/Platypus/issues/642): the same code, run in the background by the server.

- **Who:** a global admin with a browser session, and the password of the account again before making and before downloading, with a code of the [second factor](second-factor.md) if there is one. It is no permission that a role can get.
- **One file** at a time in `.backup-web` in the data directory, mode 0600, for 24 hours. No backup contains that folder. At least 64 MB of the disk stay free for the server. What a stopped server left half done is deleted when it starts.
- **The password** of the file is only in the memory of the job: not in its state on disk, the log or the activity log. So a job cannot go on after a restart; the page says so.
- **Download:** the browser must save gigabytes and go on after a break, so it needs an address without a header. The address has a random key that stands for the session: it ends with the session or the role, also in the middle, and five minutes after its last use. The activity log has the link, and the address of its first download and of each one from another address.
- **Only a complete download** counts as the last backup, for a file on the server's own disk is none.

## Restore

```bash
docker compose stop platypus-server
docker compose run --rm -T --no-deps -e PLATYPUS_BACKUP_PASSWORD platypus-server restore < platypus.tar.gz.age
docker compose up -d --wait
```

It unpacks next to the data, checks everything, and only then moves it into place.

| Situation | What happens |
|---|---|
| Empty data directory | Restores |
| There is a database already | Refuses. With `--replace` the old data goes to `before-restore-<time>/` in the data directory; you delete it |
| The server still runs | Refuses. With SQLite, switching the journal mode fails while another process has the database open (tried) |
| Backup of an older version | Restores; the server migrates it when it starts |
| Backup with a newer schema than this version knows | Refuses and names the version to use |
| A checksum is wrong, or the end is missing | Refuses, changes nothing |
| The KEK of this server is not that of the backup | Refuses, and shows how to get the right one |

It ends all sessions, web UI and CLI: one that ended since the backup would be valid again. Tokens stay, as scripts need them.

A container cannot write its own secret. So `platypus-server restore --print-kek < platypus.tar.gz.age` prints the KEK, for `secrets/ca.kek` or a Kubernetes secret. Where the server makes its own KEK (`quick/compose.yaml`), `restore` writes it. `backup.json` holds a value derived from the KEK, which tells nothing about it, to compare the two.

### At the first setup

[#643](https://github.com/WangYihang/Platypus/issues/643): the same code, in the web UI of a server without accounts.

- **Who:** whoever has the bootstrap secret. The server checks it before it takes a byte, and gives a key for this one upload. It counts the accounts again before it moves anything. Wrong secrets and keys get one row for each address and action in ten minutes in the activity log, and after 60 the answer is to wait, ten seconds for each one more; the right secret, 256 random bits, never waits.
- **The upload** comes in parts of 8 MiB, so that time limits and proxies do not matter and a broken connection goes on where it was. It lies in `.backup-restore`, mode 0600, and ends an hour after the last part. A new upload replaces the old one.
- **A hostile file:** limits for the work of the password, the size of the manifest, and the bytes on the disk, where each file counts at least 4 KiB. The unpacked database is opened and migrated as a trial, for an hour at most, before the page says that it is good.
- **Starting again:** the server closes the database, moves the data and runs its own program again in the same process, so that Docker, systemd and a terminal need nothing. If the restore fails, it moves the old data back and starts with that.

**Several replicas** have PostgreSQL and S3. Scale to 0, `pg_restore`, put the KEK back, scale up. `restore` is not needed there, and the guide says so.

## Upgrade

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/upgrade.sh | sh -s -- [--dry-run] [version]
```

| Where it could live | For | Against |
|---|---|---|
| **A script on the machine** | Nothing to install; Docker and systemd are commands anyway; as `install.sh` | Shell is harder to test |
| `platypus-cli` | Go, tests | One more program to install, and to upgrade before the upgrade |
| `platypus-server` | Is there with systemd | Inside the container it cannot replace itself without the Docker socket |

We take the script and keep it thin. What needs thought is a Go command of the **running** server, `platypus-server upgrade-check <version>`, which only reads. It has the release key and the release client already, so the script needs no OpenSSL for the image.

**Check of the image.** Today nothing signs the images, and the binary in the image is not the one in `checksums.txt` (compared). The moved rc.1 tag shows that this matters. So `release.sh` writes and signs one more file, `release.json`: the version, the digest of each image, the schema, the oldest schema that can go back, and `secure_from` (see the notice). The script writes tag **and** digest into `.env`. Going back uses the digest of the image that ran before, never its tag.

**Steps.** Everything up to 3 changes nothing, and `--dry-run` ends there.

1. Find `docker-compose.yml` or `compose.yaml` here, or the systemd service. Otherwise stop.
2. `upgrade-check`: signature, free space, both versions, how many migrations wait, whether going back would need the backup, and whether agents in `/data/releases` win over those of the image.
3. Say what will happen: the versions, the size and place of the backup, how long the server is away, the link to "Before you upgrade" of the release, whether going back loses data. Then ask, on the terminal. `--yes` is for people who have read `--dry-run`.
4. Pull by digest while the old server runs.
5. Back up with `--no-encryption`, since the KEK does not move. No password is needed.
6. Change the version, `docker compose up -d --wait`, until it is healthy.
7. Compare the link key, which is in the database and which agents know the server by, with the one from before: with an empty database a server is healthy too. If it is another one, go back.
8. Say what is left to do: upgrade the agents.

**Going back**, when 6 or 7 fails:

1. Show the last lines of the log. Put the old version back and start it on the database as it is.
2. Only if it refuses because of a contract migration, restore the backup. What was written since the backup is lost; the script says from when.

One small loss remains: rows that the new version wrote in a new format in that short time stay unreadable for the old one ([new on-disk formats](../upgrading.md#new-on-disk-formats)). They are snapshots that the agents send again.

- **PostgreSQL.** The script cannot restore it. It asks for a dump of your own, and never restores: if the old version refuses, it stops and says so.
- **Long migrations.** `--wait` follows `start_period`, 30 minutes. The script does not stop a server that still migrates.
- **Agents of a `main` build.** A tree in `/data/releases` whose version is not a release always wins, without a line in the log (tried with `main-9daf17f9`). `upgrade-check` names it and the command that deletes it. The script does not delete it.
- **Compose files.** The script changes `.env` only. `quick/compose.yaml` has a fixed version today and gets `${PLATYPUS_VERSION:-…}`. For an older copy, `docker compose config --images` still shows the old version, and the script stops with the line to change. A checkout is not touched; the guide says when to fetch the new Compose file too.
- **systemd.** Same steps: the running server downloads the new program and checks it (`upgrade-check --save`), so OpenSSL is not needed; the old one is kept beside it, `systemctl restart`, wait for `/readyz`.
- **Kubernetes** stays with Helm. **From v2.0.0** the first upgrade is by hand, as the old server lacks the commands.

## Notice of a new version

| | GitHub's API | A file on our website |
|---|---|---|
| Address | Stays, also when the repository is renamed | `workers.dev` for now; an installed server keeps the old one for ever |
| Truth | The release itself | A second place to publish |
| Limit | 60 requests an hour for each address; we need 1 or 2 a day | None |
| Reached from China | Often | `workers.dev` often not (known, not measured) |

**GitHub.** The server already gets agents and geo data there, and `install.sh` uses the same address: `api.github.com/repos/WangYihang/Platypus/releases?per_page=10`, 71 KB compressed. `releases/latest` does not work: today it says v1.5.0. If we want another address later, a new version brings it.

- **Asked** by the leader only, once in 24 hours. Time and answer are in the database, so that neither a restart nor a second replica asks again. A failure is one line at debug level; the next try is a day later.
- **Sent:** nothing about the server, not even its version; the program's name is `platypus-server`. GitHub sees the address it comes from, and the guide says so.
- **Which release:** the highest version, not the newest date. A release candidate hears of candidates and final versions, others only of final ones. A build of `main` is told nothing.
- **Security:** `secure_from` in the signed `release.json` is the oldest version without a known, fixed security problem. Who runs an older one sees "fixes security problems", also when the newest release itself fixes none. The maintainer sets it as a step of the release checklist.
- **Shown** to administrators: the version, a link to what is new, a link to the upgrade guide. It can be hidden for that version, for all administrators.
- **Off:** a switch in *Admin → Settings*. `--release-url off` switches it off as well.

## How others do it

- **GitLab** makes one tar and leaves the secrets file out; it restores only into the same version. We put the keys in, because a backup without them is found useless too late.
- **Gitea** wants to be stopped, has no restore command, and advises `pg_dump` beside its own dump.
- **Vaultwarden** uses `VACUUM INTO`, as we do. The rest is copied by hand.
- **Grafana** documents copying by hand. **Immich** runs a `pg_dump` that matches the server, for a database that it ships itself.
- **Upgrade:** Sentry and Discourse use a script on the machine. Coolify and Nextcloud AIO have a button and the Docker socket. We found none that goes back by itself.
- **Notice:** Gitea, Grafana and Uptime Kuma ask a file of their own, Portainer and Vaultwarden ask GitHub. Of those we looked at only GitLab marks security fixes.

## Order of work, and tests

1. `backup`, `restore`, the time of the last backup, guides in both languages.
2. `release.json` in `release.sh`, so that the release that brings the upgrade has it.
3. `upgrade-check` and `upgrade.sh`, Compose first, then systemd.
4. The notice.

Few and exact tests in Go: a backup taken during writes and restored; each refusal of the table; which release is shown to whom. One test in containers, as in the table above: a good upgrade, a version that does not start, one with a contract migration.

## Decided by the owner

1. **The whole backup is encrypted**, not only the keys: backups go to other places, and one password covers all.
2. **PostgreSQL stays with `pg_dump`.**
3. **The notice is on by default**, with a switch.
4. **The image tag `v2.0.0-rc.1`** was moved by hand and gets deleted. Nothing pushes there by itself.

## Before the merge

1. **After v2.0.0**, not before.
2. **Migration numbers.** `server_state` is 000121. The migration lint fails until 000113 and 000115 to 000120 are on `main`. If one of them is not needed after all, give this one the next free number.
3. **`scripts/secure-from`** says v2.0.0. Look at it before the first release that has a `release.json`; it must name v2.0.0-rc.3 or later.
4. **Changelog.** The entries stand under "Unreleased". A merge of `main` after a release can move them under that release without a conflict.
5. **The guides** say v2.1.0 for the first version that can be upgraded with the script. Change that if the release gets another number.
6. **Run `scripts/task check`** once more on the result.

**For the web UI (#642, #643)** also look at these:

- **The rule for the password** of a new backup is `backup.CheckNewPassword`, for the command and the page. Do not let a merge bring back a copy.
- **systemd.** The restore and the upgrade ran with systemd in a container only. The owner tries both on a real machine with the first test version of v2.1.0.

Not tried yet, so look at them with the first release: `release.sh` with real images for both processors and the upload of `release.json`; arm64; a real S3 bucket; several replicas; the look for the newest version from inside a container.

## Later

Not for v2.1.0:

- **Restore without the old key.** With systemd, Kubernetes and Compose from a checkout, a restore in the web UI needs the KEK of the backup put in place first. It could seal the data again with the key of the new server instead: the CA keys, link keys, project secrets, alert channels, bulk tasks and the secrets of the second factor. The price is small. File integrity and inventory changes start from a new baseline, and a broken disk is reported anew, without its "expected" mark, for its name is a digest made with the KEK.
