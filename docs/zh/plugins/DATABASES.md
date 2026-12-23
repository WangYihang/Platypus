# 数据库（PostgreSQL、MySQL、MariaDB、Redis）

这是用于 Linux 主机的可选插件。对主机上的每个数据库，它显示：

- 连接数和上限
- 复制是否正常，以及副本落后多少
- 每个数据库的大小，对 Redis 则是使用的内存

它不修改任何内容，不保存任何内容，只在你要求时查看。

## 安装和使用

服务器不自带这个插件。先[安装](USERS.md#安装到一个-agent)并授予 `exec` 和 `fs.read`，
然后打开主机的**插件**页面，点击**查看报告**。你需要 `rpc:invoke` 权限，agent 的版本也要与带有这个按钮的版本一致。

**这里的 `exec` 权限等同于 root shell。**插件需要切换为 `postgres` 用户，而能这样做就能做任何事。
请只安装你足够信任的发布者的版本（[详情](SECURITY.md)）。

## 哪些情况下不需要密码

Platypus 不保存数据库的密码，插件也不会询问。只有数据库本身允许本地系统用户登录时，它才能进入。
前三种需要 agent 以 root 运行。

| 数据库 | 可以 | 不可以 |
|---|---|---|
| PostgreSQL | Debian、Ubuntu 和 PGDG 的默认安装（`peer`） | `pg_hba.conf` 要求套接字连接提供密码 |
| MariaDB | 软件包的默认安装（`unix_socket`） | root 改用了密码 |
| MySQL | Ubuntu 的软件包（`auth_socket`） | mysql.com 的软件包，其中 root 有密码 |
| Redis | 端口 6379，没有 `requirepass` | 有密码、使用其他端口，或只支持 TLS |

不可以时，说明里会写明*没有密码就无法登录*。不要只为了这个页面取消密码：对 Redis 来说，这会向所有本地用户开放。

如果 agent 不是 root，只要 PostgreSQL 有与其系统用户同名的角色，也可以查询：
`CREATE ROLE platypus LOGIN; GRANT pg_monitor TO platypus;`

## 数字的含义

| | 警告 | 严重 |
|---|---|---|
| 连接数 | 达到上限的 80 % | 达到 95 % |
| 副本的延迟 | 达到 60 秒 | 达到 600 秒 |
| 复制停止 | PostgreSQL | MySQL、MariaDB、Redis |

- **延迟**是副本最后应用的更改距今多久；全部应用后为 0。失去主库的 PostgreSQL 副本会继续计时，即使主库没有更改。
- **落后的数据量**只有主库知道，所以也要查看主库：它会列出 PostgreSQL 和 Redis 的副本。MySQL 和 MariaDB 只在副本上显示延迟。
- MySQL 和 MariaDB 的**大小**是它们自己的估计值。只显示最大的 100 个数据库。

## 看不到的内容

- 容器里的数据库，以及其他主机上的数据库，例如托管数据库
- PostgreSQL 10 之前的版本，以及 `/run/postgresql` 之外的套接字
- 一台主机上超过 5 个的 PostgreSQL 服务器
