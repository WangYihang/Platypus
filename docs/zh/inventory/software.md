# 程序、容器和更新

## 自启动项

*自启动项* 列出什么会自动启动，以及 sudo 允许做什么。显示的是上次采集的结果。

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

- systemd 单元只有在会被某个东西启动，或者不是来自软件包时，才会列出来。其他的只统计数量。
- **脚本和启动文件的内容留在主机上。** 服务端只得到路径、所有者、权限、时间和大小，以及可疑的行号和原因。点击链接可以在 *文件* 里打开它。
- 也不采集：at 任务、单元和 crontab 里的变量，以及 sudoers 里 `Defaults` 的值。
- 没有 `inventory:secrets` 时，命令会脱敏，搜索也只查找名称、路径和用户。

| 检查项（`autostart.…`） | 严重程度 |
|---|---|
| 自动启动的命令会向另一台机器打开 shell `reverse_shell` | 严重 |
| 任何用户都能修改自动启动的内容 `writable_by_everyone` | 高 |
| 自动启动的内容属于其他用户 `owned_by_other` | 高 |
| 自动启动的命令会下载并执行代码 `download_and_run` | 高 |
| 自动启动的命令隐藏了它执行的内容 `encoded_command` | 高 |
| 有内容从临时目录自动启动 `runs_from_temp` | 高 |
| 有一个库会加载到每个启动的程序里 `preload` | 高 |
| sudo 不用密码就能得到完整的 root 权限 `sudo_all_without_password` | 高 |
| sudo 对所有用户开放 `sudo_everyone` | 高 |
| 某个用户组可以修改自动启动的内容 `writable_by_group` | 中 |
| root 运行用户主目录里的程序 `root_runs_from_home` | 中 |
| 有内容从隐藏目录自动启动 `hidden_path` | 中 |
| sudo 不要求输入密码 `sudo_no_authentication` | 中 |
| sudo 允许不用密码执行某些命令 `sudo_command_without_password` | 低 |
| sudo 只禁止个别命令 `sudo_negated_command` | 低 |
| 采集程序标记了服务端不认识的内容 `other` | 低 |

根据命令或脚本得出的结论，可信度是 `medium`：它实际做的事可能和看起来不一样。`/etc/cron.d/platypus-agent` 会启动 agent，算作 `info`。
`owned_by_other` 需要较新的 agent。

**不检查**：PAM、udev 规则、内核模块、`inittab`、临时的 systemd 单元，以及软件包管理器、网络管理器和 git 的钩子。

## 容器

