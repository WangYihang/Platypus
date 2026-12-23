# SSH、登录和凭据文件

## SSH 审计

*SSH* 显示 sshd 对普通用户和对 root 实际生效的设置、主机的密钥、谁能用哪个密钥登录，以及[安全问题](../host-inventory.md#安全问题)。

![一台主机的 SSH 视图：无法读取的内容、两个安全问题，以及正在使用的 sshd 设置和它们对 root 的值](../../screenshots/host-ssh.png)

**从不采集私钥。** 对用户的私钥，采集程序在主机上读取前 512 字节，用来判断它有没有加密。

没有 `inventory:secrets` 时，密钥前面的选项（`command=`、`from=` 等）和指定命令的设置会脱敏。

| 检查项（`ssh_audit.…`） | 严重程度 |
|---|---|
| sshd 接受空密码 `permit_empty_passwords` | 严重；关闭了密码登录时为中 |
| sshd 提供 SSH 协议 1 `protocol_1` | 严重 |
| root 可以用密码登录 `root_password_login` | 高 |
| sshd 不检查文件权限 `strict_modes_off` | 高 |
| 其他用户可以修改 sshd 配置 `config_file_permissions` | 高 |
| 配置文件里有私钥 `private_key_in_config` | 高 |
| 主机密钥强度不够 `weak_host_key` | 高 |
| 其他主机也在用这个主机密钥 `shared_host_key` | 高 |
| 其他用户可以访问主机私钥 `host_private_key_permissions` | 高；只有某个组能读时为提示 |
| 授权了强度不够的密钥 `weak_authorized_key` | 高 |
| 其他用户可以修改授权密钥文件 `authorized_keys_permissions` | 高；只有某个组有权访问时为中 |
| 其他用户可以写入 .ssh 目录 `ssh_dir_permissions` | 高；只有某个组有权访问时为中 |
| 其他用户可以访问私钥 `private_key_permissions` | 高；只有某个组有权访问时为中 |
| sshd 接受密码登录 `password_authentication` | 中 |
| sshd 信任由其他主机认证用户 `hostbased_authentication` | 中 |
| 用户可以为自己的登录设置环境变量 `permit_user_environment` | 中 |
| 转发的端口对网络开放 `gateway_ports` | 中 |
| 未认证的连接永远不会被关闭 `login_grace_time_unlimited` | 中 |
| 其他用户可以写入主目录 `home_dir_permissions` | 中 |
| 私钥没有密码短语 `unencrypted_private_key` | 中 |
| sshd 提供弱加密算法 `weak_ciphers` | 中或低，取决于算法 |
| sshd 提供弱密钥交换算法 `weak_kex` | 中或低，取决于算法 |
| sshd 提供弱 MAC 算法 `weak_macs` | 中、低或提示，取决于算法 |
| sshd 接受弱签名算法 `weak_signature_algorithms` | 中或低，取决于算法 |
| root 可以通过 SSH 登录 `root_login` | 中；只能用密钥登录或只能运行指定命令时为提示 |
| 可能通过 PAM 接受密码 `keyboard_interactive` | 低 |
| 每个连接允许多次认证尝试 `max_auth_tries` | 低 |
| 用户可以建立网络隧道 `permit_tunnel` | 低 |
| X11 转发已开启 `x11_forwarding` | 低 |
| sshd 不记录登录 `log_level_quiet` | 低 |
| 证书颁发机构没有限定 principal `cert_authority_without_principals` | 低 |
| from= 选项允许所有地址 `key_from_matches_everyone` | 低 |
| 密钥会设置环境变量 `key_sets_environment` | 低 |
| 密钥带有 OpenSSH 不认识的选项 `unknown_key_option` | 低 |
| 授权密钥文件里有些行不是密钥 `invalid_key_lines` | 低 |
| 多个用户授权了同一个密钥 `shared_authorized_key_users` | 低 |
| 其他主机也授权了这个密钥 `shared_authorized_key_hosts` | 提示 |
| 还接受来自其他来源的密钥 `external_key_sources` | 提示 |
| 不受限制的密钥可以登录 root `root_key_unrestricted` | 提示 |

- 关于共用密钥的检查，会和其他主机最近一次采集的结果对比。另一台主机要等自己下一次采集后才会显示。
  100 台或更多主机上都有的密钥，主机数量最多可能是 10 分钟以前的。
- `sshd -T` 不能用时，根据配置文件推断设置，可信度是 `medium` 或 `low`，并且不检查算法。
- 在 *安全* 里，这些安全问题代替安全扫描的 `ssh.config` 检查项。如果审计比扫描早 48 小时以上，两者都会显示。

有 `inventory:history` 时，每个密钥会显示最近一次使用的时间，包括在这台主机上和在整个项目里。
在把某个密钥当作没有人用而删除之前，请先看登录记录的[覆盖范围](#覆盖范围)，因为时间来自那里。sshd 从 `LogLevel INFO` 起才记录用了哪个密钥。

## 登录时间线

*登录记录* 显示登录和退出、登录失败、sudo、su、开机和关机，可以按用户、来源、地址、类型、结果和时间筛选。
汇总里有每天的数量、失败最多的地址和名称，以及最近的登录。

![一台主机的登录记录视图：统计和最近的登录、没有覆盖的日志和时间，以及登录、sudo 和失败尝试的时间线](../../screenshots/host-logins.png)

| 来源 | 内容 |
|---|---|
| `wtmp` | 登录、退出、开机、关机 |
| `btmp` | 登录失败 |
| `journal` | sshd、sudo 和 su 写的日志 |
| `auth_log`（`/var/log/auth.log`、`/var/log/secure`） | 内容相同，用于 journal 没有覆盖的时间 |
| `utmp` | 现在谁登录着；显示在汇总里，不在时间线里 |

轮转过的文件也会读取，systemd 较新的 `wtmpdb` 不读取。只保存从日志里读出的内容，不保存日志原文。
sudo 和 su 的命令连同其中的机密信息一起保存；`masked` [策略](../host-inventory.md#策略)会对它们脱敏。

<a id="what-is-stored-and-for-how-long"></a>第一次采集读取最近 30 天。之后事件**一直保存**，每台主机也没有数量上限，
除非管理员[设置了限制](../host-inventory.md#存储和清理)。如果主机的 sshd 对互联网开放，一天就可能增加几万次登录失败。

时间以主机的时钟为准。日志里有会话的结束时间时，也会显示。

<a id="one-event-in-two-logs"></a>sshd 会把一次登录同时写进 `wtmp` 和 journal。如果用户和地址相同，时间相差不超过 5 秒，
就只显示一次，并列出两个来源。如果一份日志里名称的写法不同，两条都会显示。

### 覆盖范围

视图里写明时间线从什么时候起是完整的、哪些日志无法读取、有哪些缺口。缺口是因为上限或错误而没有读到的时间。
以后的采集会补上，最新的在前；登录成功和 sudo 先于登录失败。如果日志已经被轮转删除，缺口就一直留着。

有两种情况看不出来：少了一个轮转过的文件，以及入侵者删除了记录。本机的用户可以向文本日志写入内容，所以来自 `auth_log` 的事件不能当作证据。

### 可能是密码的用户名

有人会把密码输到用户名的位置，而 sshd 会把它写进日志。所以，登录失败时的名称如果不是 `/etc/passwd` 里的账号，
没有 `inventory:secrets` 的人看到的是 `[redacted]`，也搜索不到它。LDAP 或 SSSD 的账号登录失败时，名称也会这样隐藏。

## 凭据文件

*凭据文件* 列出各种工具存放凭据的文件，并说明谁能读取或修改它们。

**不会打开其中任何一个。** 采集程序根据路径认出它们，只读取所有者、权限、大小和时间。所以不知道文件里是不是真的有凭据，也不知道凭据还有没有效。

| 类型 | 每个主目录里 | 系统的 |
|---|---|---|
| `cloud` | AWS、Azure、Google Cloud、阿里云、doctl、rclone、s3cmd、boto | |
| `cluster` | `.kube/config`、Vault、Terraform | `/etc/kubernetes`、k3s |
| `registry` | Docker、Podman、npm、PyPI、Cargo、RubyGems、Composer、Maven、Gradle | kubelet 的 `config.json` |
| `git` | `.git-credentials`、`.netrc`、`gh`、`glab` | |
| `database` | `.pgpass`、`.my.cnf`、`.mylogin.cnf` | `/etc/mysql/debian.cnf` |
| `gpg` | `.gnupg` 里的私钥 | |
| `mail` | `.msmtprc` | Postfix、Exim |
| `tls_key` | | `/etc/ssl/private`、`/etc/pki/tls/private`、Let's Encrypt |
| `network` | | WireGuard、OpenVPN、NetworkManager、IPsec、PPP、`/etc/krb5.keytab` |
| `env_file` | `.env` 和 `.env.{local,prod,production,staging,dev,development,test}`，在主目录和它的下一级目录里 | `/srv`、`/opt` 和 `/var/www` 里同样的文件 |

空文件只统计数量。

| 检查项（`credential_files.…`） | 严重程度 |
|---|---|
| 任何用户都能读取凭据文件 `readable_by_everyone` | 高；不是 `certain` 时为中 |
| 任何用户都能替换凭据文件 `writable_by_everyone`：文件本身，或者没有 sticky 位的上级目录 | 高 |
| 主目录里的凭据文件属于其他用户 `owned_by_other`：所有者既不是这个用户，也不是 root | 高 |
| 某个用户组可以修改凭据文件 `writable_by_group` | 中 |
| 某个用户组可以读取凭据文件 `readable_by_group` | 中；如果是服务的组（gid 小于 1000），为低 |
| 凭据文件属于不存在的账号 `owner_has_no_account` | 中 |
| 凭据文件只靠上级目录的权限保护 `protected_by_directory_only`：文件对所有人开放，但所在的目录不开放；只针对 `certain` 的文件 | 低 |

`certain` 是指光看名称就能确定里面有凭据的文件；比如 `.npmrc` 就不能确定。判断时会考虑每一级上级目录的权限：
文件对所有人开放，但目录不开放时，别人访问不到它。

**不包括**：其他名称或位置的文件、更深目录里的 `.env` 文件、访问控制列表（ACL）、容器里的文件、密钥环、云主机的元数据服务，
以及主目录是 `/` 的账号。
