# 对象存储

服务端将大文件保存在数据目录中：终端录像、agent 程序和插件。使用 `--objects-backend s3` 时，大文件改为保存在兼容 S3 的存储桶中
（AWS S3、MinIO、Cloudflare R2、Ceph RGW 等）。运行服务端的多个副本时必须采用这种方式，以便各副本共用这些文件。

## 设置

请先创建存储桶，服务端不会自动创建。启动时，服务端会检查存储桶和凭据，无法使用时会退出。运行期间，`/readyz` 也会检查
（见[可观测性](observability.md#readyz)）。

| 设置 | 环境变量 | 默认值 | 含义 |
|---|---|---|---|
| `--objects-backend` | `PLATYPUS_OBJECTS_BACKEND` | `local` | `local` 或 `s3`。 |
| `--objects-s3-endpoint` | `PLATYPUS_OBJECTS_S3_ENDPOINT` | AWS S3 | `https://host[:port]` 或 `http://host:port`，不带路径。只写主机名时使用 https。 |
| `--objects-s3-region` | `PLATYPUS_OBJECTS_S3_REGION` | | AWS 在 `us-east-1` 以外的区域必须填写；大多数其他服务会忽略它。 |
| `--objects-s3-bucket` | `PLATYPUS_OBJECTS_S3_BUCKET` | | 使用 `s3` 时必须填写。 |
| `--objects-s3-prefix` | `PLATYPUS_OBJECTS_S3_PREFIX` | | 存储桶中的文件夹，例如 `platypus/prod`，用于与其他用途共用一个存储桶。 |
| `--objects-s3-path-style` | `PLATYPUS_OBJECTS_S3_PATH_STYLE` | `false` | 使用 `endpoint/bucket/key` 形式的地址。MinIO 和大多数自建服务需要它。 |
| `--objects-s3-access-key-id` | `PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID`（`_FILE`） | | 两个密钥要么都设置，要么都不设置。 |
| `--objects-s3-secret-access-key` | `PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY`（`_FILE`） | | 从不写进日志。`_FILE` 从文件读取它。 |
| `--objects-presign-ttl` | `PLATYPUS_OBJECTS_PRESIGN_TTL` | `0s` | 见[预签名下载](#预签名下载)。 |

没有设置密钥时，服务端按 AWS 工具的顺序查找凭据：`AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`、共享凭据文件，
然后是实例或 pod 的角色（EC2、ECS、EKS IRSA）。

凭据需要的权限是 `s3:GetObject`、`s3:PutObject`、`s3:DeleteObject` 和 `s3:ListBucket`。存储桶不需要设置策略、版本控制或 CORS。

### Compose

在 `.env` 中设置 `PLATYPUS_OBJECTS_*`（参考 `.env.example`）。secret key 最好用 Compose secret 加上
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

没有设置 `existingSecret` 时，pod 按上面的顺序查找凭据；使用 IRSA 或 EKS Pod Identity 时，在
`serviceAccount.annotations` 中给 ServiceAccount 加注解。完整的例子见 chart 中的 `ci/s3-values.yaml`。

## 存储的内容

在存储桶和数据目录中，名称相同：

| 前缀 | 内容 |
|---|---|
| `recordings/` | 终端（asciicast v2）和[远程桌面](remote-desktop.md#录像)的录像，包含[输入的内容](terminal.md#输入的内容)。请仅向少数人授予存储桶的访问权限。 |
| `releases/` | 你自己发布的 agent 版本，需自行上传。 |
| `release-cache/` | 服务端下载的 agent 程序。 |
| `plugin-artifacts/` | 来自插件市场的插件。 |
| `bulk-builds/` | [批量任务](hosts.md#批量任务)用的插件。 |
| `bulk-files/` | [发送到多台主机](transfers.md#向多台主机发送同一个文件)的文件，存储前已加密。 |

服务端会删除录像（你删除录像或它所在的项目时，或者到了保留时间），已经没有任务使用的 `bulk-builds/`，
以及 `bulk-files/`（任务结束 7 天后；没有任务使用的，1 小时后）。服务端停机期间到期的内容，会在它重新运行后删除。
如果你在存储桶中设置了生命周期规则，请注意：被规则删除的录像仍会留在列表中。建议设置一条清理未完成分段上传的规则：
服务端在向存储桶上传的中途停止时，已上传的分段会留下，只有这条规则能清理。

其他内容留在每个副本的数据目录中：SQLite 数据库、还没关闭的终端的录像，以及小的缓存。`cert.pem`、`key.pem`、`ca.kek` 和
`bootstrap.secret` **在所有副本上必须相同**。

## 录像

终端打开期间，它的录像是数据目录的 `spool/recordings/` 中的一个文件。终端关闭时，录像存入对象存储。
远程桌面的录像是一个文件夹，每约 64 MB 分为一部分，写完一部分就存入一部分。如果失败，
服务端会在大约 30 秒内重试 4 次，下次启动时会再次重试。在那之前，下载会返回 `410 Gone`。

### 关闭录制和保留时间

在 *管理 → 服务端设置 → 录像* 中设置，修改后立刻生效：

| 设置 | 默认值 | 作用 |
|---|---|---|
| `recordings.enabled` | 开启 | 关闭后，新的终端和远程桌面不再录制。正在录制的终端会录制到关闭为止，旧的录像仍然保留。 |
| `recordings.retention_days` | 0（永久保留） | 删除开始时间早于这么多天的录像。 |

**默认不删除任何录像**，所以如果空间有限，请设置一个期限，例如 90 天。服务端每小时检查一次，并把删除的内容或失败的情况写进活动日志，
名称是 `recording.retention_delete`。*录像*页面会显示这两个设置。

### 预签名下载

使用 `s3`，并且 `--objects-presign-ttl` 大于 0（最长 168h）时，浏览器直接从存储桶下载[含输入内容](terminal.md#输入的内容)的录像，
所以它必须能访问存储桶。在过期之前，**拿到这个地址的人都能下载录像和所有输入过的内容**，所以请把时间设短。
普通下载总是经过服务端，由服务端去掉输入的内容。

## 将已有文件迁移到存储桶

1. 在服务端运行时复制文件：

   ```
   platypus-server objects migrate --to s3 \
     --data-dir /app/data \
     --objects-s3-bucket platypus --objects-s3-endpoint ... [--dry-run]
   ```

2. 停止服务端，再运行一次这条命令。它只复制新的内容。
3. 设置 `--objects-backend s3`，然后启动服务端。
4. 确认一切正常以后，从数据目录中删除 `recordings`、`release-cache`、`plugin-artifacts`、`bulk-builds` 和 `bulk-files`；
   如果不想在那里保留 `releases`，也把它删除。

使用 Compose 时，在服务端的镜像中运行，卷和 `.env` 要相同；使用 Kubernetes 时，用 `kubectl exec` 在 pod 中运行。

这条命令会把每个副本读回来比对（`--no-verify` 跳过比对）。遇到第一个错误或差异就停止，可以重新运行。它不删除任何文件。

## 指标

见[服务端指标](observability.md#服务端指标)中的 `platypus_objects_*`。
