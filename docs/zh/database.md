# 数据库

服务端的所有状态都保存在一个 SQL 数据库中：

| 数据库 | 适用场景 | 选用方法 |
|---|---|---|
| **SQLite**（默认） | 单个服务端。数据保存在一个文件中，无需运行其他程序。 | `--database-url` 留空，文件是 `<data-dir>/platypus.db`。如需保存在其他位置，请使用 `sqlite:/path/to.db` 或 `file:…`。 |
| **PostgreSQL** | 运行多个副本（`--cluster`），或已在使用 PostgreSQL。 | 把 `--database-url` 设为 `postgres://user:pass@host:5432/dbname?sslmode=require`。 |

环境变量是 `PLATYPUS_DATABASE_URL`，配置文件的键是 `database-url`。URL 中有密码，所以在容器中请把它放进文件，
再设置 `PLATYPUS_DATABASE_URL_FILE`（`--database-url-file`）。服务端从不把 URL 写进日志。

## SQLite

只有运行服务端的用户能读写这些文件（`platypus.db`、`-wal`、`-shm`），所以备份要用这个用户或 root 运行。
每次启动时，如果文件属于该用户，服务端会移除其他用户的访问权限；如果文件不属于该用户，或所有用户均可打开数据目录，服务端会发出警告。
在 Windows 上不检查这些。

### SQLite 文件的大小

删除旧数据以后，文件不会变小。新数据会优先使用文件中的空闲空间，因此通常无需处理。

如需释放磁盘空间，请先[备份](backup.md)，停止服务端，再以运行服务端的用户运行：

```sh
sqlite3 /var/lib/platypus/platypus.db 'VACUUM;'
```

该命令会重写整个数据库，需要的空闲空间最多是剩余数据的两倍：一份在临时文件目录中，一份在数据库旁边。
在一次测试中，包含 0.5 GB 空闲空间的 1.3 GB 文件在 4 秒内缩小到 0.7 GB。

### 服务端磁盘已满时

