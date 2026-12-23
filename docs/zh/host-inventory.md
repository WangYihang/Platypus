# 主机资产

系统插件 `sys-env-linux` 和 `sys-command-history-linux` 采集每台 Linux 主机的**环境变量**和**命令历史**，保存在服务端，
所以 agent 离线时，在主机页面上仍然可以查看。环境变量包括所有能读取的进程的环境变量，以及系统和各用户的环境配置文件、
shell 启动文件里设置的变量。命令历史来自每个用户主目录里的 shell 和各种交互式程序的历史文件。
agent 每次连接后都会采集，也可以手动采集（“立即采集”）。

它们在主机页面上各有一个视图。**环境变量**（在 *系统* 下面）显示最近一次快照的概要，并列出其中的进程和文件。
选择一项就能看到它的变量；搜索的范围包括变量名、值、命令行和路径：

![一台主机的环境变量视图：快照概要、进程列表，以及展开的一个进程和它的变量](../screenshots/host-environment.png)

**命令历史**（在 *日志和插件* 下面）列出记录下来的命令，最新的在前，并显示用户、shell 和来自哪个历史文件。
搜索的范围包括命令、路径和用户：

![一台主机的命令历史视图：命令，以及用户、shell、时间和来源文件](../screenshots/host-history.png)

第一次采集之前，两个视图都会说明还没有采集，并显示 *立即采集* 按钮
（[环境变量](../screenshots/host-environment-empty.png)、[命令历史](../screenshots/host-history-empty.png)）。

除了这两类，还会采集：

