# 数据库（PostgreSQL、MySQL、MariaDB、Redis）

这是 Platypus 提供的 Linux 主机插件，按需安装。对主机上的每个数据库，它显示：

- 连接数和上限
- 复制是否正常，以及副本落后多少
- 每个数据库的大小，对 Redis 则是使用的内存

该插件不修改也不保存任何内容，仅在用户请求时查询。

## 安装和使用

服务端自带这个插件，但不会自动安装到任何主机。在主机的**插件**页面点击它旁边的**安装**，或者从**插件市场**的“服务端自带的插件”开始，
它要求的权限已经勾选好（[详情](USERS.md#服务端自带的插件)）。
也可以在终端中运行 `platypus-cli plugin install sys-databases-linux --host HOST`。安装后，报告就在主机页面的侧边列表中。
安装需要 `plugins:manage` 权限，查看报告需要 `rpc:invoke` 权限，两者都需要 v2.1.0 或更新的 agent。

**批准之前请查看这些命令。** 对话框会显示插件可能执行的每一条查询，以及所用的用户。插件不能修改这些查询；
如果新版本更改了查询，需经批准后才会安装（[详情](SECURITY.md#固定命令commands)）。

## 无需密码的条件

Platypus 不保存数据库的密码，插件也不会询问。只有数据库本身允许本地系统用户登录时，插件才能连接。
前三种需要 agent 以 root 运行。

| 数据库 | 支持 | 不支持 |
|---|---|---|
| PostgreSQL | 端口 5432，Debian、Ubuntu 和 PGDG 的默认安装（`peer`） | `pg_hba.conf` 要求套接字连接提供密码 |
| MariaDB | 软件包的默认安装（`unix_socket`） | root 改用了密码 |
| MySQL | Ubuntu 的软件包（`auth_socket`） | mysql.com 的软件包，其中 root 有密码 |
| Redis | 端口 6379，没有 `requirepass` | 有密码、使用其他端口，或只支持 TLS |

不支持时，说明中会显示*没有密码就无法登录*。请勿仅为使用此页面而取消密码：对于 Redis，这会使其向所有本地用户开放。

**agent 不是 root 时，不会显示 PostgreSQL、MySQL 和 MariaDB 的内容**，说明中会写明原因：只有 root 能切换为数据库允许登录的用户。
Redis 不需要 root。

主机上必须装有数据库的客户端（`psql`、`mysql`、`redis-cli`），并且所在目录只有 root 能修改。否则 agent 不会启动它，说明中会写明。

## 数字的含义

| | 警告 | 严重 |
|---|---|---|
| 连接数 | 达到上限的 80 % | 达到 95 % |
| 副本的延迟 | 达到 60 秒 | 达到 600 秒 |
| 复制停止 | PostgreSQL | MySQL、MariaDB、Redis |

- **延迟**是副本最后应用的更改距今的时间；全部应用后为 0。失去主库的 PostgreSQL 副本会继续计时，即使主库没有更改。
- **落后的数据量**只有主库知道，所以也要查看主库：它会列出 PostgreSQL 和 Redis 的副本。MySQL 和 MariaDB 只在副本上显示延迟。
- MySQL 和 MariaDB 的**大小**是它们自己的估计值。只显示最大的 100 个数据库。

## 不支持的内容

- 容器中的数据库，以及其他主机上的数据库，例如托管数据库
- PostgreSQL 10 之前的版本，以及 `/run/postgresql` 之外的套接字
- 使用 5432 以外端口的 PostgreSQL：会列出它，但不会查询
