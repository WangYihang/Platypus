# 对象存储

服务端把大文件（终端录像、agent 程序、插件文件）放在对象存储里。默认就是数据目录本身（`--objects-backend local`），
目录结构和以前一样。使用 `--objects-backend s3` 时，这些文件放在兼容 S3 的存储桶里（AWS S3、MinIO、Cloudflare R2、Ceph RGW 等），
多个服务端副本就可以共用（[#424]，这是运行多个副本 [#425] 的其中一步）。

其他内容仍然放在每个副本自己的数据目录里，见[哪些内容留在本地](#哪些内容留在本地)。

[#424]: https://github.com/WangYihang/Platypus/issues/424
[#425]: https://github.com/WangYihang/Platypus/issues/425

## 设置

| 设置 | 环境变量 | 默认值 | 含义 |
|---|---|---|---|
| `--objects-backend` | `PLATYPUS_OBJECTS_BACKEND` | `local` | `local` 或 `s3`。 |
| `--objects-s3-endpoint` | `PLATYPUS_OBJECTS_S3_ENDPOINT` | AWS S3 | `https://host[:port]` 或 `http://host:port`（不带路径）。只写主机名时使用 https。 |
| `--objects-s3-region` | `PLATYPUS_OBJECTS_S3_REGION` | | AWS 在 `us-east-1` 以外的区域必须填写；大多数其他服务会忽略它。 |
| `--objects-s3-bucket` | `PLATYPUS_OBJECTS_S3_BUCKET` | | 使用 `s3` 时必须填写。它必须已经存在：服务端从不创建存储桶。 |
| `--objects-s3-prefix` | `PLATYPUS_OBJECTS_S3_PREFIX` | | 存储桶内的键前缀，例如 `platypus/prod`，用于多个部署共用一个存储桶。 |
| `--objects-s3-path-style` | `PLATYPUS_OBJECTS_S3_PATH_STYLE` | `false` | 使用路径形式的请求（`endpoint/bucket/key`）。MinIO 和大多数自己搭建的服务需要它。 |
| `--objects-s3-access-key-id` | `PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID`（`_FILE`） | | 固定的凭据。两个要么都设置，要么都不设置。 |
| `--objects-s3-secret-access-key` | `PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY`（`_FILE`） | | |
| `--objects-presign-ttl` | `PLATYPUS_OBJECTS_PRESIGN_TTL` | `0s` | 见[预签名下载](#预签名下载)。 |

没有设置固定的凭据时，服务端按 AWS 的标准顺序查找：`AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`、共享凭据文件，
然后是实例或 pod 的角色（EC2 instance profile、ECS task role、EKS IRSA）。secret key 从不写进日志；
用 `_FILE` 变量可以从文件读取它，例如 Compose 或 Kubernetes 的 secret。所有设置见[配置参考](configuration.md)。

服务端启动时会检查存储桶是否存在、凭据是否有效，不行就退出。运行期间，`/readyz` 里有一项 `objects` 检查
（对一个键执行 `HEAD`，结果会缓存，最多每 10 秒一次），见[可观测性](observability.md#readyz)。

需要的存储桶权限有 `s3:GetObject`、`s3:PutObject`、`s3:DeleteObject`、`s3:ListBucket`，以及启动检查用的存储桶 `HEAD`。
不需要设置存储桶策略、版本控制或 CORS。可以对下面这些前缀设置生命周期规则，但请注意[录像](#录像)里的说明。

### Compose

在 `.env` 里设置 `PLATYPUS_OBJECTS_*`（参考 `.env.example`）。secret key 最好用 Compose secret 加上
`PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY_FILE`，做法和[其他机密信息](deploy-compose.md#配置)一样。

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

没有设置 `existingSecret` 时，pod 按 AWS 的标准顺序查找凭据；使用 IRSA 或 EKS Pod Identity 时，
通过 `serviceAccount.annotations` 给 ServiceAccount 加注解。chart 里的 `ci/s3-values.yaml` 是一个完整的例子。

## 键的结构

两种存储方式使用相同的键。使用 `local` 时，键是 `--data-dir` 下的路径；使用 `s3` 时，键是
`--objects-s3-prefix` 后面的对象名。

| 前缀 | 内容 | 由谁写入 |
|---|---|---|
| `recordings/<id>.cast` | 终端录像（asciicast v2）。 | 服务端，在会话结束后。 |
| `releases/` | 自己发布的 agent 版本：`manifest/<channel>.json`（以及 `.sig`）和其中列出的程序文件。 | 运维人员。 |
| `release-cache/<version>/` | 从 `--release-url` 下载的 agent 程序和它们的签名清单，用 sha256 校验过。 | 服务端，在第一次用到时。 |
| `plugin-artifacts/<plugin>/<version>/<wasm sha256>/` | 插件市场里插件的文件（`manifest`、`plugin.wasm`、`signature`），安装或重装时不用再下载。 | 服务端，在安装时。 |
| `bulk-builds/<sha256>` | [批量安装或升级](hosts.md#批量任务)使用的插件文件，以内容命名，这样另一个副本可以接着执行，重试时发送的也是同一份。 | 服务端，在批量安装或升级时。 |

服务端不会改写已有的键而影响到其他副本：录像的 ID 是随机的，`release-cache` 和插件的键由版本和内容的哈希值组成，
每次读取缓存的程序或插件文件时都会核对 sha256（损坏或被改动的对象会重新下载并替换）。两个副本写同一个缓存键时，
写的内容也相同，所以不需要条件写入或锁。

使用本地存储时，先写到目标旁边的一个隐藏临时文件，再改名，所以读取时不会看到写了一半的对象。
在 S3 上，`PUT` 是原子的；大于 16 MiB 的对象用分段上传，边读边发。两种存储方式都不会把整个文件放进内存。

服务端只会删除两类内容：录像（通过“删除”操作，或者到了保留时间自动清理，见[关闭录像和保留时间](#关闭录像和保留时间)），
以及 `bulk-builds/` 下已经没有批量任务使用的插件文件（每小时清理一次，保存不到一小时的不会清理）。

## 录像

会话进行期间，录像写在这个终端所在的副本上，是一个暂存文件：`<data-dir>/spool/recordings/<id>.cast`。会话结束时，
服务端把它上传到 `recordings/<id>.cast`，然后才把录像标记为已完成，所以已完成的录像一般都在对象存储里。

如果上传失败，录像仍会标记为已完成，并在后台重试（再试 4 次，间隔依次是 2 秒、4 秒、8 秒、16 秒）。
因为崩溃或上传失败而留下的暂存文件，会在下次启动时上传。在那之前，下载会返回 `410 Gone`。
使用本地存储时，“上传”就是在本机从暂存目录复制到 `<data-dir>/recordings/`。

下载时边读边发，并支持 HTTP `Range` 请求，所以续传和播放器拖动进度时只会读取需要的部分。

在有对象存储之前录制的录像，数据库里记录的文件路径在 `<data-dir>/recordings/` 下。它们在对象存储里用的键也是这个，
所以只要运行 `objects migrate` 就能搬过去。

### 关闭录像和保留时间

有两个管理员设置控制录像（管理 → 设置 → 终端录像）。修改后不用重启，在所有副本上生效：

| 设置 | 默认值 | 作用 |
|---|---|---|
| `recordings.enabled` | 开启 | 关闭后，新的终端会话不再录像：没有暂存文件，没有录像文件，也没有数据库记录。终端本身不受影响。正在录像的会话会一直录到结束，已有的录像仍可以查看。 |
| `recordings.retention_days` | 0（永久保留） | 删除开始时间早于这么多天的、已经结束的录像（已完成或失败的）：先删除对象存储里的录像文件，再删除数据库记录。`0` 表示永久保留。 |

默认不会自动删除任何录像，新部署和升级来的部署都一样。要限制占用的空间，请设置 `recordings.retention_days`，
例如 90（已关闭的会话也保留这么久）。为 `0` 时，清理任务只读取这个设置，不做别的事。

清理任务每小时运行一次（第一次在启动后一分钟），和其他清理任务一样，只在主副本上运行。它不会删除正在录制的录像。
如果某个录像文件删除失败，它的数据库记录会保留，这次清理随即停止，下次再试。两步删除都可以重复执行，
所以和手动删除同时发生，或者中途更换主副本，都没有影响。

一次清理如果删除了录像或者失败，会在活动日志里写一条 `recording.retention_delete`（操作者是 `system:retention`），
其中有每个项目删除的录像数和字节数。“录像”页面会显示录像是否关闭，以及录像保留多久。

### 预签名下载

使用 `s3`，并且 `--objects-presign-ttl` 大于 0（最长 168h）时，网页界面通过
`GET /api/v1/projects/:pid/recordings/:id/download_url` 取得这个对象的预签名 URL
（在设定的时间内有效，带有 `Content-Disposition: attachment`），然后直接从存储桶下载，数据不经过服务端。
浏览器必须能访问存储桶的地址。没有开启预签名时，这个接口返回 404，网页界面改为通过服务端下载。
在过期之前，拿到 URL 的人都能下载这个录像，所以请把有效期设短一些。

## 把已有的文件搬到存储桶

```
platypus-server objects migrate --to s3 \
  --data-dir /app/data \
  --objects-s3-bucket platypus --objects-s3-endpoint ... [--dry-run]
```

这条命令把 `--data-dir` 里上述前缀下的所有对象复制到存储桶，再逐个读回来，与本地文件比对 sha256
（使用 `--no-verify` 时不读回，只相信与对象一起保存的 sha256）。如果存储桶里已经有大小和 sha256 都相同的对象，就会跳过。
所以这条命令可以重复运行：中断后重新运行即可；也可以先在服务端运行时执行一次，停止服务端后再执行一次。
它每处理一个对象打印一行，最后打印汇总；遇到第一个不一致或错误时，以非 0 的退出码退出。本地文件不会删除。

切换一个正在使用的部署：

1. 在服务端运行时执行 `objects migrate`。
2. 停止服务端，再执行一次 `objects migrate`（只会复制有变化的内容），设置 `--objects-backend s3`，然后启动。
3. 确认正常以后，删除 `<data-dir>/recordings`、`release-cache`、`plugin-artifacts` 和 `bulk-builds`
   （`releases/` 只有还想在本地使用时才保留）。

使用 Compose 时，用服务端的镜像运行这条命令，卷和 `.env` 要相同；使用 Kubernetes 时，用 `kubectl exec` 在 pod 里执行一次。

## 哪些内容留在本地

| `--data-dir` 下的路径 | 为什么不放在对象存储里 |
|---|---|
| `platypus.db`（以及 WAL） | 数据库。多副本由数据库自己解决，不靠对象存储（[#423]）。 |
| `cert.pem`、`key.pem`、`ca.kek`、`bootstrap.secret` | 机密信息和配置，文件很小，启动时读取。所有副本要使用相同的文件。 |
| `spool/recordings/` | 正在录制的录像，见[录像](#录像)。 |
| `geo/` | ip2region 数据库要从本地文件做内存映射。每个副本从 `--release-url` 下载并缓存自己的一份。 |
| `system-plugins/`、`plugin-marketplace/` | 可选，开发时用来替换程序内置的系统插件和插件市场的索引。 |

浏览器和 agent 之间传输文件（上传和下载）时，服务端边收边转发，不会先存下来，所以不需要存储空间。

[#423]: https://github.com/WangYihang/Platypus/issues/423

## 指标和链路追踪

| 指标 | 类型 | 标签 |
|---|---|---|
| `platypus_objects_operations_total` | counter | `backend` = `local`、`s3`；`op` = `put`、`get`、`stat`、`delete`、`list`；`result` = `ok`、`not_found`、`error` |
| `platypus_objects_operation_duration_seconds` | histogram | `backend`、`op`。`get` 的耗时一直算到内容读完并关闭。 |
| `platypus_objects_bytes_total` | counter | `backend`、`op` = `put`、`get`：传输的内容字节数 |

链路里的每次操作都会产生一个 `objects.<op>` span，带有 `objects.backend`、`objects.key`、`objects.bytes` 或
`objects.size`；读取一部分内容时，还有 `objects.range_offset` 和 `objects.range_length`。对象的内容和凭据从不记录。

## 测试

`go test ./internal/objstore/...` 用同一套测试检查本地存储；如果 Docker 可用，还会检查一个用完就删的 MinIO 容器
（`pgsty/minio`，一个仍在维护的 MinIO 构建，版本固定在 `internal/objstore/objstoretest/minio.go` 里，
可以用 `PLATYPUS_TEST_MINIO_IMAGE` 换掉）。如果想用已有的服务，请设置
`PLATYPUS_TEST_S3_URL=http://key:secret@host:9000/bucket`（每个测试使用自己的随机前缀）。
**两者都没有时，S3 的测试会失败**，并提示有哪些解决办法。其中包括多副本和滚动升级的测试，它们不能因为跳过而算作通过。
在没有 Docker 的机器上，`PLATYPUS_SKIP_S3=1` 会跳过这些测试，并显示醒目的警告（`task test` 和 `task check` 也会显示）；
如果你的改动涉及对象存储或多副本，请不要使用它。`scripts/task test -- s3` 只运行 S3 的测试。
新的 MinIO 刚启动时会回复 "Server not initialized yet"，测试程序会重试创建存储桶，最多 60 秒。
测试里还有一项是边读边写地传输 128 MiB 再读回；如果内存堆的增长超过限定的大小，测试就会失败。