- 第三类，[SSH 审计](#ssh-审计)：主机的 sshd 配置和 SSH 密钥；
- 第四类，[登录时间线](#登录时间线)：登录、登录失败、sudo 和 su；
- 第五类，[自启动项](#自启动项)：哪些内容会自动启动；
- 第六类，[容器](#容器)：容器和镜像；
- 第七类，[凭据文件](#凭据文件)：谁能访问各种工具存放凭据的文件；
- 第八类，[网络安全](#网络安全)：主机上有什么可以被访问到；
- 第九类，[更新和软件包信任](#更新和软件包信任)：软件包落后了多少；
- 第十类，[硬件](#硬件)：硬件、内核模块和启动情况；
- 第十一类，[开发工具](#开发工具)：语言运行时和工具；
- 第十二类，[Git 仓库](#git-仓库)；
- 第十三类，[文件完整性](#文件完整性)：哪些重要文件变了；
- 第十四类，[服务](#服务)：哪些服务失败了，或者不断重启；
- 第十五类，[备份](#备份)：备份在不在；
- 第十六类，[网络中的机器](#网络中的机器)：默认关闭，需要时再打开。

**服务**、**备份**、**容器**、**更新和软件源**、**硬件**、**开发工具** 和 **代码仓库** 在 *系统* 下面，其余的在 *安全和网络* 下面。
**SSH** 显示安全问题、sshd 正在使用的设置、主机密钥，以及谁能用哪个密钥登录、每个密钥最近一次登录的时间。
**登录记录** 显示汇总、时间线没有覆盖的部分，以及时间线本身，可以按用户、来源、地址、类型、结果和时间筛选。
**自启动项** 显示安全问题、每一项的文件、用户、触发条件和命令，以及没有读到的内容。因为你的角色或策略而不显示的值，标为 *已隐藏*。
SSH 密钥和登录记录可以[跨主机搜索](#跨主机搜索和导出)。

![一台主机的 SSH 视图：无法读取的内容、两个安全问题，以及正在使用的 sshd 设置和它们对 root 的值](../screenshots/host-ssh.png)

![一台主机的登录记录视图：统计和最近的登录、没有覆盖的日志和时间，以及登录、sudo 和失败尝试的时间线](../screenshots/host-logins.png)

主机资产里经常有凭据，所以访问分成几个单独的权限，每次查看都会记录（#460）。agent 连接对每一帧的大小有限制，
这两个采集插件怎样分页传输数据，见写给插件作者的 [plugins/COLLECTORS.md](plugins/COLLECTORS.md)。

## 采集哪些内容

**环境变量**（`com.platypus.sys-env-linux`，方法 `collect_env` 和 `collect_env_files`）：

- `/proc` 下 agent 能读取 `environ` 的所有进程：它们的变量，以及 PID、父进程 PID、uid、gid、用户名、名称、命令行、
  可执行文件、工作目录和启动时间。读不到环境变量的进程也会列出来，并附上错误。快照里还记录了 agent 自己的 PID。
- 有的进程太大，一页采集数据（大约 400 KB）放不下，因为 Linux 允许命令行和环境变量合计约 2 MB。这样的进程也会完整采集：
  采集程序把它分成几块，放在多页里发送，服务端拼好以后再保存快照（#521）。发送可能中途断开：进程退出了，它的 PID 在两页之间被别的进程用了，
  命令行被改写了，或者达到了下面的页数上限或 16 MiB 上限。这时保留已经收到的部分，并把进程标为不完整
  （进程上的 `cmdline_truncated` 和 `environment_truncated`；如果命令行是完整的，就只有 `environment_truncated`）。
  快照的 `errors` 会说明原因，后面的进程照常采集。如果一个变量光是名称就超过半页，就不采集它，只计入 `omitted_variables`；
  如果一个进程光是可执行文件和工作目录就超过一页，就跳过它。出现以上任何一种情况，快照都会标为不完整（#511）。
- 从环境配置文件和 shell 启动文件里解析出的变量：`/etc/environment`、`/etc/environment.d/*.conf`、`/etc/profile`、
  `/etc/profile.d/*.sh`、`/etc/bash.bashrc`、`/etc` 和 `/etc/zsh` 下的 zsh 文件，以及每个主目录里的 `.profile`、
  `.bash_profile`、`.bash_login`、`.bashrc`、`.zshenv`、`.zprofile`、`.zshrc`、`.zlogin`、`.pam_environment` 和
  `.config/environment.d/*.conf`。这些文件只当作文本读取，从不执行：`KEY=value` 这样的行
  （shell 文件里还可以带 `export`、`declare -x` 或 `typeset -x`）按字面读取，去掉引号，不做任何展开。

**命令历史**（`com.platypus.sys-command-history-linux`，方法 `collect_history`）：在每个主目录里查找历史文件。
主目录包括 `/etc/passwd` 里每个账号的主目录，不管在哪里，服务账号也算，比如 `/var/lib/postgresql` 里的 `postgres` 和
`/var/www` 里的 `www-data`；另外还有 `/root` 和 `/home` 下的每个目录。查找的文件是
`.bash_history`、`.zsh_history`、`.zhistory`、`.sh_history`、`.ksh_history`、`.history`、
fish 的 `fish_history`（在 `.local/share/fish` 或 `.config/fish` 里）、`.python_history`、`.mysql_history`、
`.psql_history`、`.rediscli_history`、`.redis_history`、`.node_repl_history`、`.sqlite_history`、`.irb_history`、
`.php_history`、`.scala_history`、`.ghci_history`、`.csh_history` 和 `.tcsh_history`。在 `/home` 下的主目录和 `/root` 里，
还包括直接放在里面、名称含有 `history` 的其他文件，以及 `.zsh_sessions/*history*`。

历史文件存在但无法读取时，不会悄悄跳过：命令历史视图的状态会把它列在 *未采集到* 下面，主机资产状态和 *立即采集*
的返回结果里的 `warnings` 也会列出（#512）。比如 agent 没有权限读取某个主目录里的文件；历史文件是符号链接，
指向采集程序不能读取的地方，例如 `/dev/null`；或者文件超过了读取上限。各种格式的解析方式：

| 格式 | 解析方式 |
|---|---|
| bash | 每行一条命令；前面的 `#<unix time>` 行是它的时间（`HISTTIMEFORMAT`） |
| zsh | 文件使用扩展格式时，按扩展格式解析（`: <time>:<elapsed>;<command>`，多行命令会合并），否则每行一条命令。zsh 对 ASCII 以外的字符有自己的编码，会还原成原来的字符（插件 1.1.1 起；旧版本保存的损坏内容，会在下次采集时就地修正） |
| fish | `- cmd:` 条目和它们的 `when:` 时间；转义字符会解码 |
| 其他 | 每行一条命令，没有时间 |

每一条记录包括用户、shell（也就是文件的格式）、文件、在文件里的位置和行号、文件里有时间时的时间，以及命令。
服务端会把文件里命令的顺序和已经保存的对比：shell 因为大小限制从文件开头删掉的命令，仍然保留；还在文件里的命令不会重复保存；
同一条命令输入两次就是两行（`entry_index` 从第一次采集开始计数）。如果命令是从别的位置删除的，比如使用了 bash 的 `erasedups`，
那么重新输入的、没有时间的命令无法和之前那条区分。

每次采集的上限：4 096 个进程、2 048 个文件、16 MiB 环境变量数据，进程和文件各 128 页
（超过时快照标为不完整，因此中断的进程也标为不完整）；50 000 条命令历史；单条命令超过 64 KiB 会截断
（这一条标为已截断）。大于 agent 4 MiB 读取上限的文件会跳过。每一页在 agent 上最多用 30 秒，整次采集最多 2 分钟。

### macOS 和 Windows

采集的也是这两类数据，由各自的采集程序完成，返回的数据格式相同，所以权限、脱敏、策略、搜索和导出都和上面一样。
它们默认不安装：在这类主机的 *环境变量* 和 *命令历史* 视图里，会提示你安装。

> 这些采集程序**还没有在真实主机上试过**。解析部分用 zsh、bash、fish 和 PowerShell 写出的文件测试过；
> 插件在 Linux 上的 agent 运行环境里运行过，当时用替代程序代替了 `ps` 和 PowerShell。还需要做的事见[检查清单](#真实主机上的检查清单)。

| | macOS | Windows |
|---|---|---|
| 进程 | 所有进程，包括参数和环境变量 | 只有 agent 自己，包括环境变量 |
| 变量的来源 | `/etc/paths`、`/etc/paths.d`；`/etc/profile`、`/etc/zshrc` 等；`/Library` 和 `~/Library/LaunchAgents` 里的 launchd 任务；root 和 `/Users` 里每个主目录的启动文件 | 注册表：整台机器、已登录的用户、服务使用的账号；*Documents* 里的 PowerShell 配置文件，也包括 OneDrive 里的 |
| 命令历史 | zsh（包括 `~/.zsh_sessions`）、bash 和 Linux 上的其他文件、PowerShell | PowerShell（PSReadLine），每个有提示符的程序一个文件 |
| 运行的程序 | `/bin/ps`，每页三次 | `powershell.exe`，一个固定的只读脚本，每页一次；采集命令历史时不运行任何程序 |

下面这些内容会比 Linux 上少：

- **macOS** 不允许查看受保护程序的环境变量，这样的进程会注明。`ps` 把变量打印在一行里，所以值里有空格时，只能猜测它在哪里结束。
  使用二进制格式、并且设置了变量的 launchd 任务，只在说明里列出名称，不读取内容。用 `launchctl setenv` 设置的变量不在任何文件里。
- **Windows** 没有能查看其他进程环境变量的命令。没有登录的用户，注册表没有加载。用户的值里如果有 `%NAME%`，会按保存的样子显示。
  PSReadLine 不保存时间，也不记录含有 `password`、`asplaintext`、`token`、`apikey` 或 `secret` 的行；`cmd.exe` 不保存历史。
  不读取 `C:\Users` 以外的配置文件。
- 如果 agent 不是以 root 运行（Windows 上则是 SYSTEM 或管理员），就只能看到它自己用户的内容。

#### 真实主机上的检查清单

先在 Mac 上做，再在 Windows 上做，agent 以 root 或 SYSTEM 运行：

1. 在主机页面打开 *环境变量*，安装它提示的插件；在 *命令历史* 里也这样做。
2. 打开一个新终端（zsh；Windows 上用 PowerShell），运行 `echo één 日本語`，然后输入一条多行的命令：
   `for i in 1 2; do`、`echo $i`、`done`，或者 `1..2 | % {`、`$_`、`}`。关闭终端。
3. 在 *命令历史* 里点击 *立即采集*。两条命令都应该各出现一次，字符没有损坏，第二条是一条记录，用户也正确。
4. 再次点击 *立即采集*。记录的数量应该没有增加。
5. 状态的 *未采集到* 下面，不应该有 agent 本来能读取的内容。
6. 设置一个变量：在 `~/.zshrc` 里写 `export CHECK_TOKEN="a b"`，或者运行 `setx CHECK_TOKEN "a b"`。
   在 *环境变量* 里点击 *立即采集*：*文件* 里应该有它，用户也正确。
7. macOS：用不是 Apple 自带的 `sleep`（比如 Homebrew 的 `gsleep`）运行 `CHECK_TOKEN=1 sleep 600`，采集，然后在 *进程* 里找到它。
   记下有多少个进程有变量，其他用户的进程有没有。Windows：只有 agent 这一个进程，应该能看到它的 `Path`。
8. 把项目的主机资产策略设为 `masked`：`CHECK_TOKEN` 应该显示为 `[redacted]`。
9. 记下在 *环境变量* 里点击 *立即采集* 要用多久，以及表格上方的说明里有什么消息。
10. 删除这个变量，写下系统版本和结果。

## SSH 审计

`com.platypus.sys-ssh-audit-linux`（#444）在 Linux 上采集：

- sshd 的版本；配置文件，以及它们的权限、所有者和哈希；每个明确写出的设置，以及它所在的文件和行（会跟踪 `Include` 和 `Match`）；
  对普通用户和对 root 实际生效的设置；
- 主机的公钥，以及主机私钥的权限和所有者；
- `/etc/passwd` 里的每个账号，或 `/home` 下的每个目录：authorized key（类型、长度、SHA256 指纹、注释、选项）；主目录、`~/.ssh`
  和其中私钥的权限和所有者，以及私钥有没有加密；`known_hosts` 的条目数；`~/.ssh/config` 里的主机。

**从不采集私钥**：对主机私钥只查看文件属性；对用户的密钥文件，最多在主机上读取前 512 字节，用来判断它有没有加密。

服务端对每次采集的数据应用自己的规则，并把发现的安全问题和审计一起保存。所以规则新增或修改后，要等主机下一次采集才能看到结果。
每个安全问题都有证据（`file:line` 或 `user:path:line`，最多 20 处，还有更多时在最后一行写明数量）、处理方法和可信度：

| 可信度 | 含义 |
|---|---|
| `high` | 由 `sshd -T` 或文件本身得出 |
| `medium` | `sshd -T` 失败了，根据配置文件推断；或者是在 `Match` 块里设置的 |
| `low` | 和 `medium` 一样，并且这个值是假定的默认值 |

关于算法的规则只检查 `sshd -T` 的输出。

| 检查项（`ssh_audit.…`） | 严重程度 |
|---|---|
| `permit_empty_passwords` | 严重；关闭了密码登录时为中 |
| `protocol_1` | 严重 |
| `root_password_login`、`strict_modes_off` | 高 |
| `config_file_permissions`、`private_key_in_config`、`weak_host_key`、`shared_host_key` | 高 |
| `host_private_key_permissions` | 高；只有某个组能读时为提示 |
| `weak_authorized_key` | 高 |
| `authorized_keys_permissions`、`ssh_dir_permissions`、`private_key_permissions` | 高；只有某个组有权访问时为中 |
| `password_authentication`、`hostbased_authentication`、`permit_user_environment`、`gateway_ports`、`login_grace_time_unlimited` | 中 |
| `home_dir_permissions`、`unencrypted_private_key` | 中 |
| `weak_ciphers`、`weak_kex`、`weak_macs`、`weak_signature_algorithms` | 中或低，取决于算法（`weak_macs` 还可能是提示） |
| `root_login` | 中；只能用密钥登录或只能运行指定命令时为提示 |
| `keyboard_interactive`、`max_auth_tries`、`permit_tunnel`、`x11_forwarding`、`log_level_quiet` | 低 |
| `cert_authority_without_principals`、`key_from_matches_everyone`、`key_sets_environment`、`unknown_key_option`、`invalid_key_lines` | 低 |
| `shared_authorized_key_users`（同一个密钥，用于一台主机的多个用户） | 低 |
| `shared_authorized_key_hosts`（同一个密钥，用于多台主机）、`external_key_sources`、`root_key_unrestricted` | 提示 |

`shared_host_key` 和 `shared_authorized_key_hosts` 会把这台主机和项目里其他没有归档的主机的最近一次审计对比。
它们在采集这台主机时计算，所以另一台主机要等自己下一次采集后，才会显示这个安全问题。

这些安全问题也算在 *安全* 里：主机的最新结果、检查项列表和数字标记，以及项目的列表和计数。它们都遵循同一条规则：

- 只有主机实际生效的策略会自动采集审计时，审计才算数。如果关闭了 `ssh_audit`，或者模式是 `disabled`，它的安全问题就不计入，
  安全扫描的 `ssh.config` 检查项照常显示，就像没有审计一样，即使手动点击过 *立即采集* 也是如此。
- 算数的审计会代替 `ssh.config` 的安全问题，除非它已经过时：采集时间比主机最近一次扫描开始的时间早 48 小时以上
  （环境变量默认采集间隔的两倍）。过时审计的安全问题和 `ssh.config` 的一起显示，这样即使采集程序被删除或一直失败，也不会遗漏。
  这个 48 小时不随采集间隔改变。
- 从未扫描过的主机，会用一个没有扫描 ID 和时间的结果来显示审计的安全问题；审计没有发现问题时，仍显示为从未扫描。

已经保存的扫描不会改变，按 ID 查看某次扫描时，看到的还是当时的内容。审计本身和它的采集时间，始终可以通过自己的路由读取。
查看安全问题需要 `hosts:read`；证据里从不包含命令。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/ssh-audit`（`limit`、`cursor`：账号） | `inventory:read` |
| `GET hosts/{hid}/ssh-keys`（`kind=authorized\|host`、`user`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/ssh-audit/refresh` | `inventory:refresh` |
| `GET inventory/ssh-keys/search`（`fingerprint`、`comment`、`kind`、`limit`、`cursor`，都可以不填） | `inventory:read` |

每页默认 50 行，最多 200 行；把 `next_cursor` 作为 `cursor` 传回，就能取下一页。配置、安全问题和警告随第一页账号一起返回。
没有 `inventory:secrets` 时，authorized key 前面每个选项的值（`command=`、`from=` 等），以及 sshd 设置 `ForceCommand`、
`AuthorizedKeysCommand`、`AuthorizedPrincipalsCommand`、`Subsystem` 和 `SetEnv` 的值都会脱敏；
策略是 `masked` 时，其中的机密信息对所有人都脱敏。

每次采集的上限：每个账号 2 000 个 authorized key，每台主机 20 000 个；其他数据每个账号 512 KiB，每台主机 16 MiB；400 页；
75 秒以后不再开始新的一页。一个账号达到上限后，会继续采集下一个账号。因为上限而没有采集的内容都会说明：
`incomplete`、`incomplete_reasons`、`missing_users`（前 1 000 个名称，`missing_users_total` 是总数），以及账号上的 `incomplete`。

如果主机上没有这个采集程序（主机是其他操作系统，或者服务端的插件包里没有它），这一类的状态里会有 `collector_missing: true`，
*立即采集* 返回 `409`，其他功能不受影响。

## 登录时间线

`com.platypus.sys-logins-linux`（#445）采集 Linux 主机的登录、退出、登录失败、sudo、su、开机和关机，类型名是 `auth_events`。来源有：

| 来源 | 内容 |
|---|---|
| `wtmp` | 登录、退出、开机、关机 |
| `btmp` | 登录失败 |
| `journal` | sshd、sudo 和 su 写的日志 |
| `auth_log`（`/var/log/auth.log`、`/var/log/secure`） | 内容相同，用于 journal 没有覆盖的时间 |
| `utmp` | 现在谁登录着；显示在汇总里，不在时间线里 |

轮转过的文件也会读取。只保存解析出来的字段，从不保存日志原文。systemd 较新的 `wtmpdb` 不读取。细节见
[COLLECTORS.md](plugins/COLLECTORS.md)。

### 保存什么、保存多久

主机第一次采集时，读取最近 30 天。以后每次从已保存的最新事件之前 65 分钟开始读取，以免漏掉写得较晚的记录，但只保存新的事件。
事件**永久保存**，每台主机的数量也没有上限，除非管理员设置了限制（[存储和清理](#存储和清理)）：
如果主机的 sshd 对互联网开放，一天就可能增加几万次登录失败。

时间以主机的时钟为准。时间在未来的事件也会保存，不影响之后的事件继续采集。

每次采集，每份日志最多读取 50 000 个事件，最新的先读（以前留下的每个缺口也各有同样多的限额）；最多 400 页；75 秒以后不再请求新的一页。
每份日志都分到一部分时间，所以大量的登录失败不会让其他日志没有时间读取。因为上限或错误而没有读到的部分成为一个**缺口**：
之后的采集从上次停下的地方继续，先补最新的缺口。如果找不到那个位置了（日志已经被轮转删除），或者一份日志有超过八个缺口
（这时最旧的两个会合并成一个），缺口就一直留着。如果 sshd 的日志超过了限额，剩下的部分会先不管登录失败再读一遍，然后才去补缺口：
登录成功和 sudo 优先。这需要采集程序 1.1.0 版。还没有补上的缺口列在状态的 `warnings` 和 `coverage` 里。

### 覆盖范围

`coverage` 说明时间线从什么时候起是完整的。它随主机时间线的第一页、汇总和刷新的结果一起返回：

- `complete_from_unix` 到 `complete_to_unix`：这段时间里，日志里有的事件都已经保存。如果某份日志没有说明自己最早到什么时候，
  就没有这两个值，比如 agent 只能读取 journal 的一部分。起点总是在所有缺口之后、在按保留时间删除的内容之后，
  也不会早于日志里最旧的记录。空的日志从第一次发现它是空的时候起，算作完整。
- `sources`：每个文件或 journal 能不能读取、为什么不能，每份日志也有同样的说明。从来没有读到过的日志列在这里，但不影响上面的结果：
  没有 `btmp` 的主机，登录失败只来自 journal。
- `gaps`：下次采集会从这里继续的，带有 `open: true`。

有两种情况看不出来：两个带日期的文件之间少了一个，以及入侵者删除了记录。

### 两份日志里的同一个事件

sshd 会把一次登录同时写进 `wtmp` 和 journal。这样的记录显示为一个事件，`sources` 里列出两个来源。判断的规则是：
主机、类型、用户和地址都相同（sudo 和 su 还要目标用户和命令相同），来源不同，时间相差不超过 5 秒。有多条符合时，取时间最近的。
一条记录对应另一个来源的一条记录；如果它自己代表多次（`count`，来自“message repeated 5 times”这样的日志），就对应同样多条。

规则只在保存记录时应用一次：后到的记录标为先到那条的重复，两条都保留。所以翻页时，即使有新事件加入，也不会重复或漏掉事件。
用 `source` 筛选会列出那份日志的所有记录，属于另一个事件的记录带有 `duplicate_of`。如果一份日志里用户或地址的写法不同
（比如 `wtmp` 里的名称被截断），两条都会显示。

登录事件上的 `session` 说明会话什么时候结束、怎样结束：`logout`（`wtmp` 里同一个终端的下一条记录）、
`session_closed`（由同一个 sshd 进程关闭），或者机器先停了，则是 `boot` 或 `shutdown`。会话还没有结束时没有这个字段；
没有退出记录、终端就被再次使用时，也没有。

### 可能是密码的用户名

有人会把密码输到用户名的位置，而 sshd 会把它写进日志。如果失败的尝试（`login_failed`、`invalid_user`、`login_denied`、
`max_attempts`、`disconnect`、`pam_auth_failed`）里的名称不是主机上已知的账号，那么没有 `inventory:secrets` 的调用者看到的是
`[redacted]`，并带有 `user_hidden: true`。这样的调用者用 `user` 筛选也找不到它，汇总里只有数量（`hidden_name_failures`）。
来自 LDAP 或 SSSD 的账号不在 `/etc/passwd` 里，所以它们登录失败时名称也会隐藏。其他各种事件里的名称都是账号，总会显示。
搜索的用户名不会写进活动日志，只记为 `user_query`。

sudo 和 su 的命令和命令历史一样处理：有 `inventory:history` 的人看到的就是原始记录；策略是 `masked` 时，其中的机密信息对所有人都脱敏。

### API

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/auth-events`（筛选条件、`limit`、`cursor`） | `inventory:history` |
| `GET hosts/{hid}/auth-events/summary`（`days`：默认 30，最大 365） | `inventory:history` |
| `POST hosts/{hid}/auth-events/refresh` | `inventory:refresh` |
| `GET inventory/auth-events/search`（筛选条件、`host`、`fingerprint`、`limit`、`cursor`） | `inventory:history` |
| `GET inventory/auth-events/export`（和搜索一样，`format=csv\|json`） | `inventory:history` |

筛选条件：`kind`、`result`（`success` 或 `failure`）、`user`、`remote`（地址或主机名）和 `source` 必须完全相同；
`since` 和 `until` 是 Unix 秒，包括这两个时间本身。每页默认 50 个事件，最多 200 个，最新的在前；把 `next_cursor` 作为 `cursor` 传回，就能取下一页。
一次最多导出 10 000 行；`X-Inventory-Truncated: true` 说明还有更多，用 `X-Inventory-Next-Cursor` 可以接着导出。
搜索和导出不包括已归档的主机。

汇总包括：每天（UTC）每种事件的数量；登录失败最多的十个地址和十个名称；上次采集时谁登录着（`sessions`，最多 500 个，不知道时为 `null`）；
最多 100 个用户的最近一次登录；以及 `coverage`。

在 [SSH 审计](#ssh-审计)的密钥列表里，如果调用者还有 `inventory:history`，authorized key 会带有 `last_login`：
最近一次有人用它登录这台主机（`host_us`）和登录项目里任何主机（`project_us`）的时间。如果已保存的事件里都没有这个密钥的指纹，
两个值都没有。sshd 从 `LogLevel INFO` 起才在日志里记录指纹，所以在断定某个密钥没有人用之前，请先看覆盖范围。

主机上没有采集程序时，和 [SSH 审计](#ssh-审计)一样处理：`collector_missing: true`，*立即采集* 返回 `409`。

## 自启动项

`com.platypus.sys-autostart-linux`（#443）采集 Linux 主机上会自动启动的内容，以及 sudo 允许做什么，类型名是 `autostart`。
每台 Linux 主机都会安装它。

| 类型 | 读取的位置 |
|---|---|
| `cron` | `/etc/crontab`、`/etc/cron.d`、每个用户的 crontab、`/etc/cron.{hourly,daily,weekly,monthly}`、`/etc/anacrontab` |
| `at` | `/var/spool/cron/atjobs` 和 `/var/spool/at` 里的队列 |
| `systemd` | 系统和用户的 service、timer、socket 和 path 单元文件，以及它们的 drop-in |
| `init` | `/etc/rc.local`，以及 `/etc/init.d` 和 `/etc/rc?.d` 里指向它的链接 |
| `preload` | `/etc/ld.so.preload`：glibc 会加载到每个程序里的库 |
| `shell` | bash、zsh 和 X 会话的启动文件，在 `/etc` 和每个主目录里 |
| `ssh` | `/etc/ssh/sshrc`、`~/.ssh/rc` |
| `desktop` | `/etc/xdg/autostart`、`~/.config/autostart` |
| `sudo` | `/etc/sudoers`、`/etc/sudoers.d` |

**脚本和启动文件的内容不会离开主机。** 对于 `shell`、`init` 和 `ssh` 条目，以及 `cron.daily` 等目录里的脚本，
服务端只得到路径、所有者、权限、时间和大小，以及可疑的行号和原因。视图里有链接，可以在 *文件* 里打开它，读取时照常需要 `files:read`。
下面这些也不采集：和 at 任务一起保存的环境变量、单元里的 `Environment=`、crontab 里的变量，以及 sudoers 里 `Defaults` 的值。
无法解析的行，只报告行号。

systemd 单元只有在会被某个东西启动，或者不在软件包的目录里时，才会列出来。来自软件包但没有东西启动的单元、被屏蔽（mask）的单元，
以及已经被单元代替的 init 脚本，只统计数量（`counts`）。

**不检查的内容**：PAM、udev 规则、内核模块、`inittab`、临时的 systemd 单元，以及软件包管理器、网络管理器和 git 的钩子。
没有发现安全问题，不能证明这些地方没有藏东西。安全扫描会对比内核的几份进程和模块列表（`integrity` 检查项），
报告其中某一份里缺少的内容；如果在所有列表里都隐藏了，就发现不了。

*服务* 和 *计划任务* 没有变化：它们当场向主机查询，在服务里还可以启动和停止单元。自启动项显示的是上次采集的结果，主机离线时也能查看。
这几个视图互相有链接。

| 检查项（`autostart.…`） | 严重程度 |
|---|---|
| `reverse_shell` | 严重 |
| `writable_by_everyone`、`owned_by_other` | 高 |
| `download_and_run`、`encoded_command`、`runs_from_temp`、`preload` | 高 |
| `sudo_all_without_password`、`sudo_everyone` | 高 |
| `writable_by_group`、`root_runs_from_home`、`hidden_path`、`sudo_no_authentication` | 中 |
| `sudo_command_without_password`、`sudo_negated_command` | 低 |
| `other`（采集程序比服务端新，服务端不认识的风险标记） | 低 |

根据命令或脚本的内容得出的结论，可信度是 `medium`：它实际做的事可能和看起来不一样。`/etc/cron.d/platypus-agent`
会下载并启动 agent，所以这一项只算 `info`。`owned_by_other` 需要 agent 能报告文件的所有者；不能报告时，会有 `owners_missing`。

这些安全问题也算在 *安全* 里，规则和 [SSH 审计](#ssh-审计)的一样：只有策略自动采集这一类时才算数，出现新的可能产生[告警](alerts.md)。
它们不代替安全扫描的任何检查项。证据只有位置，从不包含命令。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/autostart`（安全问题、数量、警告） | `inventory:read` |
| `GET hosts/{hid}/autostart/entries`（`kind`，可以重复；`scope`、`user`、`flag`、`flagged=true`、`q`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/autostart/refresh` | `inventory:refresh` |

每页默认 50 条，最多 200 条。没有 `inventory:secrets` 时，所有命令都会脱敏；策略是 `masked` 时，其中的机密信息对所有人都脱敏。
只要有内容被脱敏，`q` 就只搜索名称、路径和用户（`commands_searched: false`），所以不能靠搜索猜出隐藏的命令。
目前不能在项目的所有主机里搜索自启动项。

每次采集的上限：20 000 条，其中来自一个用户自己文件的最多 2 000 条；2 000 条警告；32 MiB；400 页；75 秒以后不再开始新的一页。
因为上限或文件无法读取而缺少的内容，写在 `incomplete_reasons` 和 `warnings` 里，其余的照常采集。
主机上没有采集程序时，和 [SSH 审计](#ssh-审计)一样处理。

