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

## 容器

`com.platypus.sys-containers-linux`（#446）采集 Linux 主机上的容器和镜像，类型名是 `containers`。每台 Linux 主机都会安装它。

| 运行时 | 查询方式 | 测试过的版本 |
|---|---|---|
| Docker | `docker`，通过 `/var/run/docker.sock` | 29.10 |
| Podman | `podman` | 4.9 |
| Kubernetes 里的 containerd 和 CRI-O | `crictl` | containerd 2.4；CRI-O 没有测试 |

每个运行时都有一个 `status`：`ok`、`missing`（没有安装它的命令，或者这个命令实际指向列表里的另一个运行时）、
`stopped`（没有响应；或者因为查询可能会启动它，所以没有查询）、`denied`（运行 agent 的用户没有权限查询）或 `error`，并附有 `message`。
除了 `ok` 和 `missing`，其他状态都会把这次采集标为 `incomplete`，所以空的列表不会被误认为主机上没有容器。
列表里是上次采集的内容：运行时没有响应时，它的容器会从列表里消失，并在那里写明原因。

**在主机上就去掉的内容**：环境变量，包括名称；健康检查；日志选项；标签（label）的值，但保留 Compose 的项目和服务，以及 Kubernetes 的 pod。
镜像仓库的设置和凭据不会查询。

**不包括**：其他用户不以 root 运行的容器（Docker 或 Podman）；Kubernetes 以外的 containerd（`nerdctl`）；LXC；
以及不在 `/usr/bin` 和 `/usr/local/bin` 里的 `crictl`，比如 RKE2 自带的。如果 socket 不在常见的位置，`crictl` 只有通过
`/etc/crictl.yaml` 才能找到它；有 `crictl` 但没有容器服务的主机，状态是 `stopped`。在从来没有用过 `podman` 的地方运行它，
它会创建自己的存储目录。

### 采集不会启动任何东西

运行 `systemctl stop docker` 之后，systemd 通常仍在监听 Docker 的 socket。只要有人连接，它就会启动 Docker，
所有设置为总是重启的容器也会跟着启动。所以采集程序在运行每条命令之前，都会先检查：

| 命令 | 什么时候运行 |
|---|---|
| `docker` | `/run/docker.pid` 或 `/var/snap/docker/current/run/docker.pid` 指向一个正在运行、名为 `dockerd` 的进程 |
| `podman` | 总是运行：它不查询任何服务，所以有没有 `podman.socket` 都没关系 |
| `crictl` | `/etc/crictl.yaml` 里的 `runtime-endpoint` 不是 cri-dockerd 的，或者不存在 `/run/cri-dockerd.sock` |

其他情况下只运行 `--version`，它不连接任何东西。没有查询的 Docker 状态是 `stopped`，消息里写明检查了哪些文件、每个文件有什么问题。
**如果 Docker 用别的 `--pidfile` 运行，也会报告成这样**，它的容器不会列出来。对 `crictl` 有限制，是因为没有配置 endpoint 时，
它会依次尝试 containerd、CRI-O 和 cri-dockerd，而 cri-dockerd 的 `cri-docker.socket` 和 Docker 的一样会启动服务，还会去查询 Docker。
这时它的状态是 `missing`，因为那些容器在 Docker 自己的列表里已经有了。containerd 和 CRI-O 没有这样的 socket。
snap 版 Docker 的 PID 文件位置没有在真实主机上验证过。

### 采集程序可以运行什么

它只能读取上面这些文件，并且对 `docker`、`podman` 和 `crictl` 有 `exec` 权限。它只用这些命令读取信息
（`--version`、`info`、`version`、`ps`、`inspect`、`image ls`、`image inspect`、`images`）；参数是写死在插件里的，
后面最多加上 ID，而 ID 必须是 64 位十六进制数字。不管是调用者还是采集到的内容，都不能变成别的参数。

agent 只检查插件运行的是哪个命令，不检查参数。能运行这些命令的人就控制了容器运行时，可以启动一个完全控制主机的容器。
这个权限有多大，取决于运行 agent 的用户：

| 运行 agent 的用户 | 能看到什么 | 这个权限相当于 |
|---|---|---|
| root | Docker 的所有容器、root 的 Podman 容器、Kubernetes 的容器 | root，而 agent 本来就是 root |
| `docker` 组里的用户 | Docker 的容器；Podman 只有自己的 | 主机上的 root |
| 其他用户 | Podman 只有自己的，并标为不完整；Docker 是 `denied` | 这个用户 |

可以用策略关闭这项采集（`collect.containers`，或模式 `disabled`）。这不会删除插件，也不会收回它的权限。

### 安全问题

| 检查项（`containers.…`） | 严重程度 |
|---|---|
| `docker_api_without_tls` | 严重 |
| `privileged`、`runtime_socket` | 高 |
| `sensitive_mount` | 可写时为高；挂载的是这类目录下面的内容，或者只读时为中 |
| `dangerous_capability` | `ALL`、`SYS_ADMIN`、`SYS_MODULE`、`SYS_RAWIO` 为高，其他为中 |
| `host_pid`、`host_network`、`confinement_off` | 中 |
| `host_device` | 磁盘和内存为中，其他为低 |
| `host_ipc`、`net_admin` | 低 |