*容器* 列出上次采集时的容器和镜像。打开页面时，如果上次采集已经超过一分钟，而且你有 `inventory:refresh` 权限，就会重新采集。
Docker 和 Podman 的容器还可以查看[日志](#container-logs)，打开[终端](#container-terminal)，以及[启动和停止](#container-actions)。

| 运行时 | 查询方式 | 测试过的版本 |
|---|---|---|
| Docker | `docker`，通过 `/var/run/docker.sock` | 29.10 |
| Podman | `podman` | 4.9 |
| Kubernetes 里的 containerd 和 CRI-O | `crictl` | containerd 2.4；CRI-O 没有测试 |

每个运行时都有一个状态：`ok`；`missing`（没有安装）；`stopped`（没有响应，或者因为查询可能会启动它，所以没有查询）；
`denied`（运行 agent 的用户没有权限查询）；或 `error`。运行时没有响应时，它的容器不在列表里，视图会写明原因。

**从不离开主机的内容**：环境变量，包括名称；健康检查；日志选项；标签（label）的值，但 Compose 的项目和服务，以及 Kubernetes 的 pod 除外。
命令的脱敏方式和[自启动项](#自启动项)一样。

**不包括**：其他用户不以 root 运行的容器；Kubernetes 以外的 containerd（`nerdctl`）；LXC；
不在 `/usr/bin` 和 `/usr/local/bin` 里的 `crictl`，比如 RKE2 自带的。

| 检查项（`containers.…`） | 严重程度 |
|---|---|
| 不需要客户端证书就能通过网络访问 Docker API `docker_api_without_tls` | 严重 |
| 容器以特权模式运行 `privileged` | 高 |
| 容器可以控制容器运行时 `runtime_socket` | 高 |
| 容器能访问主机的敏感目录 `sensitive_mount` | 可写时为高；挂载的是这类目录下面的内容，或者只读时为中 |
| 容器有能突破隔离的 capability `dangerous_capability` | `ALL`、`SYS_ADMIN`、`SYS_MODULE`、`SYS_RAWIO` 为高，其他为中 |
| 容器能看到主机的进程 `host_pid` | 中 |
| 容器使用主机的网络 `host_network` | 中 |
| 容器的隔离限制被关闭 `confinement_off` | 中 |
| 容器能访问主机的设备 `host_device` | 磁盘和内存为中，其他为低 |
| 容器和主机共享内存 `host_ipc` | 低 |
| 容器可以配置网络 `net_admin` | 低 |

容器没有运行时，降低一级。容器里用 root 运行、根文件系统可写、命名卷，以及 Kubernetes 没有设置 seccomp 配置，只显示，不评级。

<a id="collecting-starts-nothing"></a>**采集不会启动任何东西。** 只有 Docker 正在运行时才查询它，
因为连接它的 socket 会启动 Docker，以及所有设置为总是重启的容器。**如果 Docker 使用自己指定的 `--pidfile`，会显示为 `stopped`**，
它的容器不会列出来。在从来没有用过 `podman` 的主机上，查询会创建它的存储目录。

<a id="container-logs"></a>
### 容器的日志

**日志** 显示最后 200、1000 或 5000 行，每次都直接从主机读取，不会保存。需要 `files:read` 权限和 `sys-process` 插件。
打开**实时**后，每 2 秒读取一次新的行。左侧有标记的行写到了标准错误输出，很多程序会把所有内容都写到那里。

**日志里可能有密码和密钥**，有 `files:read` 权限的人都能看到。如果[策略](../host-inventory.md#策略)开启了脱敏，
行里看起来像密钥的内容会脱敏，比如 `password=…`；私钥的每一行都会脱敏。其他的仍然会显示：前面没有名称的密钥、跨越多行的其他密钥、
第一行不在读取范围内、或者中间混入了伪造的结束行的私钥的其余部分，以及策略不认识的密钥。
所以不要因为有脱敏，就把密钥写进日志。

每行最多 8 KiB，全部加起来最多 2 MiB，超出时不显示较早的行，页面会说明。如果容器在两次读取之间写了超过 1000 行，页面也会说明有些行没有显示。
颜色和控制字符会去掉。如果容器的日志写到了别处（比如 `--log-driver none`），就没有日志可以读取，页面会显示 Docker 或 Podman 返回的原因。

<a id="container-terminal"></a>
### 容器里的终端

点击**日志**旁边的终端按钮，会在正在运行的容器里打开 shell：先尝试 `bash`，没有就用 `sh`。它和主机上的[终端](../terminal.md)一样，
需要同样的权限 `hosts:exec`，也同样会录像。录像和[活动日志](../permissions.md)会写明是哪个容器、用的什么镜像。

- **没有 shell 的镜像**打不开终端，比如只包含一个程序的镜像。页面会说明原因。
- **关闭终端，会结束里面运行的程序。** 用 `nohup` 启动的会继续运行，和主机上一样。
  终端打开期间，容器里会多一个很小的 `sh` 进程，负责在关闭时清理。
- **其他用户不以 root 运行的 Podman 容器**不会列出来，所以没有终端。请在主机上打开终端，切换到那个用户，再运行 `podman exec -it 名称 sh`。

在命令行里可以用 [`platypus-cli terminal web-1 --container shop-web`](../command-line.md#打开终端)。

<a id="container-actions"></a>
### 启动、停止和重启

需要 `hosts:exec` 权限和 `sys-process` 插件。停止和重启之前会先询问。

- **使用 `--rm` 创建的容器，停止后就会被删除。** 这时页面会再询问一次。
- 只操作这一个容器，不包括依赖它的容器，也不包括整个 Compose 项目。
- 由 systemd 运行的容器（Quadlet）可能会被再次启动。请在*服务*里停止它。
- 如果容器没有自己停止，Docker 和 Podman 会强制结束它，通常是在 10 秒之后。如果 2 分钟后仍没有完成，页面会说明。
- Kubernetes 的容器没有这些按钮，请使用 `kubectl`。
- 不以 root 运行的 agent 只能操作它列出来的容器：Podman 只有它自己的用户的容器。

[活动日志](../permissions.md)会记录每次启动、停止和重启，以及谁读取了日志：每人每个容器 5 分钟内只记录一条，不包括日志内容。

### 采集程序可以运行什么

它用固定的命令运行 `docker`、`podman` 和 `crictl`，这些命令只读取信息。但是 agent 只检查插件运行的是哪个程序，不检查参数，
所以这个权限相当于控制了容器运行时：

| 运行 agent 的用户 | 能看到什么 | 这个权限相当于 |
|---|---|---|
| root | Docker 的所有容器、root 的 Podman 容器、Kubernetes 的容器 | root，而 agent 本来就是 root |
| `docker` 组里的用户 | Docker 的容器；Podman 只有自己的 | 主机上的 root |
| 其他用户 | Podman 只有自己的，并标为不完整；Docker 是 `denied` | 这个用户 |

如果不想采集容器，可以在[策略](../host-inventory.md#策略)里关闭这一类。这不会删除插件，也不会收回它的权限。

## 更新和软件包信任

*更新和软件源* 显示软件包落后了多少、更新会不会自动安装、需不需要重启，以及软件包管理器信任哪些软件源和密钥。
支持 apt、dnf、yum、zypper、pacman 和 apk；Windows 见[下文](#windows-的更新)。

**这个视图不刷新，不安装，也不连接任何东西**；要安装，见[下文](#安装更新)。这些数字和主机上的软件包列表一样旧，视图里会写明有多旧。

不知道的内容显示为 *未知*，并写明原因，从不显示为零：

| | 安全更新 |
|---|---|
| apt | 来自名称以 `-security` 结尾的 suite 的更新；其他厂商软件源的更新算作*未标明* |
| dnf、yum | 根据安全公告判断；没有安全公告的软件源算作*未标明*。RHEL 7 上的 yum 不提供这个信息 |
| zypper | 类别为 `security` 的补丁 |
| pacman、apk | 总是未知，因为它们不标明哪些是安全更新；没有任何待安装的更新时除外 |

| 检查项（`package_audit.…`） | 严重程度 |
|---|---|
| root 以外的用户可以修改软件包的来源 `repository_writable` | 高 |
| 安装某个软件源的软件包时不检查签名 `repository_not_signed` | 使用明文 HTTP 时为高，否则为中 |
| 有安全更新没有安装 `security_updates_pending` | 中 |
| 主机很久没有检查更新 `lists_outdated` | 7 天起为低，30 天起为中 |
| 主机需要重启才能完成更新 `restart_needed` | 中 |
| 通过明文 HTTP 下载软件包 `repository_over_http`：软件包有签名 | 低 |
| 程序或库和软件包安装时的不一致 `files_changed` | 中 |

没有自动更新，以及有适用于所有软件源的密钥，只显示，不评级。

**不包括**：刷新列表之后才发布的更新；按版本判断的[已知漏洞](#已知漏洞)；仍在使用旧库的服务；Snap、Flatpak、pip、npm 和容器镜像；
这个发行版版本是否还有更新支持；已吊销或过期的密钥。

### 安装更新

适用于使用 apt 或 dnf、agent 以 root 运行的 Linux 主机。需要 `hosts:exec` 权限。

1. 在主机的*更新和软件源*里，或者在[主机](../hosts.md#批量操作)列表里勾选主机后，点**安装更新…**。选安全更新或全部更新，再点**检查**。
2. 检查会刷新每台主机的软件包列表，算出会有哪些改动，**不会安装任何东西**。页面显示每台主机有多少个软件包要改；打开一台主机可以看到名称和版本。
3. **安装…** 会在找到更新的主机上安装，检查后一天内都可以点。每台主机会重新计算一次，所以这期间新出的更新也会装上。结果里是实际的改动。

**同时最多更新 5 台主机，有一台失败后不再开始其他主机。** 已经开始的会继续完成。

| | |
|---|---|
| 重启 | 只有勾选了**主机需要时重启**，并且主机确实需要，才会重启。10 分钟内没有回来算失败。没有勾选时，结果会写明需要重启。在容器里，或者关闭了主机资产采集时，不知道是否需要重启，这样的主机不会重启 |
| 配置文件 | 在主机上改过的会保留。新版本放在旁边，后缀是 `.dpkg-dist` 或 `.rpmnew`，结果里会列出文件名 |
| 被保留的软件包（`apt-mark hold`） | 保持不变，并列出名称 |
| 另一个程序正在安装软件包，比如 `unattended-upgrades` | apt 会等 5 分钟，之后这台主机算失败（正忙）；dnf 自己会等 |
| 删除软件包 | 用 apt 时从不删除。用 dnf 选*全部更新*时，可能删除被替换的软件包，检查时会显示 |
| 服务 | 自己的软件包更新时会重启。其他服务在重启之前可能还在用旧的库 |

**连接断开没有影响。** 更新在主机上独立运行，agent 重启或升级时也会继续；agent 回来后，服务端再去取结果。
如果服务端中途停止，主机的结果是*未知*：点**重试…** 会找到同一次运行，不会再启动一次。如果是主机自己中途关机，这台主机算失败，重试时会先修复软件包。

如果软件源没有说明哪些是安全更新，就只能选*全部更新*。主机上最近一次运行的完整日志在 `/var/lib/platypus-update`，页面显示最后 16 KiB。

安装在容器里试过，有 systemd 和没有 systemd 的都试过；真实机器或虚拟机的重启没有试过，请先在一台主机上试。

**做不到的**：选择单个软件包，定时安装（请用 `unattended-upgrades` 或 `dnf-automatic`），退回旧版本，以及 yum、zypper、pacman、apk 和 Windows。

### Windows 的更新

在 Windows 主机上，*更新和软件源* 显示缺少的更新及其 KB 编号和严重程度、Windows 上次检查和上次安装更新的时间、
更新会不会自动安装，以及是否在等待重启。检查项有 `security_updates_pending`、`lists_outdated`（按上次检查的时间）和 `restart_needed`。

**从不让 Windows 检查更新。** 视图显示的是 Windows 自己检查到的结果。更新服务如果没有运行，Windows 可能会为了回答而启动它。
Windows 从未检查过、已经没有上次的结果、更新服务被禁用，
或者 80 秒内没有回答时，更新显示为 *未知*，并写明原因。

超过 80 秒时，原因是 *PowerShell took too long*，这次采集的内容全部未知，包括是否需要重启。这不代表主机已经是最新的。
请在主机不忙时点击 **立即采集**；如果每次都这样，请在主机上打开 Windows 更新查看。

**不包括**：隐藏的和可选的更新、驱动程序，以及防病毒软件每天的病毒库更新。

### 被改动的程序和库

**检查文件** 会把每个已安装的文件和软件包管理器里的校验和对比。这要读取所有这些文件，所以只在你要求时运行：
一台有 838 个软件包的主机用了 26 秒，一台桌面电脑用了 83 秒。超过 4 分钟会停止，什么也不保存。
服务端前面的代理可能会提前结束请求，但检查会继续进行；之后重新打开页面就能看到结果。

- 只有 `bin`、`sbin`、`lib*`、`opt` 和 `boot` 里文件的**内容**才算，配置、权限、时间和缺少的文件都不算。
- 常见的原因没有危险：定制过的镜像，或者会修改软件包文件的软件。所以严重程度是中，不会产生告警。
- 结果保留到下次检查，显示前 200 个文件。agent 不是以 root 运行时，不能读取所有文件；视图里会写明有多少个。
- **没有发现改动不能证明没有问题**：root 也能修改软件包数据库。不是由软件包安装的文件不检查。

[巡检](../inspections.md#检查项)的 `changed_files` 可以根据上次的结果来判断。

## 已知漏洞

主机页面上的 *漏洞*，以及 *主机资产 → 漏洞*（所有主机），列出按发行版公布的信息有已知漏洞的软件包、漏洞的严重程度，
以及修复它的版本。默认**关闭**，管理员可以在 *管理 → 设置 → 已知漏洞* 里开启。

**软件包列表不会离开服务端。** 服务端获取发行版的数据，自己比对。它每天检查一次有没有新文件，只涉及你的主机所用的发行版，
并使用服务端统一的[代理](../configuration.md)。对方能看到服务端的地址和请求的是哪个文件。
第一次比对在几分钟内完成，之后主机的软件包或数据有变化时才重新比对。

- **列表先显示更新后就能修复的漏洞**，最严重的在前。勾选两个选项，可以加上尚无修复的，以及 Linux 内核的漏洞（内核的比其他所有的加起来还多）。
- **发行版移植到旧版本里的修复也算。** `openssl 3.0.18-1~deb12u2` 是和 Debian 12 公布的信息比较，而不是和最新的 OpenSSL 比较。
- 需要 **Ubuntu Pro** 的修复会写明，但不算已有修复。
- 装有多个内核时，只看最新的一个。如果主机还在运行旧内核，[*更新和软件源*](#更新和软件包信任)会提示需要重启。
- 对你没有影响的，可以**标记为预期内**，只对一台主机或对所有主机生效。它会从列表里消失，也不会告警。
- **关闭后**，比对结果、数据库里的漏洞数据和已下载的文件会被删除，相关告警结束。标记和你自己复制的文件会保留。
- 新出现的、已有修复的严重漏洞会产生[告警](../alerts.md)，第一次比对发现的不会。

| 系统 | 版本 | 数据来源 |
|---|---|---|
| Debian | 12 及以上；7 到 11 只包括有安全公告的 | Debian（CC-BY 4.0） |
| Ubuntu | 14.04 及以上 | Canonical（CC-BY-SA 4.0） |
| Alpine Linux | 3.2 及以上 | Alpine（CC-BY-SA 4.0） |
| Rocky Linux、AlmaLinux | 8、9、10 | Rocky（BSD）、AlmaLinux（MIT） |
| Red Hat Enterprise Linux | 到 10，不包括延长支持 | Red Hat（CC-BY 4.0） |

除 Ubuntu 以外，数据都来自 [OSV](https://osv.dev) 的汇总。

**只有比对过的主机，空列表才有意义。** 页面会写明有多少台主机没有比对，以及原因。Debian、Ubuntu 和 Alpine 需要 1.4.0
或更新的软件包插件（`com.platypus.sys-pkg-linux`）：旧插件不能提供软件包来自哪个源码包。Rocky 和 Red Hat 用旧插件只能比对一部分。

**不包括**：其他系统；不是发行版提供的软件包；Snap、Flatpak、pip、npm 和容器镜像；漏洞在你的主机上能不能被利用。
Rocky 有些修复公布得晚；Red Hat 的模块（例如 Node.js）按版本号的开头比较，所以会漏掉少数漏洞。

### 没有互联网

关闭 *下载漏洞数据*，然后把文件复制到服务端[数据目录](../configuration.md)下的 `vulnerabilities` 目录。文件变化后，服务端会在一分钟内读取。
请先用别的文件名复制，完成后再改名，以免读到不完整的文件。

| 文件名 | 来源 |
|---|---|
| `debian.zip` | `https://osv-vulnerabilities.storage.googleapis.com/Debian/all.zip` |
| `alpine.zip` | 同上，换成 `Alpine` |
| `rocky.zip` | 同上，换成 `Rocky%20Linux` |
| `almalinux.zip` | 同上，换成 `AlmaLinux` |
| `redhat.zip` | 同上，换成 `Red%20Hat` |
| `ubuntu.tar.xz` | `https://security-metadata.canonical.com/osv/osv-all.tar.xz` |

有多个服务端时，每一个都要复制。每个文件最大 95 MB。读取 Ubuntu 的文件大约占用一个核心一分钟，内存最多增加 150 MB；其他的最多 20 秒，内存最多增加 100 MB。实测一台小型服务端在此期间总共最多占用 236 MB。

服务端下载的文件放在 `vulnerabilities/downloaded`。不要往里面复制文件：关闭这个功能时它会被删除。下载不会覆盖你复制的文件。

## 开发工具

*开发工具* 列出 Python、Node.js、Go、Rust、Java、.NET、Ruby、PHP、Perl、git、docker、podman、kubectl、helm、terraform、gcc、
clang、make、cmake 和 ninja 的版本。点击 *复制列表* 可以得到文本。

**不会启动任何工具。** 版本来自文件：

| 来源 | 工具 |
|---|---|
| 软件包（dpkg、apk、pacman；使用 RPM 时来自 `/usr/bin/rpm`，这是它唯一可以运行的程序） | 所有工具 |
| Go、Java 和 .NET 的目录，以及 `/usr/local` 里 Node.js 和 Python 的头文件 | 对应的工具 |
| 主目录、`/opt` 和 `/usr/local` 里的 pyenv、rbenv、goenv、nvm、fnm、Volta、rustup、SDKMAN、asdf、mise 和 uv | 它们各自安装的内容 |

如果用上面的来源都解释不了一个程序，比如复制到 `/usr/local/bin` 的 `kubectl`，就只列出它，没有版本。
默认的版本是指直接输入名称时运行的那一个；shell 仍然可能改变它。不判断某个版本是否还有支持。

**不包括**：项目目录里的工具（虚拟环境、`node_modules`）、容器里的，以及其他位置的。

## Git 仓库

*代码仓库* 列出各个主目录、`/srv`、`/opt` 和 `/var/www` 里的 Git 仓库，最深六层：路径、所有者、分支、提交、上游分支、
远程仓库、`HEAD` 上次移动的时间，以及没有完成的操作，比如 rebase。

**不运行 Git**，因为仓库可以指定让 git 启动的程序。所以有三件事不知道：文件有没有改动、分支领先多少个提交、最后一次提交是谁做的。
提交、提交说明、stash 和文件都不读取。

**凭据留在主机上**：远程仓库地址里的用户名、密码和参数会去掉。视图里会说明原来有没有。

| 检查项（`git_repositories.…`） | 严重程度 |
|---|---|
| 代码仓库的配置里有凭据 `credential_in_config`：远程仓库的地址或某个请求头里有密码或令牌 | 高 |
| 任何用户都能改变 git 在仓库里运行的程序 `writable_by_others` | 高 |
| 代码仓库在 Web 服务器读取的目录里 `in_web_root`：在 `/var/www` 里；没有向 Web 服务器确认过 | 中 |

对这些位置里每个直接下级目录，最多查找 3,000 个目录。
链接、网络文件系统、隐藏目录和 `node_modules` 会跳过。