服务端会提前提醒：所写入磁盘的剩余空间不足十分之一时提醒一次（该阈值最低 1 GB、最高 10 GB，容量很小的磁盘阈值更低），低于 200 MB 时再次提醒。管理员可以在状态栏看到提醒，在[*管理 → 服务端状态*](observability.md#网页界面中的服务端状态)中看到哪些内容占用了空间。新建的[全服务端渠道](alerts.md#其他事件)默认也会收到消息，可以关闭 `server.disk_low`。

磁盘写满后，网页界面的每个页面都会显示一条提示，管理员还能看到剩余空间。日志中有一行 `database.cannot_save`，`/readyz` 的状态是 [`degraded`](observability.md#健康检查)，但仍返回 `200`，以免服务端被重启。

- **继续工作**：agent 保持连接，主机仍显示在线。终端、命令和下载可以使用。
- **等待写入**：活动日志的记录暂存在内存中，最多 4096 条，有空间后写入。在此之前不要重启服务端，否则这些记录会丢失；每一条丢失的记录都会写进日志。
- **不能使用**：登录、更改任何内容、上传文件、制作备份。终端可以打开，但没有录像。这段时间的用量记录会缺失。
- 不会因为服务端无法写入而发送主机离线的消息。

腾出空间后，服务端会在半分钟内自动恢复。可以在服务端的命令行中安全删除的内容：

- 与 Platypus 无关的内容，例如旧的容器镜像（`docker image prune`）和日志。
- 数据目录中的旧备份，先复制到别处再删除。

**不要删除或清空 `platypus.db` 和 `platypus.db-wal`**：它们就是数据库，后者包含最新的更改。也不要手动删除录像文件：仍处于登录状态的管理员可以在网页界面中逐个删除录像，磁盘已满时也可以。

磁盘已满时启动服务端，可能会失败并提示 `the disk of the database is full`。腾出空间后重新启动即可。

使用 PostgreSQL 时，如果它自己的磁盘已满，或者处于只读状态（例如故障切换期间），情况相同。

## PostgreSQL

使用 Compose 时，[`.env` 中的一行](deploy-compose.md#postgresql)就能在服务端旁边运行 PostgreSQL。也可以使用托管的数据库、由 Kubernetes operator 运行的数据库（例如
[CloudNativePG](https://cloudnative-pg.io/) 或 [Zalando postgres-operator](https://github.com/zalando/postgres-operator)），
或自行管理的数据库。使用后几种时，为服务端设置 URL：在 Compose 中设置 `PLATYPUS_DATABASE_URL`；在 Helm chart 中设置
`secrets.databaseUrl`，或者在 `secrets.existingSecret` 中放一个 `database-url` 键。

- **版本**：13 或更新；用 17 测试过。
- **权限**：数据库用户要能在自己的 schema 中创建表、函数和触发器，并能创建 `unaccent` 扩展。数据库的所有者具有这些权限。
  首次启动时会创建所有内容，其中包括 `pg_trgm` 扩展，它能加快命令历史的搜索。如果没有创建它的权限，这项搜索会比较慢，
  服务端每次启动时会在日志中写明需要运行的命令：`database.search_index_missing`。
  请在 `psql` 中逐条运行这些命令；放在同一个 `psql -c` 中会失败。
- **连接数**：一个服务端最多打开 30 个连接（`--database-max-connections`），使用 `--cluster` 时再多一个。所有副本的连接，
  加上滚动更新时多出的一个副本，总数必须小于数据库的 `max_connections`（默认 100）。连接用完时，查询会等待。
  30 个连接中，1 个专用于写入事务，其余 29 个用于其他操作。
- **数据库允许的连接较少时**：`--database-max-connections` 最多设为
  （`max_connections` − 为超级用户保留的 3 个 − 其他程序使用的连接）÷（副本数 + 1），使用 `--cluster` 时再减 1。
  例如数据库允许 100 个连接，且没有其他程序使用时，两个副本最多为 31，三个副本最多为 23。最小值是 5。
- **PgBouncer**：可以使用 `session` 模式，`default_pool_size` 不能小于上述所有副本的连接总数。使用 `transaction` 模式时，
  请将 `max_prepared_statements` 设为 200 左右（需要 PgBouncer 1.21 或更新），或者在 URL 中加上 `default_query_exec_mode=exec`，
  否则请求会失败，错误为 *prepared statement already exists*。此时连接池可以更小：每个副本 1 个连接（其写入可能在等待），
  再加上需要同时执行的读取数。`--cluster` 不能使用 `transaction` 模式：PgBouncer 不转发 `LISTEN`，副本之间收不到消息。
- **写入**在整个数据库中依次执行，与 SQLite 相同。读取可以并行执行，也不受等待中的写入影响。
  如果一个服务端等待另一个服务端的写入达到 2 秒，日志中会有 `database.write_waited`。
  正在等待的写入数见[指标](observability.md#服务端指标) `platypus_db_writers_waiting`。

### PostgreSQL 的设置

PostgreSQL 的默认设置是为很小的机器准备的。下面的设置适合 Platypus；使用 Compose 时，它们由 `PLATYPUS_POSTGRES_MEMORY`
自动算出。使用云数据库时可以照此设置，也可以保留服务商按规格给出的值。

| 设置 | 值 | 2 GB | 8 GB | 16 GB |
|---|---|---|---|---|
| `shared_buffers` | 内存的四分之一 | 512MB | 2GB | 4GB |
| `effective_cache_size` | 内存的四分之三 | 1536MB | 6GB | 12GB |
| `maintenance_work_mem` | 内存的十六分之一 | 128MB | 512MB | 1GB |
| `max_wal_size` | `4GB` | | | |
| `random_page_cost` | 使用 SSD 时为 `1.1` | | | |

不要关闭 `synchronous_commit` 和 `fsync`：关闭后，一旦崩溃，服务端已经确认的数据会丢失。1,000 台主机一年的数据大约占用 14 GB。

## 把已有的 SQLite 部署迁移到 PostgreSQL

1. 停止服务端。
2. 复制数据。使用的 `platypus-server` 要和最后运行的版本相同，或者更新：

   ```sh
   platypus-server db migrate-to-postgres \
     --from /var/lib/platypus/platypus.db \
     --to  'postgres://platypus:pass@db:5432/platypus?sslmode=require'
   ```

   要从文件读取 URL，用 `--to "$(cat /run/secrets/database-url)"`。
3. 把 `--database-url` 设为同一个 URL，然后启动服务端。
4. 确认一切正常之前，保留 SQLite 文件作为备份。

在一次测试中，1,000 台主机的 11 GB 数据用了 6 分钟。这条命令把两个数据库都升级到这个程序的版本，复制所有内容，并核对行数。
PostgreSQL 不能存储 NUL 字符和无效的 UTF-8，而命令历史中可能有这些内容：它们会变成 `�`，最后一行会显示涉及多少段文本。中途出错时，PostgreSQL 中不会留下复制的数据，
解决问题后重新运行即可。如果目标数据库中已有数据，命令会拒绝运行；加上 `--truncate` 会**覆盖那些数据**。

## 升级

新版本启动时，服务端会自己修改数据库的结构。升级之前请先[备份](backup.md)，见[升级服务端](upgrading.md)。