容器没有运行时，降低一级。容器里用 root 运行、根文件系统可写、命名卷，以及 Kubernetes 没有设置 seccomp 配置，只显示，不评级。
这些安全问题也算在 *安全* 里，规则和 [SSH 审计](#ssh-审计)的一样。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/containers`（运行时、安全问题、数量、警告） | `inventory:read` |
| `GET hosts/{hid}/containers/list`（`runtime`、`state`、`flag`、`flagged=true`、`q`、`limit`、`cursor`） | `inventory:read` |
| `GET hosts/{hid}/containers/images`（`runtime`；`use`：`used`、`unused` 或 `dangling`；`q`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/containers/refresh` | `inventory:refresh` |

每页默认 50 行，最多 200 行。命令的脱敏方式和[自启动项](#自启动项)一样，脱敏的命令不能搜索。

每次采集的上限：5 000 个容器、5 000 个镜像、2 000 条警告、32 MiB、400 页，75 秒以后不再开始新的一页；一条命令最多 10 秒、8 MiB。
因为上限而缺少的内容写在 `incomplete_reasons` 里。如果某个容器无法查看，会有一条警告，其他容器不受影响。

## 凭据文件

`com.platypus.sys-credential-files-linux`（#478）查找各种工具存放凭据的文件，并说明谁能读取或修改它们，类型名是 `credential_files`。
每台 Linux 主机都会安装它。

**不会打开任何凭据文件。** 采集程序会读取 `/etc/passwd`；对其他文件，只查询所有者、权限、大小和时间。它根据路径认出凭据，
所以不知道文件里是不是真的有凭据，也不知道凭据还有没有效。agent 没有只允许查询这些属性的权限：对这些路径有 `fs.read`，就可以打开它们。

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

所有路径都写在插件的[清单](../../examples/plugins/system/sys-credential-files-linux/plugin.yaml)里：每个文件写明名称，
通往文件的每一级目录也写明，但不包括目录里的其他内容。空文件只统计数量，不列出来。有些文件光看名称不能确定里面有凭据，比如 `.npmrc`，
这样的文件带有 `certain: false`。

| 检查项（`credential_files.…`） | 严重程度 |
|---|---|
| `readable_by_everyone` | 高；不是 `certain` 时为中 |
| `writable_by_everyone`（文件本身，或者没有 sticky 位的上级目录） | 高 |
| `owned_by_other`（在主目录里，所有者既不是这个用户，也不是 root） | 高 |
| `writable_by_group` | 中 |
| `readable_by_group` | 中；如果是服务的组（gid 小于 1000），为低 |
| `owner_has_no_account`（`/etc/passwd` 里没有这个 uid 的账号） | 中 |
| `protected_by_directory_only`（文件对所有人开放，但所在的目录不开放；只针对 `certain` 的文件） | 低 |

文件对所有人开放、但目录不开放时，别人其实访问不到它，所以判断时会考虑每一级上级目录的权限。只要有一级不清楚，可信度就是中。
组既不是 root 的，也不是所有者自己的，才计算在内。这些安全问题也算在 *安全* 里，规则和 [SSH 审计](#ssh-审计)的一样。

**和其他审计的区别**：`sys-config-audit` 在有人要求时打开文件，在里面查找机密信息；这里每天检查谁能访问这些文件。
SSH 密钥在 [SSH 审计](#ssh-审计)里。

**不包括**：其他名称和位置的文件、更深目录里的 `.env` 文件、访问控制列表（ACL）、容器里的文件、密钥环、云主机的元数据服务，
以及主目录是 `/` 的账号的主目录。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/credential-files`（安全问题、数量、警告） | `inventory:read` |
| `GET hosts/{hid}/credential-files/files`（`type`、`user`、`flag`、`flagged=true`、`q`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/credential-files/refresh` | `inventory:refresh` |

每页默认 50 行，最多 200 行。不做任何脱敏，因为里面没有机密信息。每次采集的上限：20 000 个文件，一个账号 500 个；
一个目录 1 000 个条目；2 000 条警告；32 MiB；400 页；75 秒以后不再开始新的一页。

## 网络安全

`com.platypus.sys-net-security-linux`（#477）采集主机上有什么可以被访问到、由什么过滤、向谁查询 DNS，以及主机上的 TLS 证书，
类型名是 `network_security`。每台 Linux 主机都会安装它。

**不扫描，不查询 DNS，也不连接任何东西。** 采集程序只读取文件和 `/proc`；所有路径都在它的
[清单](../../examples/plugins/system/sys-net-security-linux/plugin.yaml)里。

| 类型 | 内容 | 来源 |
|---|---|---|
| `listener` | 正在监听的 TCP socket，以及没有对端的 UDP socket：地址、端口、谁能访问这个地址（`scope`）、程序及其用户和 systemd 服务（不包括参数），以及这个端口通常的用途 | `/proc/net`、`/proc/<pid>/{fd,status,cgroup}` |
| `firewall` | 对每个地址族，没有规则允许的入站流量会怎样处理：`default_deny`、`partial`、`open`、`no_tool` 或 `unknown` | `nft` 和 `iptables-save`，通过 `sys-firewall-linux` 的方法 `firewall_state` |
| `resolver`、`resolver_file`、`setting` | 使用的 DNS 服务器、指定它们的文件和谁能修改这些文件、搜索域、DNSSEC 和 DNS over TLS；如果 `resolv.conf` 指向 systemd-resolved，还包括它使用的服务器 | `/etc/resolv.conf`、`/run/systemd/resolve/resolv.conf`、`/etc/systemd/resolved.conf` 和 `.d` |
| `certificate` | 主体、名称、颁发者、有效期、密钥和签名 | `/etc/ssl`、`/etc/ssl/certs`、`/etc/pki/tls/certs`、`/etc/nginx/{ssl,certs}`、`/etc/{apache2,httpd}/ssl` 和 `/etc/haproxy/certs` 里每个 `.pem`、`.crt` 和 `.cer` 文件的第一个证书，`/etc/kubernetes/pki` 里每个 `.crt` 的第一个证书，以及 `/etc/letsencrypt/live` 里每个名称的第一个证书 |

`.pem` 文件里，证书旁边可能还有私钥。采集程序会读取这样的文件，但只发送第一个证书；服务端只保存上表里的内容，不保存证书本身。
系统信任的证书颁发机构只统计数量，不列出来。

| 检查项（`network_security.…`） | 严重程度 |
|---|---|
| `data_service_exposed`（Docker API、Redis、Memcached、MongoDB、Elasticsearch、etcd、CouchDB、ZooKeeper 或只读 kubelet 的端口） | 高；有 `default_deny` 时为中 |
| `database_exposed`（MySQL、PostgreSQL、SQL Server、Oracle、Cassandra） | 中；有 `default_deny` 时为低 |
| `cleartext_service_exposed`（Telnet、FTP、TFTP、rsh、rlogin、rexec） | 中；有 `default_deny` 时为低 |
| `no_firewall`（什么都不拦截，并且有外部可以访问的监听端口） | 中 |
| `ipv6_not_filtered`（只有 IPv4 是 `default_deny`，而主机有公网 IPv6 地址） | 中 |
| `firewall_allows_the_rest`（`partial`，并且有外部可以访问的监听端口） | 低 |
| `certificate_expired` | 中 |
| `certificate_expires_soon`（剩余时间不到有效期的四分之一，并且不超过 30 天） | 低；剩 14 天起为中 |
| `weak_certificate`（RSA 少于 2048 位，或者由别的证书用 MD5 或 SHA-1 签名） | 中 |
| `resolver_file_writable`（所有用户都能修改） | 高 |
| `resolver_unknown`（使用的公共 DNS 服务器不是知名的那些） | 低 |

*对外暴露* 是指监听所有地址、公网地址或私有地址。端口只能说明那里通常运行什么，所以这几项的可信度是中。
Docker 发布的端口不经过入站规则，所以 `default_deny` 不会降低它们的严重程度。证书有没有过期，在每次采集时判断。
这些安全问题也算在 *安全* 里，规则和 [SSH 审计](#ssh-审计)的一样。

**不包括**：主机以外的防火墙，比如安全组；某个端口有没有规则允许；其他网络命名空间，所以看不到容器里没有发布端口的服务；
`iptables-save` 是 nftables 版本时，iptables-legacy 的规则；其他位置的证书、二进制格式的证书、Java 和 PKCS #12 证书库里的证书，
以及证书有没有在使用。agent 不是以 root 运行时，不知道端口属于哪个程序，也不知道防火墙的情况。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/network-security`（安全问题、数量、警告） | `inventory:read` |
| `GET hosts/{hid}/network-security/items`（`type`、`flag`、`flagged=true`、`q`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/network-security/refresh` | `inventory:refresh` |

每页默认 50 行，最多 200 行。每次采集的上限：5 000 项；2 000 个监听端口；一个文件里 50 个 DNS 服务器；一个目录 1 000 个条目；
查找程序时检查 50 000 个打开的文件；每个文件 256 KiB；2 000 条警告；32 MiB；400 页；75 秒以后不再开始新的一页。

## 更新和软件包信任

`com.platypus.sys-pkg-audit-linux`（#451）采集主机的软件包落后多少、这个结论有多旧，以及软件包管理器信任谁，类型名是 `package_audit`。
每台 Linux 主机都会安装它，支持 apt、dnf、yum、zypper、pacman 和 apk。

**不刷新、不安装，也不连接任何东西。** 所以这些数字和主机上的软件包列表一样旧，视图里会写明有多旧。采集程序只读取文件，所有路径都在它的
[清单](../../examples/plugins/system/sys-pkg-audit-linux/plugin.yaml)里。软件包管理器的信息来自 `sys-pkg-linux` 1.2.0 或更新版本的方法
`pending_updates`。没有它时，更新的情况是 *未知*，其他内容仍会保留。

| 类型 | 内容 |
|---|---|
| `updates` | 有多少更新和安全更新待安装，以及列表是什么时候刷新的（以正在使用的列表里最旧的为准） |
| `automatic_updates` | 主机自动安装更新（`on`）、只检查不安装（`lists_only`）、两者都不做（`off`），还是 `not_known`，以及相关的设置 |
| `restart` | 系统要求重启，或者已安装的内核比正在运行的新时，是 `needed`；否则是 `not_needed`；无法判断时是 `not_known`，比如在容器里 |
| `update` | 软件包、已安装和可用的版本、软件源、是否修复安全漏洞（`yes`、`no`、`not_marked`），以及发行版提供时的严重程度和安全公告 |
| `patch` | 使用 zypper 时的安全补丁 |
| `repository` | 名称、地址、是否启用、来自它的软件包是否必须有签名，以及它限定使用哪些密钥。地址里的登录信息不会离开主机，只报告有没有 |
| `key` | 受信任的公钥：指纹、名称、文件，以及是否适用于所有软件源。指纹由服务端计算，服务端不保存密钥 |
| `file` | root 以外的用户可以修改的软件源文件或密钥文件 |
| `file_check` | 上次[检查已安装的文件](#被改动的程序和库)：什么时候检查、多少个不一致、多少个无法读取 |
| `changed_file` | 当时不一致的程序或库，只列前 200 个 |

**未知不等于没有。** 不知道的数字不会出现在 API 里，视图里显示 *未知*，并写明原因：

| | 安全更新 |
|---|---|
| apt | 来自名称以 `-security` 结尾的 suite 的更新；其他厂商软件源的更新算作*未标明* |
| dnf、yum | 根据安全公告判断；没有安全公告的软件源算作*未标明*。RHEL 7 上的 yum 不提供这个信息 |
| zypper | 类别为 `security` 的补丁 |
| pacman、apk | 总是未知，因为它们不标明哪些是安全更新；没有任何待安装的更新时除外 |

| 检查项（`package_audit.…`） | 严重程度 |
|---|---|
| `repository_writable`（root 以外的用户可以修改软件源文件或密钥文件） | 高 |
| `repository_not_signed`（正在使用的软件源，不检查软件包的签名） | 使用明文 HTTP 时为高，否则为中 |
| `security_updates_pending` | 中 |
| `lists_outdated` | 7 天起为低，30 天起为中 |
| `restart_needed` | 中 |
| `repository_over_http`（有签名，但使用明文 HTTP） | 低 |
| `files_changed`（上次检查时，有程序或库和软件包里的不一致） | 中 |

没有自动更新，以及有适用于所有软件源的密钥，只显示，不评级。这些安全问题也算在 *安全* 里，规则和 [SSH 审计](#ssh-审计)的一样。

### 被改动的程序和库

点击 **检查文件**，软件包管理器会把每个已安装的文件和它数据库里的校验和对比（`dpkg --verify`、`rpm -Va`、`pacman -Qkk`、
`apk audit --system`）。这要读取所有这些文件，所以不包括在采集里，只在有人要求时运行。小型主机用了不到 5 秒，
一台有 838 个软件包的主机用了 26 秒。

- 只有 `bin`、`sbin`、`lib*`、`opt` 和 `boot` 下面的**内容**变化才算。配置、文档、权限、时间和缺少的文件都不算。
- 常见的原因没有危险：定制过的镜像，或者会修改软件包文件的软件。所以严重程度是中，不会产生告警。
- 结果和它的检查时间会保留到下次检查，采集不会改变它。检查失败或超过 80 秒时，什么也不保存。所以只有一次没有发现改动的检查，才能结束这个安全问题。
- agent 不是以 root 运行时，不能读取所有文件。有多少个读不到，会显示出来。
- **没有发现改动不能证明没有问题**：有 root 权限的人也能修改软件包数据库。不是由软件包安装的文件不检查。

它需要 `sys-pkg-linux` 1.2.0 或更新的版本。[巡检](inspections.md#检查项)的 `changed_files` 可以根据上次检查的结果来判断。

**不包括**：刷新列表之后才发布的更新；按版本判断的已知漏洞（CVE）；仍在使用旧库的服务；Snap、Flatpak、pip、npm 和容器镜像；
这个发行版版本是否还有更新支持；已吊销或过期的密钥。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/package-audit`（安全问题、数量、警告） | `inventory:read` |
| `GET hosts/{hid}/package-audit/items`（`type`、`flag`、`flagged=true`、`q`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/package-audit/refresh` | `inventory:refresh` |
| `POST hosts/{hid}/package-audit/check-files` | `inventory:refresh` |

每页默认 50 行，最多 200 行。每次采集的上限：5 000 项；2 000 个更新（总数会全部统计）；500 个软件源；500 个密钥；2 000 条警告；32 MiB；
75 秒以后不再开始新的一页。软件包管理器最晚要在采集时间结束前 10 秒完成，最多用 90 秒。

## 网络

网络视图显示主机**现在**监听哪些端口；在 Linux 上，还显示每个端口背后的进程，以及它的用户、systemd 服务和容器（#447）。
每次都直接从主机读取，不保存。所以策略里没有它的开关，主机离线时也看不到任何内容。

![一台主机的网络视图：每个打开的端口，以及进程、用户、服务和容器](../screenshots/host-network.png)

- 每个协议、地址和端口占一行。多个进程共用一个 socket 时，只列出父进程没有这个 socket 的进程，最多 5 个：
  比如 nginx 的主进程，而不是工作进程。`processes` 是总数。
- **可访问范围** 说明 socket 绑定在什么地址上，不考虑防火墙。
- 没有对端的 UDP socket 会列出来，和 `ss -lu` 一样，其中也包括客户端临时使用的。如果端口在内核自动分配的范围内
  （`/proc/sys/net/ipv4/ip_local_port_range`），并且有进程在用，就标为 **UDP 客户端**（`client_port`）。
  服务如果设置了这个范围里的端口，也会这样标记。
- 服务的位置显示 **登录会话**，说明它是有人手动启动的。
- Docker 发布的端口属于 `docker-proxy`；容器是按端口在上次的[容器采集](#容器)里找到的。
- 命令行遵循主机的[策略](#策略)：`masked` 会对机密信息脱敏。
- **未找到**：agent 能看到的进程都没有这个 socket。agent 不是以 root 运行时，只能看到自己用户的进程；视图里会写明有多少个进程无法查看。

`GET hosts/{hid}/listeners`（`port`；`exposure`：`loopback`、`any`、`address`）需要 `rpc:invoke`，要看到容器名还需要 `inventory:read`。

使用的插件是 `com.platypus.sys-net-linux` 1.1.0 或更新的版本。更旧的版本，以及 macOS 和 Windows 的插件，只列出端口，没有进程
（`owners_supported` 为 false）。它最多检查 50 000 个打开的文件，先检查每个进程编号最小的 256 个；如果在这里停下了，
`owners_limited` 会说明。一台有 1 000 个进程、210 000 个打开的文件的主机用了 9 秒。

**不包括**：其他网络命名空间里的 socket，比如容器没有发布的端口；只由防火墙转发的端口（不使用 `userland-proxy` 的 Docker、
Kubernetes 的 NodePort）；Unix socket 和原始 socket。

## 硬件

`com.platypus.sys-hardware-linux`（#449）采集主机的硬件组成、内核模块，以及硬件和内核是否正常，类型名是 `hardware`。
每台 Linux 主机都会安装它。它读取文件，大多在 `/proc` 和 `/sys` 下面；磁盘的状况用一条命令查询，见[磁盘健康](#磁盘健康)。

| 类型 | 内容 |
|---|---|
| `boot` | 什么时候启动、使用哪个内核和命令行、已安装的内核、是否等待重启、崩溃转储、内核被什么标记为 tainted、因内存不足而被结束的程序 |
| `cpu` | 型号、插槽、核心、线程、微码，以及内核对每个已知漏洞的说明 |
| `memory`、`node`、`dimm` | 内存和 swap、ECC 统计到的错误；每个 NUMA 节点；每个内存插槽的大小、类型、速度和部件号 |
| `system` | 厂商、型号、主板、固件、序列号、UUID |
| `pci`、`usb` | 每个设备的 ID 和驱动；主机上有 `pci.ids` 和 `usb.ids` 时还有名称 |
| `array` | 内核的 RAID（md）、使用多个设备的 Btrfs 和 ZFS 池：状态、缺少的磁盘；md 和 Btrfs 还有每块磁盘；md 还有重建或校验的进度 |
| `disk` | 块设备的型号、大小、状态、分区、软件 RAID 缺少的磁盘，以及[磁盘自己报告的状况](#磁盘健康) |
| `module` | 已加载的内核模块的大小、使用者、参数和标记 |

| 检查项（`hardware.…`） | 严重程度 |
|---|---|
| `disk_failing`（磁盘报告自己即将损坏，NVMe 磁盘发出警告，或者备用块低于下限） | 严重 |
| `disk_unreadable_sectors`（有扇区无法读取，或等待重新读取；属性 197 和 198） | 高 |
| `disk_media_errors`（NVMe 磁盘无法纠正的错误，数量增加时） | 高 |
| `memory_uncorrected`（ECC 无法纠正的内存错误） | 高 |
| `raid_degraded`（软件 RAID 缺少磁盘或已损坏） | 高 |
| `pool_degraded`（Btrfs 文件系统缺少设备，或者 ZFS 池不是 `ONLINE`） | 高 |
| `disk_offline`（内核让磁盘离线了） | 高 |
| `machine_check`、`kernel_oops`（启动以来处理器或内核出过错） | 高 |
| `memory_corrected` | 中 |
| `crash_dump`（在 `/sys/fs/pstore` 或 `/var/crash` 里） | 中 |
| `cpu_vulnerable` | 中 |
| `disk_reallocated_sectors`（已替换的扇区，属性 5，数量增加时） | 中 |
| `disk_worn`（写入量超过设计寿命的 100 %） | 中 |
| `oom_kills` | 低 |
| `raid_rebuilding`（包括进度；正在进行的校验不算） | 低 |
| `disk_cable_errors`（属性 199，数量增加时） | 低 |
| `disk_hot`（温度高于磁盘自己给出的上限） | 低 |
| `reboot_pending` | 低 |
| `module_unsigned` | 低 |

**这些检查的是健康状况，不是安全。** 它们显示在 *硬件* 视图和项目的[故障](#故障)里，不在 *安全* 里，也不计入安全问题的数量和数字标记。
[主机健康](alerts.md#规则)规则会为每个出问题的部件产生一条告警。

**谁能看到序列号。** 系统、主板、机箱、内存条、磁盘和 USB 设备的序列号，UUID，内核模块参数的值，以及内核命令行，都需要 `inventory:secrets`，
并受主机[策略](#策略)的限制；没有这个权限的人只能看到它们存在。不管是谁，筛选和搜索都不会查找这些内容。
如果参数的名称像是密码，它的值从不离开主机。

**和其他视图的关系。** 这个视图的 *内核* 标签页里还有主机以前的启动记录，来自[登录时间线](#登录时间线)（`inventory:history`）；
以及内核的警告和错误，在你要求时从 journal 读取（`rpc:invoke`），不保存。如果日志会记录关机，那么之前没有关机记录的启动会标出来：
可能是崩溃、断电或强制重启。文件系统的空间在 *磁盘* 里。

**运行 agent 的用户能读到什么。** 读取序列号、内存条和崩溃转储需要 root，磁盘健康也需要。虚拟机看到的是虚拟化平台提供给它的内容。
容器看到的是它所在机器的硬件，视图里会注明。

### 磁盘健康

插件对每块磁盘运行 `smartctl --json=c -H -A -i -n standby DEVICE`，不运行其他命令。请在主机上安装 **smartmontools 7.0 或更新的版本**，
并以 root 运行 agent；只属于 `disk` 组不够。没有 smartmontools 时，其他内容照常采集，包括 NVMe 的温度。

健康状况未知的磁盘，从不显示为健康。视图里会写明原因：

| 原因 | 怎么办 |
|---|---|
| `not_installed`、`too_old` | 安装 smartmontools，比如 `apt install smartmontools`；视图里有适合这台主机发行版的命令 |
| `needs_root` | 以 root 运行 agent |
| `old_plugin` | 在主机的 *插件* 页面，把插件更新到 1.1.0 |
| `virtual` | 到虚拟磁盘所在的机器上检查；不管底层的磁盘怎样，虚拟磁盘都可能报告自己正常 |
| `raid_controller` | 看不到 RAID 控制器后面的磁盘；请使用控制器厂商的工具 |
| `standby` | 不用处理：不会唤醒休眠的磁盘 |
| `disabled`、`unsupported`、`offline`、`no_answer` | 磁盘关闭了 SMART；磁盘或它的转接器不支持 SMART；内核已经放弃了这块磁盘；它在 8 秒内没有响应，或者返回了意外的内容 |

**没有新数据的磁盘保留上次的数据**，并显示这些数据有多旧。根据它们得出的结论仍然有效：即将损坏的磁盘不会因为休眠就变成健康。
温度不保留。

**数量的增加。** 计数器会和上一次有这个数据的采集对比，按序列号认磁盘。增加过的计数器，从最后一次增加起 7 天内都算问题。
第一次采集没有可以对比的。这些数值没有历史记录。只判断各厂商含义都相同的计数器，其他的在磁盘的详情里。

**没有在实体磁盘上验证过。** 磁盘阵列和磁盘健康用虚拟机里的模拟磁盘测试过，也用按照 smartctl 的格式手工编写的输出测试过。
如果在真实磁盘上看到不对的地方，请告诉我们。

**旧版插件**（1.1.0 以前）只认识 md 这一种阵列，也不知道磁盘健康。视图里会说明这一点，而不是显示成没有。
新版本第一次发现的问题不会产生告警。

**不包括**：风扇；有专用工具的 RAID 控制器；设备的固件；GPU 只有 PCI 信息。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/hardware`（问题、数量、警告） | `inventory:read` |
| `GET hosts/{hid}/hardware/items`（`type`、`flag`、`flagged=true`、`q`、`limit`、`cursor`） | `inventory:read`（序列号等需要 `inventory:secrets`） |
| `POST hosts/{hid}/hardware/refresh` | `inventory:refresh` |

每页默认 50 行，最多 200 行。

## 服务

`com.platypus.sys-systemd-linux` 1.1.0（#583）采集主机上服务和定时器的状况，类型名是 `services`。它一次向 systemd 查询所有已加载的单元
（`systemctl show`）；没有运行 systemd 的主机，则查询 OpenRC（`rc-status`）。命令和环境变量不读取，因为里面可能有密码。

| 检查项（`services.…`） | 严重程度 | 什么情况 |
|---|---|---|
| `service_failed` | 高 | systemd 的状态是 `failed`：可能是因为退出码、信号、超时、内存不足，或者启动得太频繁。OpenRC 则是 `crashed`。停止的服务不算故障 |
| `service_looping` | 中 | 15 分钟内自动重启了 3 次或更多；直到 15 分钟没有再重启，或者有人停止它，才算结束 |

这些检查的是健康状况，不是安全：它们显示在[故障](#故障)里，并产生 *服务失败* [告警](alerts.md)。定时任务失败后，要到下次成功运行才算恢复。

**怎样计算重启次数。** 主机上有一个计数器，服务端把它和上一次采集时的数值对比。如果数值变小了，说明有人手动启动了服务，
或者主机重启了，这时重新开始计数。如果两次采集间隔超过 15 分钟，就按平均值计算，所以经常重启的服务在第二次采集时就能发现。

**会漏掉什么。** 服务失败后，在下一次采集之前又恢复运行，比如有人手动重启了它。如果没有定时器或 target 引用某个任务，
它一结束 systemd 就不再记得它，所以不知道它的结果。

*服务* 视图最上面是失败和不断重启的服务：从什么时候开始、怎样结束的、应该怎么办，以及上次成功的运行。点开一个，会从主机读取它最近的
10 行日志，需要的权限和 *日志* 一样；其中的密码会脱敏，内容不保存。agent 必须以 root 运行，或者属于 `systemd-journal` 组，才能读取。
下面是所有服务，直接从主机读取，可以启动、停止和重启。

**未知不等于正常。** 既没有 systemd 也没有 OpenRC 的主机，比如大多数容器，采集会失败并说明原因；插件太旧时，也会说明插件太旧。
这不会产生告警，在 *故障* 里这台主机算作没有检查过。

服务的 `last_good_unix` 是上一次以退出码 0 结束的运行的结束时间。主机重启后，只要服务仍然加载着，服务端就保留这个时间。

服务每 5 分钟采集一次（`inventory.services_interval_minutes`）。如果没有新的情况，不管主机有多少服务，一次采集只写入几行。
服务的变化不在[变化](#变化)里。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/services`（故障、数量） | `inventory:read` |
| `GET hosts/{hid}/services/items`（`type`、`flag`、`flagged=true`、`q`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/services/refresh` | `inventory:refresh` |

## 备份

Platypus 不做备份。它检查你预期的备份在不在（#585）：有没有新文件，文件是不是空的，是不是比以前小很多。
**这只说明文件存在，不代表能恢复。** 它不打开文件，不运行备份程序，也不需要备份仓库的密码。

*主机资产 → 备份* 里是项目的检查，最多 50 个，以及每个检查在各台主机上的结果。有 `inventory:policy` 的人可以添加、修改和删除检查。
主机页面的 *备份* 里是适用于这台主机的检查，以及最新的文件和以前的文件。一个检查包括：

- 名称；
- 路径，比如 `/backup/db/*.sql.gz`，或者一个 systemd 服务或定时器。`*` 和 `?` 只匹配一级名称里的字符；不支持 `~` 和 `**`。
  如果路径指向目录，检查的就是目录本身；
- 适用的主机：全部，或者带有某个标签的主机。保存之前，页面会列出这些主机；
- 最长间隔，至少一小时；
- 最小大小，或者只判断时间。

| 备份的方式 | 检查什么 |
|---|---|
| 转储和归档 | 文件，比如 `/backup/db/*.sql.gz` |
| 用 rsync 复制到目录 | 目录，或者任务最后写入的文件。对目录只判断时间，而目录的时间只在直接放在里面的内容变化时才会更新 |
| restic | 仓库所在主机上的 `…/snapshots/*`，只判断时间：每次备份都会在那里新增一个小文件 |
| Borg | 被备份主机上的 `/root/.cache/borg/*/files`，只判断时间：这是该用户上次运行 `borg create` 的时间，带警告结束的也算，比如某个目录已经不存在。它不能说明仓库的情况 |
| 服务或定时器 | 对应的单元：上一次以退出码 0 结束的运行，数据和[服务](#服务)里的一样 |

| 故障（`backups.…`） | 严重程度 | 什么情况 |
|---|---|---|
| `backup_missing` | 高 | 目录不存在、没有匹配的文件，或者 systemd 里没有这个单元 |
| `backup_old` | 高 | 最新的文件或上次成功的运行，超过了最长间隔 |
| `backup_empty` | 高 | 最新的文件是空的，或者小于最小大小 |
| `backup_small` | 中 | 不到之前最多 5 个文件大小中位数的一半；从第 4 个文件起才判断 |

一个检查在一台主机上同时只有一个故障，取上表里最先符合的那个。文件 15 分钟没有变化后，大小才算数，因为备份可能还在进行。
如果新的备份覆盖了旧的，就和以前看到过的大小对比。这些属于[故障](#故障)，会产生 *备份故障* [告警](alerts.md)，
新的检查第一次运行时就可能产生。

**全部主机还是某个标签。** 适用于全部主机的检查，如果某台主机上从来没有过这个目录或单元，就显示 *不在此主机*，不算故障。
按标签选择主机时，这就算故障；以前有过、后来没有了，也算故障。

**未知不等于正常。** *未能检查* 既不算正常，也不算故障，并会写明原因：超过 100 个目录，或者一个目录里超过 100,000 个文件；
agent 没有权限读取某个目录；时间在未来；插件太旧；或者没有采集服务。之前的故障会一直保留，直到看到备份正常为止。
超过一天的正常结果显示为 *已过时*。

备份每小时检查一次（`inventory.access_interval_hours`），只检查有适用检查的 Linux 主机；修改检查之后，大约一分钟内就会检查。
这需要 `com.platypus.sys-files-read` 1.2.0。每次出现新的最新文件，都会保存它的时间和大小，永久保留，
或者按 `inventory.backup_history_retention_days` 保留。删除检查、主机或项目时，它们也会一起删除。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/backups`；`GET hosts/{hid}/backups/{check_id}`（以前看到过什么；`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/backups/refresh` | `inventory:refresh` |
| `GET inventory/backup-checks`；`GET inventory/backup-checks/{check_id}/hosts`（`state`、`limit`、`cursor`） | `inventory:read` |
| `POST inventory/backup-checks`；`PUT`、`DELETE inventory/backup-checks/{check_id}` | `inventory:policy` |
| `GET inventory/backup-check-preview`（`tag`）：会适用于哪些主机 | `inventory:read` |

## 故障

*主机资产 → 故障* 列出项目的主机上坏了的东西，每个对象一行：一台主机上两个 RAID 各缺一块盘，就是两行。内容来自[硬件](#硬件)、
[服务](#服务)和[备份](#备份)的采集，最严重的在前，并说明含义、处理方法、从什么时候开始，还有链接指向主机的相应视图。
可以按严重程度、主机或标签筛选，也可以搜索。安全问题在 *安全* 页面。

**未知不等于正常。** 页面会写明有多少台主机从来没有检查过，多少台上次检查失败；对这些主机，列表里的内容可能已经过时。

**预期内的故障。** 知道某个故障的人可以把它标记为预期内，并写上备注。可以只标记一台主机，也可以标记项目里所有出现这个故障的主机。
标记后不再产生告警，已有的告警会结束，只有点击 *显示 … 个预期内的* 才会列出来。如果它变得比标记时更严重，标记就不再有效。
如果它消失后又出现，标记仍然有效。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET problems`（`host_id`、`kind`、`severity`、`tag`、`q`、`expected=true`、`sort`、`desc`、`limit`、`cursor`） | `inventory:read` |
| `PUT problems/expected`（`kind`、`item`、`problem`、`note`；`host_id` 不填表示所有主机） | `inventory:accept` |
| `DELETE problems/expected`（`kind`、`item`、`problem`、`host_id`） | `inventory:accept` |

升级之后，列表会随着各台主机重新采集逐渐填满。

## 开发工具

`com.platypus.sys-devtools-linux`（#452）列出主机上的语言运行时和开发工具，以及它们的每个版本，类型名是 `developer_tools`。
每台 Linux 主机都会安装它。

**不会启动任何工具。** 工具可能是用户自己的文件，也可能是会加载项目设置的 shim，而 agent 常常以 root 运行。所以版本来自文件：

| 来源 | 工具 |
|---|---|
| 软件包（dpkg、apk、pacman；使用 RPM 时来自 `/usr/bin/rpm`，这是它唯一可以运行的程序） | 所有工具 |
| Go、Java 和 .NET 的目录，以及 `/usr/local` 里 Node.js 和 Python 的头文件 | 对应的工具 |
| 主目录、`/opt` 和 `/usr/local` 里的 pyenv、rbenv、goenv、nvm、fnm、Volta、rustup、SDKMAN、asdf、mise 和 uv | 它们各自安装的内容 |

查找的语言有 Python、Node.js、Go、Rust、Java、.NET、Ruby、PHP 和 Perl，工具有 git、docker、podman、kubectl、helm、terraform、gcc、
clang、make、cmake 和 ninja。如果用上面的来源都解释不了一个程序，比如复制到 `/usr/local/bin` 的 `kubectl`，就只列出它，没有版本。

`default` 说明直接输入名称时运行的是哪一个：对系统来说，是常用目录里最先找到的；对用户来说，是版本管理器设定的。
shell 仍然可能修改 `PATH`，而且 mise 和 uv 的设置不读取。

这里没有安全问题：不判断某个版本是否还有支持。点击视图里的 *复制列表*，会把所有版本复制成文本。

**不包括**：项目目录里的工具（虚拟环境、`node_modules`）、容器里的，以及其他位置的。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/developer-tools`（数量、警告） | `inventory:read` |
| `GET hosts/{hid}/developer-tools/items`（`type`、`user`、`q`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/developer-tools/refresh` | `inventory:refresh` |

每页默认 50 行，最多 200 行。每次采集的上限：20 000 个版本，一个主目录里 1 000 个，一个版本管理器 200 个。

## Git 仓库

`com.platypus.sys-git-repos-linux`（#448）查找主机上的 Git 仓库，类型名是 `git_repositories`。采集的内容有：路径、所有者、分支、提交、
上游分支、远程仓库、`HEAD` 上次移动的时间，以及开始了但没有完成的操作，比如 rebase。每台 Linux 主机都会安装它。

**不运行 Git。** 在别人的仓库里运行 `git status`，可能会启动仓库所有者指定的程序。所以采集程序只读取能说明上面这些内容的少数几个文件，
有三件事因此不知道：文件有没有改动、分支领先多少、最后一次提交是谁做的。能知道的是，分支和上次 fetch 时的上游分支是否一致。
提交、提交说明、stash 和文件都不读取。

查找的位置是每个主目录、`/srv`、`/opt` 和 `/var/www`，最深六层；对其中每个直接下级目录，最多查找 3 000 个目录。在哪里停下会写明。
它不跟踪链接，也不进入网络文件系统、隐藏目录、`node_modules` 之类的目录，以及仓库内部：子模块只作标记。

**凭据不会离开主机。** 远程仓库地址里的用户名、密码、查询参数和 fragment 会去掉；`credential` 说明原来有没有凭据。

| 检查项（`git_repositories.…`） | 严重程度 |
|---|---|
| `credential_in_config`（远程仓库的地址或某个请求头里有密码或令牌） | 高 |
| `writable_by_others`（所有用户都能修改 `.git` 或它的配置，也就能决定 git 运行什么） | 高 |
| `in_web_root`（在 `/var/www` 里；没有向 Web 服务器确认过） | 中 |

这些安全问题也算在 *安全* 里，规则和 [SSH 审计](#ssh-审计)的一样。`traits` 不是安全问题：`shallow`、`submodules`、`hooks`（启用的）
和 `runs_programs`（会启动程序的设置）。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/git-repositories`（安全问题、数量、警告） | `inventory:read` |
| `GET hosts/{hid}/git-repositories/items`（`type`、`user`、`flag`、`flagged=true`、`q`、`limit`、`cursor`） | `inventory:read` |
| `POST hosts/{hid}/git-repositories/refresh` | `inventory:refresh` |

每页默认 50 行，最多 200 行。每次采集的上限：20 000 个仓库，一个主目录里 500 个，一个仓库 20 个远程仓库。

## 文件完整性

*文件完整性*（#466）说明 Linux 主机上哪些重要文件在上次有人确认之后变了、改了什么，以及是不是软件包更新造成的。
类型名是 `file_integrity`，每小时和 SSH 审计一起采集，需要 `sys-files-read` 1.1.0。有了 `sys-pkg-linux` 1.3.0 才能认出软件包更新，
没有它时，每次更新都要审核。

**它发现的是变化，不是入侵者。** 主机上的 root 可以停止 agent，也可以让它得到假的结果。两次扫描之间改了又改回去的，看不到；
变化是谁造成的，也没有办法知道。

**默认监控的内容**：账号、`sudo`、SSH、PAM、动态链接器、定时任务、systemd 单元、shell 启动文件、内核设置，以及软件包管理器的软件源。
`/etc/ld.so.preload` 的变化是严重；账号、`sudo`、PAM 和 SSH 是高；其他的是中，`/etc/shadow` 也是中，因为每次修改密码它都会变。
如果文件变化后所有用户都能修改它，至少是高。列表在 *设置 → 数据采集 → 受监控的文件* 里：管理员可以取消默认监控的路径，
也可以为项目添加最多 50 个路径，并设定严重程度。目录包括它下面的所有内容，`*` 和 `?` 只匹配一级名称里的字符；
选择 *只看属主和权限* 时不看内容。`/`、`/proc`、`/sys`、`/dev` 和 `/run` 不能监控。

**变化要处理了才算结束。** 第一次扫描是基线。之后新增、删除或改变的文件都是 *待审核*。下面几种情况会结束它：

- 有人接受了变化，可以附上备注：以后的扫描以这个状态为准。如果这期间文件又变了，就不能接受。
- 文件又变回接受时的样子（*已改回*）。
- 文件和软件包里的完全一样（*来自软件包*）。所有者和权限也必须正确。软件包数据库的可信程度和主机一样。

软件包的脚本写出的文件不在任何软件包的文件列表里，所以更新之后，它们仍然待审核。在 Debian 上从 12 升级到 13 时，
是 PAM 的 `common-session` 和 `sshd_config`；在 Rocky 上，某次更新添加了一个组，于是有 `/etc/group`。更新时删除的文件也仍然待审核。

只有修改时间变了，不算变化。*主机资产 → 文件变化* 列出项目里没有处理的变化；很多主机上相同的变化合成一行，可以一次在所有主机上接受。
严重程度是高或以上时，*受监控的文件有变化* 这条规则会产生[告警](alerts.md#规则)。

**保存什么。** 不超过 256 KB 的文件，服务端保存每个版本，并显示改动了哪些行。更大的文件只保存哈希、时间、所有者和权限。

- **密码文件和私钥的内容从不离开主机**：`/etc/shadow`、`/etc/gshadow` 和它们的备份按路径判断，其他文件只要内容里有私钥也算。
  这类文件的哈希也不显示。数据库里只有带密钥的哈希，没有服务端的密钥就不能用它来猜密码。
- 查看内容和哈希需要 `files:read`（Operator 和 Admin）。Viewer 只能看到文件变了。告警、导出、活动日志和 MCP 工具里都没有文件内容，
  每次查看改动的行都会记入活动日志。
- **其他文件里也可能有机密信息**，比如配置文件里的密码。它们会保存在数据库和数据库的备份里。添加这样的路径时，请选择 *只看属主和权限*。
- 相同的内容，不管有多少台主机，每个项目只保存一份，并且会压缩。如果一个文件在 7 天内有超过 20 个版本，每天只保留第一个版本的内容，
  另外保留已接受的和当前的版本；变化了什么仍会列出来。
- 版本永久保留，或者按 `inventory.file_versions_retention_days` 保留。已接受的和当前的版本总会保留。

**上限：** 2 000 个文件，最深 8 层目录，一个文件 16 MiB，一次扫描 64 MiB。没有扫描到的内容会列出来，从不算作已删除。

| 路由（`/api/v1/projects/{pid}/…`） | 权限 |
|---|---|
| `GET hosts/{hid}/file-integrity`（数量、无法读取的内容） | `inventory:read` |
| `GET hosts/{hid}/file-integrity/files`（`q`、`limit`、`cursor`） | `inventory:read` |
| `GET hosts/{hid}/file-integrity/changes`（`path`、`review`、`limit`、`cursor`） | `inventory:read` |
| `GET hosts/{hid}/file-integrity/changes/{id}/diff`（`against=accepted\|previous`） | `files:read` |
| `POST hosts/{hid}/file-integrity/refresh` | `inventory:refresh` |
| `POST hosts/{hid}/file-integrity/accept`、`POST inventory/file-changes/accept` | `inventory:accept` |
| `GET inventory/file-changes`（`q`） | `inventory:read` |
| `GET`、`PUT inventory/file-watch` | 读取需要 `inventory:read`，修改需要 `inventory:policy` |

