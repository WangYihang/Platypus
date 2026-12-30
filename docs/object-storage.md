# Object storage

The server keeps large files in its data directory: terminal recordings, agent
programs and plugins. With `--objects-backend s3` they go to an
S3-compatible bucket instead (AWS S3, MinIO, Cloudflare R2, Ceph RGW and others). You
need that to run several replicas of the server, so that they share the
files.

## Settings

Create the bucket first: the server never does. At the start it checks the bucket and
the credentials, and exits if they do not work. While it runs, `/readyz` checks them
too ([observability](observability.md#readyz)).

| Setting | Environment | Default | Meaning |
|---|---|---|---|
| `--objects-backend` | `PLATYPUS_OBJECTS_BACKEND` | `local` | `local` or `s3`. |
| `--objects-s3-endpoint` | `PLATYPUS_OBJECTS_S3_ENDPOINT` | AWS S3 | `https://host[:port]` or `http://host:port`, without a path. Only a host means https. |
| `--objects-s3-region` | `PLATYPUS_OBJECTS_S3_REGION` | | AWS needs it outside `us-east-1`; most others ignore it. |
| `--objects-s3-bucket` | `PLATYPUS_OBJECTS_S3_BUCKET` | | Required with `s3`. |
| `--objects-s3-prefix` | `PLATYPUS_OBJECTS_S3_PREFIX` | | A folder in the bucket, such as `platypus/prod`, to share a bucket. |
| `--objects-s3-path-style` | `PLATYPUS_OBJECTS_S3_PATH_STYLE` | `false` | Addresses like `endpoint/bucket/key`. MinIO and most services that you host yourself need it. |
| `--objects-s3-access-key-id` | `PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID` (`_FILE`) | | Set both keys or neither. |
| `--objects-s3-secret-access-key` | `PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY` (`_FILE`) | | Never logged. `_FILE` reads it from a file. |
| `--objects-presign-ttl` | `PLATYPUS_OBJECTS_PRESIGN_TTL` | `0s` | See [presigned downloads](#presigned-downloads). |

Without keys the server looks for credentials as AWS tools do:
`AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`, the shared credentials file, then the role
of the instance or pod (EC2, ECS, EKS IRSA).

The credentials need `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject` and
`s3:ListBucket`. The bucket needs no policy, versioning or CORS.

### Compose

Set the `PLATYPUS_OBJECTS_*` lines in `.env` (see `.env.example`). For the secret key,
better use a Compose secret and `PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY_FILE`, as for the
[other secrets](deploy-compose.md#configuration).

### Helm

```yaml
objectStorage:
  backend: s3
  s3:
    endpoint: http://minio.minio:9000
    bucket: platypus
    pathStyle: true
    existingSecret: platypus-s3   # keys access-key-id, secret-access-key
```

Without `existingSecret` the pod looks for credentials as above; for IRSA or EKS
Pod Identity, annotate the service account in `serviceAccount.annotations`. A complete
example is `ci/s3-values.yaml` in the chart.

## What is stored

The names are the same in the bucket and in the data directory:

| Prefix | What |
|---|---|
| `recordings/` | Recordings of terminals (asciicast v2, [packed](#packed-recordings)) and [desktops](remote-desktop.md#the-recording), with [what was typed](terminal.md#what-was-typed). Give access to the bucket to few. |
| `releases/` | Agent releases that you host yourself. You put them there. |
| `release-cache/` | Agent programs that the server downloaded. |
| `plugin-artifacts/` | Plugins from the marketplace. |
| `bulk-builds/` | Plugins of [tasks](hosts.md#tasks). |
| `bulk-files/` | Files that are [sent to many hosts](transfers.md#one-file-to-many-hosts), encrypted before they are stored. |

The server deletes recordings, when you delete them or their project or when
their time is over, `bulk-builds/` that no task needs any more, and `bulk-files/` 7 days
after their task ended, or an hour after they came if no task took them. A server that was
stopped does it once it runs again. If you set lifecycle rules in the bucket, note that a
recording that they delete stays in the list. One rule is useful: a server that stops in the
middle of an upload to the bucket leaves parts there that only a rule for incomplete multipart
uploads removes.

The rest stays in the data directory of each replica: the SQLite database,
recordings of open terminals, and small caches. `cert.pem`, `key.pem`, `ca.kek` and
`bootstrap.secret` **must be the same on every replica**.

## Recordings

While a terminal is open, its recording is a file in `spool/recordings/` of the
data directory. It goes to the store when the terminal closes. That of a desktop is a
folder with parts of about 64 MB, and each goes there when it is complete. If that fails, the
server tries 4 more times within about 30 seconds, and again at its next start. Until
then a download answers `410 Gone`.

### Packed recordings

Soon after a terminal closed, the server packs its recording with zstd, which makes it about 5 to 9 times smaller:
`<id>.cast` becomes `<id>.cast.zst`. The plain file is deleted only after the packed one was read back and compared.
Playing and downloading give the same file as before. The *Recordings* page shows the size that is stored.

Recordings of versions before 2.13 are packed too, one after the other, from a minute after the start and then once a day.
That takes a fifth of one processor at most: about 30 seconds for 1 GB. Meanwhile there must be room for the packed
copy of one recording. If packing fails, the plain file stays and can be played; the server's log has `recording_pack_failed`
with the error, and it is tried again the next day.

Outside of Platypus, `zstd -d <id>.cast.zst` makes the plain file. A version before 2.13 cannot play a packed recording.

### Turning recording off and retention

*Admin → Server settings → Recordings*. Changes work at once:

| Setting | Default | Effect |
|---|---|---|
| `recordings.enabled` | on | When off, new terminals and desktops are not recorded. One that is being recorded goes on until it closes, and old recordings stay. |
| `recordings.retention_days` | 0 (for ever) | Deletes recordings that started more than this many days ago. |

**By default nothing is deleted**, so set a limit, such as 90 days, if space matters. Recordings can also contain
typed passwords. Before you save a shorter time, the page says how many recordings it deletes; nothing brings them back.
The server checks once an hour and writes what it deleted, or a failure, to the activity log as
`recording.retention_delete`. The *Recordings* page shows both settings.

### Presigned downloads

With `s3` and `--objects-presign-ttl` above 0 (at most 168h), the browser downloads a
recording [with input](terminal.md#what-was-typed) straight from the bucket, so it
must be able to reach the bucket. **Whoever has the address can download the recording
with all that was typed** until that time is over: keep it short. The normal
download always comes from the server, which leaves the input out.

The bucket sends a [packed](#packed-recordings) recording with `Content-Encoding: zstd`, and the browser saves the
plain file. A browser that does not unpack zstd gets it from the server instead: in the API, `download_url` answers 404
to a request whose `Accept-Encoding` has no `zstd`.

## Moving existing files to a bucket

1. While the server runs, copy the files:

   ```
   platypus-server objects migrate --to s3 \
     --data-dir /app/data \
     --objects-s3-bucket platypus --objects-s3-endpoint ... [--dry-run]
   ```

2. Stop the server and run the command again. It copies only what is new.
3. Set `--objects-backend s3` and start the server.
4. When everything works, delete `recordings`, `release-cache`, `plugin-artifacts`,
   `bulk-builds` and `bulk-files` from the data directory, and `releases` if you do not want it there.

With Compose, run it in the image of the server with the same volume and `.env`; with
Kubernetes, with `kubectl exec` in the pod.

The command reads every copy back and compares it (`--no-verify` skips that). It
stops at the first error or difference and can be run again. It deletes nothing.

## Metrics

See `platypus_objects_*` in [server metrics](observability.md#server-metrics).
