# 数据库

服务端的所有状态都保存在一个 SQL 数据库里。支持两种数据库：

| 数据库 | 适合的情况 | 怎样选用 |
|---|---|---|
| **SQLite**（默认） | 直接运行单个程序和小规模部署：只有一个文件，不用另外运行数据库。 | `--database-url` 留空，数据库是 `<data-dir>/platypus.db`。 |
| **PostgreSQL** | 高可用的多副本部署。 | 把 `--database-url` 设为 `postgres://…` 形式的 URL。 |

这是部署改进的第 2 阶段（#415、#423）。默认仍然是 SQLite，所以把一个程序放到机器上就能运行，这一点没有变。

## 选择数据库

用 `--database-url`（环境变量 `PLATYPUS_DATABASE_URL`，配置文件的键 `database-url`）选择：

- **留空**：使用 `<data-dir>/platypus.db` 这个 SQLite 数据库。这是默认值。
- **`postgres://user:pass@host:5432/dbname?sslmode=require`**：使用 PostgreSQL，驱动是 pgx。
- **`sqlite:/path/to.db`** 或 **`file:…`**：使用指定路径的 SQLite 数据库。

SQLite 的文件（`platypus.db`、`-wal`、`-shm`）只有运行服务端的用户能读写（`0600`）。每次启动时，对于属于这个用户的已有文件，
服务端会去掉组和其他用户的权限；如果有文件不属于它，或者数据目录对所有用户开放，服务端会给出警告。
所以备份任务要以运行服务端的用户或 root 身份运行。Windows 没有这样的权限位。

Postgres 的 URL 里有密码，所以在容器里请使用 `_FILE` 变量：`--database-url-file` / `PLATYPUS_DATABASE_URL_FILE`
从挂载的文件（Docker 或 Kubernetes 的 secret）读取 URL。服务端从不把 URL 写进日志，启动日志里只有
`Storage: postgres` 或 SQLite 的路径。

链路追踪（OpenTelemetry，#417）和 `/readyz` 的数据库检查，在两种数据库上都一样。

### 使用 PostgreSQL 的要求和行为

- 需要 PostgreSQL 13 或更新版本（用 17 测试过）。使用的角色要能在自己的 schema 里创建表、函数和触发器，并能创建
  `unaccent` 扩展（从 PostgreSQL 13 起是受信任的扩展，数据库的所有者就能创建）。第一次启动时会创建表结构和这个扩展。
- 数据库为空时，第一次启动会一步建好全部表结构；以后升级时执行迁移，和 SQLite 一样。
- 整个数据库同一时间只有一个写事务，用 advisory lock 排队。SQLite 本来就是这样，所以代码在两种数据库上的行为一致。读取可以同时进行。
- 一个服务端最多打开 30 个连接（`--database-max-connections`），超出的查询会等待空闲的连接。所有副本的连接，加上滚动更新期间多出的一个副本，
  总数必须小于数据库的 `max_connections`（默认 100）。多副本部署时，每个副本还会多用一个连接，用来在副本之间传递事件。
- 时间戳精确到微秒（SQLite 保存 Go 给出的原值）。
- 活动日志的搜索在两种数据库上规则相同：不区分大小写和重音符号，每个词都必须匹配，最后一个词按前缀匹配。

## 迁移和 expand/contract 规则

数据库结构的迁移放在 `internal/storage/migrations/`，文件名是 `NNNNNN_name.sql`，启动时按顺序执行；已经执行到的最高版本记在
`schema_migrations` 里。PostgreSQL 的空数据库从 `migrations/postgres/000044_baseline.sql` 开始，它等于 SQLite 到第 44 版为止的所有迁移；
之后的版本两者共用。如果某个版本的 SQL 必须不同（全文搜索、触发器语法），就在旁边放一个**版本号相同**的
`NNNNNN_name.postgres.sql` 给 PostgreSQL 用，普通的 `.sql` 文件给 SQLite 用，也是默认的那份。新的迁移如果需要，就两个文件都加。

为了支持**不停机的滚动升级**（#438），也就是更新期间两个版本的服务端共用一个数据库，新的迁移必须**只增加，不破坏
（expand/contract）**：

- **可以：** `ADD COLUMN`（可为空，或有默认值）、`CREATE TABLE`、`CREATE INDEX`、新的触发器。
- **普通的迁移里不可以：** `DROP TABLE`、`DROP COLUMN`、`ALTER … RENAME`、`RENAME COLUMN`，以及重建表（新建、复制、删除旧表）。
  这些要留到以后的版本，也就是 *contract* 阶段，等到运行旧版本的副本全部停止之后。

确实要删除或重命名的 contract 迁移，用一行注释标明：

```sql
-- platypus:contract the pre-v2.1 server that read this column is gone
ALTER TABLE hosts DROP COLUMN old_thing;
```

