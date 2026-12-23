# Object storage

The server keeps its large files (terminal recordings, agent binaries,
plugin artefacts) in an object store. By default that store is the
data dir itself (`--objects-backend local`), with the same layout as
before. With `--objects-backend s3` they live in an S3-compatible
bucket (AWS S3, MinIO, Cloudflare R2, Ceph RGW, ...), so several server
replicas can share them ([#424], a step towards running more than one
replica, [#425]).

Everything else stays on the data dir of each replica; see
[What stays local](#what-stays-local).

[#424]: https://github.com/WangYihang/Platypus/issues/424
[#425]: https://github.com/WangYihang/Platypus/issues/425

## Settings

| Setting | Environment | Default | Meaning |
|---|---|---|---|
| `--objects-backend` | `PLATYPUS_OBJECTS_BACKEND` | `local` | `local` or `s3`. |
| `--objects-s3-endpoint` | `PLATYPUS_OBJECTS_S3_ENDPOINT` | AWS S3 | `https://host[:port]` or `http://host:port` (no path). A bare host means https. |
| `--objects-s3-region` | `PLATYPUS_OBJECTS_S3_REGION` | | Required by AWS outside `us-east-1`; most other services ignore it. |
| `--objects-s3-bucket` | `PLATYPUS_OBJECTS_S3_BUCKET` | | Required with `s3`. It must exist: the server never creates buckets. |
| `--objects-s3-prefix` | `PLATYPUS_OBJECTS_S3_PREFIX` | | Key prefix inside the bucket, e.g. `platypus/prod`, to share a bucket. |
| `--objects-s3-path-style` | `PLATYPUS_OBJECTS_S3_PATH_STYLE` | `false` | Path-style requests (`endpoint/bucket/key`). MinIO and most self-hosted services need it. |
| `--objects-s3-access-key-id` | `PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID` (`_FILE`) | | Static credentials. Set both or neither. |
| `--objects-s3-secret-access-key` | `PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY` (`_FILE`) | | |
| `--objects-presign-ttl` | `PLATYPUS_OBJECTS_PRESIGN_TTL` | `0s` | See [Presigned downloads](#presigned-downloads). |

Without static credentials the server uses the AWS credential chain:
`AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`, the shared credentials
file, then the instance or pod role (EC2 instance profile, ECS task
role, EKS IRSA). The secret is never logged, and the `_FILE` variants
read it from a file such as a Compose or Kubernetes secret. All
settings are in the [configuration reference](configuration.md).

At startup the server checks that the bucket exists and the
credentials work, and exits if not. While it runs, `/readyz` has an
`objects` check (a cached `HEAD` of one key, every 10 s at most); see
[observability](observability.md#readyz).

The bucket needs `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject`,
`s3:ListBucket` and (for the startup check) bucket `HEAD`. No bucket
policy, versioning or CORS is required. Lifecycle rules on the
prefixes below are fine, with the note under [Recordings](#recordings).

### Compose

Set the `PLATYPUS_OBJECTS_*` lines in `.env` (see `.env.example`).
For the secret key, prefer a Compose secret and
`PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY_FILE`, as for the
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

Without `existingSecret` the pod uses the AWS credential chain; for
IRSA or EKS Pod Identity, annotate the service account through
`serviceAccount.annotations`. `ci/s3-values.yaml` in the chart is a
complete example.

## Key layout

The same keys are used by both backends. With `local` a key is a path
under `--data-dir`; with `s3` it is an object name after
`--objects-s3-prefix`.

| Prefix | What | Written by |
|---|---|---|
| `recordings/<id>.cast` | Terminal recordings (asciicast v2). | The server, once a session ends. |
| `releases/` | Self-hosted agent releases: `manifest/<channel>.json` (+ `.sig`) and the binaries they name. | The operator. |
| `release-cache/<version>/` | Agent binaries downloaded from `--release-url` and their signed manifest, verified by sha256. | The server, on first use. |
| `plugin-artifacts/<plugin>/<version>/<wasm sha256>/` | Marketplace plugin artefacts (`manifest`, `plugin.wasm`, `signature`), so an install or reinstall does not fetch them again. | The server, on install. |
| `bulk-builds/<sha256>` | The plugin build of a [bulk install or upgrade](hosts.md#bulk-tasks), named by its content, so that another replica can go on with it and a retry sends the same bytes. | The server, on a bulk install or upgrade. |

Keys are never rewritten in place by the server in a way that matters
to another replica: recording ids are random, release-cache and plugin
keys are named by version and content hash, and every read of a cached
binary or artefact is checked against its sha256 (a corrupt or
tampered object is fetched again and replaced). Two replicas writing
the same cache key write the same bytes, so no conditional writes or
locks are needed. On the local backend each write goes to a hidden
temporary file next to the target and is renamed into place, so a
reader never sees a partial object; on S3 a `PUT` is atomic, and
objects of more than 16 MiB are sent as a multipart upload, streamed
in parts (no whole-file buffering on either backend).

The server only ever deletes recordings (the recording's Delete
action, and the retention sweep, see
[Turning recording off and retention](#turning-recording-off-and-retention))
and the builds under `bulk-builds/` that no bulk task refers to any more
(an hourly sweep that spares builds stored less than an hour ago).

## Recordings

While a session runs, its recording is written to a spool file on the
replica that owns the terminal, `<data-dir>/spool/recordings/<id>.cast`.
When the session ends the server uploads it to `recordings/<id>.cast`
and only then marks the recording finished, so a finished recording
is normally in the store. If the upload fails, the recording is marked
finished anyway and the upload is retried in the background (4 more
times, waiting 2 s, 4 s, 8 s, 16 s); spool files left behind by a
crash or a failed upload are uploaded at the next start. Until then
the download answers `410 Gone`. On the local backend the upload is a
local copy from the spool to `<data-dir>/recordings/`.

Downloads stream the object and support HTTP `Range` requests, so
resumed downloads and players that seek fetch only the bytes they
need.

Recordings made before this change are rows whose file path is under
`<data-dir>/recordings/`; they are found under the same key in the
store, so `objects migrate` is all that is needed to move them.

### Turning recording off and retention

Two admin settings (Admin → Settings → Terminal recordings) control
recording. Both apply without a restart, on every replica:

| Setting | Default | Effect |
|---|---|---|
| `recordings.enabled` | on | When off, new terminal sessions are not recorded: no spool file, no cast, no row. The shells themselves work as before. A session already being recorded keeps recording until it ends, and existing recordings stay viewable. |
| `recordings.retention_days` | 0 (keep forever) | Finished recordings (completed or failed) that started more than this many days ago are deleted: the cast from the store, then the row. `0` keeps them forever. |

Retention is opt-in: by default, on new and upgraded deployments
alike, no recording is ever deleted automatically. To bound storage,
set `recordings.retention_days`, for example to 90 (the window closed
sessions are kept for). With it at `0` the sweep reads the setting and
does nothing else.

The retention sweep runs hourly (the first a minute after start) on
the cluster leader only, like the other retention jobs. It never
deletes a recording still in progress. If deleting a cast fails, its
row is kept and the sweep stops; the next sweep retries. Both deletes
are idempotent, so a sweep that overlaps a manual delete, or a
leadership change, is harmless. A sweep that deleted anything, or
failed, writes one activity row, `recording.retention_delete` (actor
`system:retention`), with the number of recordings and bytes deleted
per project in its meta. The Recordings page shows when recording is
off and how long recordings are kept.

### Presigned downloads

With the `s3` backend and `--objects-presign-ttl` above 0 (at most
168h), the Web UI asks
`GET /api/v1/projects/:pid/recordings/:id/download_url` for a
presigned URL of the object (valid that long, with
`Content-Disposition: attachment`) and downloads straight from the
bucket, so the bytes do not pass through the server. The browser must
be able to reach the bucket endpoint. The endpoint answers 404 when
presigning is off, and the UI falls back to the streamed download.
Anyone holding the URL can fetch the recording until it expires; keep
the TTL short.

## Moving existing files to a bucket

```
platypus-server objects migrate --to s3 \
  --data-dir /app/data \
  --objects-s3-bucket platypus --objects-s3-endpoint ... [--dry-run]
```

copies every object under the prefixes above from `--data-dir` to the
bucket, then reads each copy back and compares its sha256 with the
local file (`--no-verify` trusts the sha256 stored with the object
instead of reading it back). Objects already in the bucket with the
same size and sha256 are skipped, so the command is
idempotent: an interrupted run can be repeated, and it can be run
while the server is up, once more after it is stopped. It prints one
line per object and a summary, and exits non-zero on the first
mismatch or error. Local files are not removed.

To switch a running installation:

1. Run `objects migrate` while the server runs.
2. Stop the server, run `objects migrate` again (it copies only what
   changed), set `--objects-backend s3` and start it.
3. Once it works, remove `<data-dir>/recordings`, `release-cache`,
   `plugin-artifacts` and `bulk-builds` (keep `releases/` only if you still want it
   locally).

With Compose, run the command in the server image with the same
volume and `.env`; with Kubernetes, as a one-off `kubectl exec` into
the pod.

## What stays local

| Path under `--data-dir` | Why it is not an object |
|---|---|
| `platypus.db` (+ WAL) | The database; replicated by the database, not the object store ([#423]). |
| `cert.pem`, `key.pem`, `ca.kek`, `bootstrap.secret` | Secrets and configuration, small, read at startup. Give every replica the same ones. |
| `spool/recordings/` | Recordings being written; see [Recordings](#recordings). |
| `geo/` | The ip2region database is memory-mapped from a local file. Each replica downloads and caches its own copy from `--release-url`. |
| `system-plugins/`, `plugin-marketplace/` | Optional development overrides of the system plugins embedded in the binary and of the marketplace index. |

File transfers between the browser and an agent (uploads and
downloads) are streamed through the server without staging, so they
need no storage.

[#423]: https://github.com/WangYihang/Platypus/issues/423

## Metrics and tracing

| Metric | Type | Labels |
|---|---|---|
| `platypus_objects_operations_total` | counter | `backend` = `local`, `s3`; `op` = `put`, `get`, `stat`, `delete`, `list`; `result` = `ok`, `not_found`, `error` |
| `platypus_objects_operation_duration_seconds` | histogram | `backend`, `op`. A `get` lasts until its body is closed. |
| `platypus_objects_bytes_total` | counter | `backend`, `op` = `put`, `get`: payload bytes moved |

Every operation inside a trace makes an `objects.<op>` span with
`objects.backend`, `objects.key`, `objects.bytes` or `objects.size` and,
for ranged reads, `objects.range_offset` and `objects.range_length`.
Object contents and credentials are never recorded.

## Testing

`go test ./internal/objstore/...` runs one contract suite on the local
backend and, when Docker works, on a throw-away MinIO container
(`pgsty/minio`, a maintained build of MinIO, pinned in
`internal/objstore/objstoretest/minio.go`; override with
`PLATYPUS_TEST_MINIO_IMAGE`). To use an existing service instead, set
`PLATYPUS_TEST_S3_URL=http://key:secret@host:9000/bucket` (each test
uses its own random prefix). **Without either, the S3 tests fail**, with a
message naming the ways out; they include the multi-replica and
rolling-upgrade tests, which must not pass by skipping. On a machine
without Docker, `PLATYPUS_SKIP_S3=1` skips them with a loud warning (also
printed by `task test` and `task check`); don't use it for a change to
object storage or the cluster. `scripts/task test -- s3` runs only the S3
tests. The harness retries bucket creation for up to 60 s while a fresh
MinIO still answers "Server not initialized yet". The suite includes a 128 MiB streaming
round trip that fails if the heap grows by more than a bounded amount.
