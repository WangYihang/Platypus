# 备份和恢复服务端

一条命令，把属于服务端的一切写进一个加密的文件，不用停止服务端。再用一条命令恢复。

```bash
platypus-server backup -o platypus.tar.gz.age
platypus-server restore platypus.tar.gz.age
```

> **没有密码，备份就毫无用处。** 密码忘了谁也找不回来，我们也不行。请把它保存在服务端
> 不在了也能拿到的安全地方，例如密码管理器，不要和备份放在一起。

* [里面有什么](#里面有什么)
* [做一次备份](#做一次备份)
* [在网页里备份](#在网页里备份)
* [每晚自动备份](#每晚自动备份)
* [恢复](#恢复)
* [PostgreSQL 和 S3](#postgresql-和-s3)
* [不用 Platypus 打开备份](#不用-platypus-打开备份)
* [没有这条命令的版本](#没有这条命令的版本)

## 里面有什么

数据库、数据目录里的文件、TLS 密钥，以及用来解开 CA 私钥的 KEK。不必再单独备份 KEK。整个文件都是加密的，
因为数据库里还有密码哈希、告警渠道的令牌，以及从你的主机采集到的所有内容。

**里面没有：**

- 终端录像，因为可能很大：加上 `--recordings` 就会包含；
- 服务端会重新下载或生成的内容：来自 GitHub 的 agent 程序、地理位置数据、下载的已知漏洞数据；
- PostgreSQL 数据库和 S3 存储桶里的对象：[见下文](#postgresql-和-s3)。

命令会列出备份里有什么、各有多少个文件，以及没有包含什么。
请看一眼这个列表：里面没有的，备份文件里就没有。

## 做一次备份

在终端里运行时，命令会问你密码。其他情况下，用环境变量 `PLATYPUS_BACKUP_PASSWORD` 提供密码，
或者用 `--password-file` 指定一个写有密码的文件。密码至少要有 12 个字符。
加密时会短暂占用约 320 MB 内存（不含服务端本身的用量），如果容器设置了内存上限，请留意这一点。

**Docker Compose**，在 Compose 文件所在的文件夹里：

```bash
read -rs PLATYPUS_BACKUP_PASSWORD && export PLATYPUS_BACKUP_PASSWORD
docker compose exec -T -e PLATYPUS_BACKUP_PASSWORD platypus-server \
  platypus-server backup > platypus.tar.gz.age
```

**systemd**，用 `platypus-server install` 安装的：

```bash
sudo platypus-server backup --data-dir /var/lib/platypus \
  --ca-kek-file /etc/platypus/ca.kek -o platypus.tar.gz.age
```

**Kubernetes**，密码写在文件 `password` 里：

```bash
kubectl -n platypus exec -i platypus-0 -- \
  platypus-server backup --password-file /dev/stdin < password > platypus.tar.gz.age
```

请看一下最后的输出或者退出码：备份中断时，文件是不完整的。`restore` 能认出这样的文件，并拒绝使用。

命令运行期间，数据目录里需要有和数据库一样大的空闲空间。在一次测试中，数据库有 1.6 GB，
复制用了 5 秒，服务端一直正常工作。

`--no-encryption` 不需要密码，**也不包含密钥**。这样的文件只能在原来的服务端上恢复，因为密钥还在那里。
它只适合升级前临时留一份；不要把它拿到别处，因为谁都能读。

## 在网页里备份

服务端管理员也可以在*管理 → 服务端状态*里做备份，例如在改动之前，或者要换一台机器的时候：

1. 点**立即备份**，为文件设置一个至少 12 个字符的密码，再输入你的账号密码；如果你设置了[第二步验证](hardening.md#第二步验证)，还要输入验证码。
2. 服务端在后台备份，同一时间只做一个。你可以离开这个页面。
3. 点**下载**，再输入一次你的账号密码，以及应用显示的下一个验证码：每个验证码只能用一次。下载中断后，只要你还在登录状态，并且在五分钟内重新开始，浏览器就能接着下载。

服务端会在 24 小时后删除这个文件，你也可以提前删除。在这之前，它放在数据目录的 `.backup-web` 文件夹里。
数据目录需要的空闲空间是数据库大小的两倍，再加上文件的大小。服务端不保存密码。如果备份过程中服务端停止了，
页面会告诉你，重新做一次即可。

只有在浏览器里登录的完整管理员才能这样做，[访问令牌](api.md)和 AI agent 都不行。开始、结束、下载和删除都会记在活动日志里。
使用 PostgreSQL 时页面上没有这个按钮，请用 [`pg_dump`](#postgresql-和-s3)。

它不能代替每晚备份到另一台机器。只有完整下载之后，备份过旧的提醒才会消失。

## 每晚自动备份

让机器自动备份，再把文件传到另一台机器：放在服务端磁盘上的备份，会和这块磁盘一起丢失。把密码写进
`/root/platypus-backup.password`（`chmod 600`），再把下面的内容写进
`/etc/cron.daily/platypus-backup`（`chmod 755`）：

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

如果用的是 systemd 而不是 Compose，把 `docker` 那一行换成上文 systemd 的命令，加上
`--password-file /root/platypus-backup.password` 和 `-o "$out"`；`cd`、`PLATYPUS_BACKUP_PASSWORD` 和
`mv` 这几行就不需要了。

**服务端会提醒你**：上次加密备份超过 7 天时，管理员会在状态栏和*管理 → 服务端状态*里看到提醒。天数可以在设置
`backup.warn_days` 里修改；0 表示不提醒，例如你用的是数据卷快照。监控可以用指标
[`platypus_last_backup_timestamp_seconds`](observability.md#服务端指标)。

请时不时在另一台机器上试着恢复一次：只有这样，才能知道备份和密码确实可用。

## 恢复

使用做备份时的版本，或者更新的版本。服务端必须先停止。`restore` 会先检查整个文件，再开始修改。

如果服务端已经有数据，它会拒绝恢复。加上 `--replace`，原来的数据会移到数据目录里的 `before-restore-<time>`
文件夹，确认一切正常之后由你删除。

还没有账号的新服务端也可以[在网页里恢复](#在网页里恢复)。

**Docker Compose，使用[单个文件](install.md#docker-compose)**，在新机器或原来的机器上都一样：

```bash
read -rs PLATYPUS_BACKUP_PASSWORD && export PLATYPUS_BACKUP_PASSWORD
docker compose stop
docker compose run --rm -T --no-deps -e PLATYPUS_BACKUP_PASSWORD platypus-server \
  restore < platypus.tar.gz.age
docker compose up -d --wait
```

**Docker Compose，[使用完整配置](deploy-compose.md)**：这时 KEK 是你自己的一个文件，容器不能写它。在新机器上，先从备份里取出它：

```bash
read -rs PLATYPUS_BACKUP_PASSWORD && export PLATYPUS_BACKUP_PASSWORD
(umask 077 && mkdir -p secrets && docker run --rm -i -e PLATYPUS_BACKUP_PASSWORD \
  ghcr.io/wangyihang/platypus-server:<version> restore --print-kek \
  < platypus.tar.gz.age > secrets/ca.kek)
sudo chown 65532:65532 secrets/ca.kek
```

然后按上面的步骤继续。

**systemd**：在新机器上，先运行 `platypus-server install`（见[快速开始](quickstart.md#4-作为服务长期运行linux)）。

```bash
sudo systemctl stop platypus-server
# only on a new machine:
sudo sh -c 'umask 077 && platypus-server restore --print-kek platypus.tar.gz.age > /etc/platypus/ca.kek.new && mv /etc/platypus/ca.kek.new /etc/platypus/ca.kek'
sudo platypus-server restore --replace --data-dir /var/lib/platypus \
  --ca-kek-file /etc/platypus/ca.kek platypus.tar.gz.age
sudo systemctl start platypus-server
```

**Kubernetes**：见 [Helm 指南](deploy-kubernetes.md#备份和恢复)。

服务端的地址不变时，agent 会自己重新连接。如果地址变了，见[配置参考](configuration.md)里的
`--external-addr`，并重新安装 agent。

备份之后发生的事情都会丢失：

- 备份之后添加的主机需要重新安装 agent：它的 agent 会停止，并提示
  `certificate serial … was not issued by this server`。其他主机会自动重新连接。
- 备份之后移除的主机、删除的用户，以及吊销的令牌和证书会重新生效，需要再移除或吊销一次。
- 密码和[第二步验证](hardening.md#第二步验证)恢复成备份时的状态。备份之后才设置第二步验证的用户，重新设置之前登录时不需要验证码；
  备份之后用过的恢复代码又可以使用。

`restore` 会结束所有登录会话，所以每个人都要重新登录；还没用过的[邀请链接和设置新密码的链接](permissions.md#邀请链接和设置新密码的链接)也会失效，需要重新创建。
访问令牌继续有效。使用 PostgreSQL 时，转储里的会话和链接会保留，备份之后用过的链接也会重新生效：请在*管理 → 用户*里撤回它们。

所以备份越新越好。

### 在网页里恢复

新服务端还没有账号时，可以在浏览器里恢复备份，不用创建第一个管理员：

1. 关掉旧服务端，以后也不要再启动：两个服务端用同一份数据，会互相抢走 agent。
2. 安装新服务端，版本要和做备份时相同或者更新。打开它的网页，在创建第一个管理员的那一步选择**改为从备份恢复**。
3. 输入 [`bootstrap.secret`](install.md) 里的密钥，选择备份文件，再输入它的密码。没有这个密钥，服务端不接受上传。
4. 页面会显示备份的版本、日期和主机数量。到这时还没有改动任何数据。
5. 点**恢复并重新启动**，服务端会换上备份里的数据并重新启动。然后用旧服务端的账号登录。

文件分成每份 8 MiB 上传，代理必须允许这个大小。连接中断后，只要页面开着，就会自动继续上传。数据目录里需要有足够的空闲空间，
放得下备份文件和里面的内容。

如果文件有问题，页面会说明原因，新服务端保持原样。如果最后一步恢复失败，服务端会用原来的数据重新启动，并生成新的
`bootstrap.secret`。

使用 systemd、Kubernetes，或者用仓库里的文件运行 Compose 时，服务端不能替换自己的 KEK。这时页面会显示从备份里读出 KEK 的命令：
按上文的方法放好 KEK，重新启动服务端，再重新开始。使用 PostgreSQL 时不能在网页里恢复。

## PostgreSQL 和 S3

**PostgreSQL** 有自己的备份工具，或者由你的云服务商备份。先导出数据库，再备份其余的内容：

```bash
pg_dump -Fc "$PLATYPUS_DATABASE_URL" > platypus.dump
platypus-server backup --without-database -o platypus.tar.gz.age
```

`pg_dump` 的版本不能低于 PostgreSQL 服务器。导出的文件没有加密。恢复时，停止所有服务端，在一个空的数据库上运行
`pg_restore -d "$PLATYPUS_DATABASE_URL" platypus.dump`，再运行 `platypus-server restore`。

**多副本**在磁盘上没有自己的数据：只需要备份导出的数据库和 KEK。

**S3**：存储桶里的对象不会复制。请打开存储桶的版本控制或者跨区域复制。

## 不用 Platypus 打开备份

这个文件是用 [age](https://age-encryption.org) 加密的 `tar.gz`：

```bash
age -d platypus.tar.gz.age | tar xz
sha256sum -c SHA256SUMS
```

`backup.json` 里有版本、时间和没有包含的内容；`platypus.db` 是 SQLite 数据库，`files/` 是数据目录，
`keys/` 是 KEK 和 TLS 密钥。

## 没有这条命令的版本

v2.0.0 和更早的版本没有 `backup`。请停止服务端，复制数据目录和 KEK，再重新启动。使用 Compose 时，数据卷叫
`platypus_platypus_data`：

```bash
docker compose stop platypus-server
(umask 077 && docker run --rm -v platypus_platypus_data:/data:ro alpine:3.22 tar cz -C /data . > platypus-data.tar.gz)
docker compose start platypus-server
```

这个文件没有加密。请把 KEK 放在另一个地方：同时拿到两者的人，能解开所有 CA 私钥。恢复时，把文件解压到空的数据卷，
并把同一个 KEK 放在 `secrets/ca.kek`。