这个标记也会挡住旧的服务端。执行 contract 迁移时，会在 `schema_contracts` 里记下还能在这个结构上运行的最旧的服务端版本：
默认是这个迁移自己的版本，也可以在标记后面用 `requires=NNNNNN` 指定
（`-- platypus:contract requires=000052 why`）。如果一个服务端认识的最新迁移比它旧，就会拒绝启动，`/readyz` 也会失败。
expand 迁移不记录任何内容，所以旧一个版本的服务端遇到它不认识的表和列时，仍能继续运行。
正因为如此，更新期间两个版本才能共用一个数据库。这就是**分两个版本修改**的规则：版本 N 加上新结构（expand），
之后的某个版本再删除旧结构（contract）；如果升级会跨过一个 contract 迁移，就要先停止所有更旧的服务端。
见[升级服务端](upgrading.md#分两个版本修改数据库结构)。

列里**保存的内容**也按这个规则处理：新的存储格式（压缩的数据、新的编码）要等所有副本都能读取以后才会写入。
每个副本在自己的 `server_replicas` 记录里写明能读取哪些格式（`formats`；只有它是由当前这次启动写入时才可信，用 `formats_boot_id` 判断）。
写入前先调用 `DB.FormatReady(ctx, format)`，在所有在线的副本都列出新格式之前，继续使用旧格式。只有一个服务端时（没有 `--cluster`）
不用等，立刻切换。读取时永远同时支持两种格式。增加一种格式的步骤：在 `internal/storage/formats.go` 里给它命名；
在开始能读取它的那个版本里，把它加进 `ReadableFormats`；写入前用 `FormatReady` 判断。
第一个这样做的是压缩的环境快照（#465、#484）。见[升级服务端](upgrading.md#新的存储格式)。

迁移只执行一次：整个过程，包括读取当前版本，都在一个持有写锁的事务里（PostgreSQL 上是 advisory lock，SQLite 上是
`BEGIN IMMEDIATE`）。同时启动的多个副本会互相等待，后面的副本会发现已经没有要做的了。

`task lint` 会运行 `internal/storage/migrations/lint.sh`。对于这条规则生效以后新增的迁移，如果有破坏性的语句却没有标记，它会报错
（以前的迁移列在 `.lint-grandfathered` 里，不受限制）。它也是 #438 的一部分。

### 编写两种数据库都能用的迁移

1. **编号。** 使用 `internal/storage/migrations/` 里最大编号的下一个；编号有空缺或重复时，lint 会失败。
2. **尽量在 `NNNNNN_name.sql` 里写通用的 SQL**：`CREATE TABLE`、`ALTER TABLE … ADD COLUMN`、
   `CREATE [UNIQUE] INDEX … [WHERE …]`、`INSERT … ON CONFLICT DO NOTHING`、`CURRENT_TIMESTAMP`，列的类型用 `TEXT`、
   `BIGINT`（ID、计数、0/1 标志）和 `DOUBLE PRECISION`。共用的文件会原样在 PostgreSQL 上执行，不做任何转换。
   所以时间戳列（SQLite 是 `DATETIME`，PostgreSQL 是 `TIMESTAMPTZ`）、二进制列（`BLOB` / `BYTEA`）、自增 ID，
   以及和触发器、全文搜索有关的内容，都要另写一份。
3. **否则加一个 `NNNNNN_name.postgres.sql`**，版本号相同，内容是 PostgreSQL 的写法。共用的文件如果没有这样一份，lint 不允许它使用
   只有 SQLite 才有的写法：`INSERT OR …`、`REPLACE INTO`、`AUTOINCREMENT`、
   `datetime(`/`strftime(`/`julianday(`/`unixepoch(`、`PRAGMA`、`WITHOUT ROWID`、FTS5 / `USING fts…`、`GLOB`、
   反引号括起来的标识符，以及 `DATETIME` / `BLOB` 类型。只有 `.postgres.sql` 而没有对应的基础文件，lint 也会失败。
4. **只增加，不破坏**（见上文）；contract 步骤要加上 `-- platypus:contract`。
5. **保留字**用双引号括起来（`"user"`、`"current_user"`）。存储层（repository）的 SQL 只写一份，用 `?` 作为占位符。
   在 PostgreSQL 上，每个单独的 `?` 都会当作参数，所以不能使用 jsonb 的 `?`/`?|`/`?&` 运算符（请用 `jsonb_exists()`）。
6. **两套测试都要运行**：`go test ./internal/storage/` 会测试 SQLite 和 PostgreSQL。如果两边的表、列、索引（唯一索引、部分索引）、
   触发器或初始数据不一致，`TestPostgresSchemaMatchesSQLite` 会失败。

## 全文搜索保持一致

活动日志的搜索（#427）在 SQLite 上使用 FTS5（按词的前缀匹配，所有词都要匹配）。在 PostgreSQL 上，对应的是 `activities.search_vec`
这个 `tsvector` 列和它的 GIN 索引，由触发器更新，用 `to_tsquery` 查询。两边的分词方式相同（转成小写，去掉重音符号，按连续的字母和数字分词）。
见 [docs/design/postgres.md](../design/postgres.md)。

## 把已有的 SQLite 部署迁移到 PostgreSQL

停止服务端，然后用自带的工具复制数据：

```sh
platypus-server db migrate-to-postgres \
  --from /var/lib/platypus/platypus.db \
  --to  'postgres://platypus:pass@db:5432/platypus?sslmode=require'
```

复制之前，它会把两个数据库都升级到这个程序的表结构（对源 SQLite 文件做的事，和启动服务端时一样）。
复制在目标数据库的一个事务里完成，包括所有表、活动日志的搜索索引和 ID 序列，并核对每个表的行数和源数据库是否一致。
中途出错时什么也不会写入，解决问题后重新运行即可。如果目标数据库里已经有数据，它会拒绝运行；加上 `--truncate` 则会覆盖那些数据。
完成后，把服务端的 `--database-url` 指向同一个数据库，再启动服务端。确认没有问题之前，请保留 SQLite 文件作为备份。

运行这条命令的程序版本，要和最后使用这个 SQLite 文件的服务端相同，或者更新。数据库的 URL 也可以来自文件：
`--to "$(cat /run/secrets/database-url)"`。

## SQLite 文件的大小

删除旧数据以后（比如设置了保留时间），`platypus.db` 这个文件不会变小。里面的空间已经空出来了，新数据会先用完这些空间，
文件才会再变大。所以一般什么都不用做。

如果要把空间还给磁盘，请停止服务端，再以运行服务端的用户身份运行：

```sh
sqlite3 /var/lib/platypus/platypus.db 'VACUUM;'
```

它会把整个数据库重新写一遍，所以需要空闲空间，最多是剩余数据的两倍：一份在临时文件目录里，一份在数据库旁边。
在一次有 100 台主机的测试里，从 1.3 GB 的文件里删除了 90 天以前的登录记录，文件内部空出 0.5 GB。
然后 `VACUUM` 用了 4 秒，文件变成 0.7 GB。没有测过更大的文件；数据是几倍，时间至少也要按几倍估计。
运行之前请先[备份](deploy-compose.md#备份和恢复)。

PostgreSQL 也会重复使用空出来的空间，由它的 autovacuum 负责。

## 运行 PostgreSQL

Platypus 的 Compose 文件和 Helm chart 都**不**带生产用的 PostgreSQL，因为怎样运行数据库要由你的部署环境决定。可以选择：

- **托管**的数据库（Amazon RDS / Aurora、Google Cloud SQL、Azure Database 等）；
- 用 Kubernetes **operator** 运行 Postgres，例如 [CloudNativePG](https://cloudnative-pg.io/) 或
  [Zalando postgres-operator](https://github.com/zalando/postgres-operator)；
- 使用 Compose 时，你自己管理的另一个 Postgres 容器或主机。

然后把 `--database-url` 指向它。在 Helm chart 里设置 `secrets.databaseUrl`（或者在 `secrets.existingSecret` 里放一个
`database-url` 键）；在 Compose 里设置 `PLATYPUS_DATABASE_URL`。要运行多个副本（`--cluster`，chart 里是 `replicaCount > 1`），
必须使用 PostgreSQL，见[多副本设计](../design/multi-replica.md)。

## 用 PostgreSQL 测试

`go test ./internal/storage/...`（所以 `task check` 也是）会同时在 SQLite 和 PostgreSQL 上运行存储部分的测试。
PostgreSQL 用的是 `PLATYPUS_TEST_POSTGRES_URL` 指定的数据库（角色要能创建数据库，例如
`postgres://postgres:secret@127.0.0.1:5432/postgres?sslmode=disable`）；没有设置时，测试程序会自己启动一个用完就删的 `postgres:17` 容器
（可以用 `PLATYPUS_TEST_POSTGRES_IMAGE` 换成别的镜像）。**两种都用不了时，测试会失败**，这样两种数据库出现差异时不会没人发现。
在没有 Docker 的机器上，`PLATYPUS_SKIP_POSTGRES=1` 可以跳过，同时会显示醒目的警告；如果你的改动涉及存储，请不要使用它。
`scripts/task test -- postgres` 只运行 PostgreSQL 的部分（存储测试和 `migrate-to-postgres`）。
每个测试都有自己的数据库，从迁移好的模板复制而来，用完就删除。

多副本的测试（`TestMultiReplicaCluster`、`TestRollingUpgrade`）同时需要 PostgreSQL 和 S3（MinIO）。S3 的规则相同：
没有可用的服务时测试失败，`PLATYPUS_SKIP_S3=1` 可以跳过，并显示警告（见[对象存储](object-storage.md#测试)）。

在测试代码里，`storage.OpenTestDB`（通过 `newTestDB` / `newTestDBFile`）打开当前这一轮使用的数据库；
只针对 SQLite 的测试（查询计划、pragma、FTS5 的内部行为）调用 `SkipOnPostgres`。
