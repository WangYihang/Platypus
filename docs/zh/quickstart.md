# 快速开始：一个文件就够

`platypus-server` 就是完整的服务端：网页界面、API、系统插件和数据库迁移都在里面。
本文用这一个文件把它跑起来，不需要安装别的东西。
只想看最短的步骤，或者想用 Docker、Helm，请看[安装](install.md)。

## 1. 获取程序

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
```

目前装到的是 2.0.0-rc.1，还是测试版：请先在内网试用，不要放到公网上。下一个版本会带来安全方面的改进。

脚本会从最新的 v2 版本中选出适合本机的 `platypus-server_<os>_<arch>`（Linux 或
macOS，amd64 或 arm64），用该版本的 `checksums.txt` 核对 sha256；如果装有
OpenSSL 3，还会用项目公钥验证 `checksums.txt` 的 Ed25519 签名，最后安装到
`/usr/local/bin`。没有 OpenSSL 3 时（macOS 自带的是 LibreSSL）仍会安装，但会在结尾给出
警告；设置 `PLATYPUS_REQUIRE_SIGNATURE=1` 则改为拒绝安装。要安装指定版本，设置
`PLATYPUS_VERSION=v2.0.0-rc.1`；要安装 fork 发布的版本，设置 `PLATYPUS_REPO` 和对应的
`PLATYPUS_RELEASE_PUBKEY`。

也可以从 [Releases 页面](https://github.com/WangYihang/Platypus/releases)自行下载
（Windows 版是 `platypus-server_windows_amd64.exe`），再用 `checksums.txt` 核对。

## 2. 运行

```bash
platypus-server
```

不需要任何参数。第一次启动时，服务端会：

- 创建 `./data/`（权限 0700），SQLite 数据库就放在里面；
- 生成 CA 的密钥加密密钥 `./data/ca.kek`、项目 CA、服务端的 TLS 证书，以及与 agent
  通信用的 Noise 密钥；
- 把 `--external-addr` 设为本机主 IP 加端口 9443；如果你指定了 `--listen`，就用它的地址。
  结果会写进日志（`external_addr_defaulted`）；
- 在后台从发布页下载 ip2region 地理位置数据库到 `./data/geo/`，并核对校验和与签名。
  没有它们也能正常使用，只是地理位置和运营商两列为空；
- 把一次性的管理员密钥写入 `./data/bootstrap.secret`，并打印初始化链接。在终端里运行时，
  链接中带有密钥（`https://<addr>/#bootstrap=<secret>`），打开后创建管理员的表单已经填好；
  写进日志时只有地址，没有密钥。

打开链接，接受自签名证书，创建第一个管理员。管理员创建以后，这个密钥就失效了。

`platypus-server --version` 显示版本；`platypus-server config print` 显示当前生效的全部配置。

## 3. 添加主机

在网页界面点击 **Enroll agent**，会得到一行 `curl … | sh` 命令。在主机上执行后，它会出现在
*Hosts* 里，等你点击 **Approve** 批准；如果你事先允许它跳过批准，就不用等。
Windows 主机请把目标平台选为 Windows，并在“以管理员身份运行”的 PowerShell 里执行命令：agent 会安装为
[服务](hosts.md#windows-服务)，随系统启动。

安装链接默认只能用一次。要批量安装，可以在生成命令时调大 **Max URL uses** 和
**Expires in**，得到一个有效期更长、可以重复使用的 `curl … | sh` 链接（每次获取仍会生成一个
新的一次性注册令牌）。

它安装的 agent 与服务端来自同一个 GitHub Release（容器镜像里已经带有常见平台的 agent）。
第一次有主机需要时，服务端才会下载签过名的 `agent-manifest.json` 和对应的 agent，用内置的
发布公钥验证，然后缓存到 `./data/release-cache/<version>/`。agent 每次自我升级之前，也会用同一个
公钥再验证一遍清单。

安装脚本会识别主机的平台，选择对应的文件。支持的平台与 agent 的发布范围一致：linux（amd64、
arm64、arm、386、riscv64、ppc64le、s390x、loong64、mips、mipsle、mips64、mips64le），
darwin（amd64、arm64），windows（amd64、arm64、386），freebsd（amd64、arm64、386），
openbsd（amd64、arm64），netbsd（amd64、arm64），以及 android（arm64）。Termux 和原生
Android 都能识别，直接使用 `android/arm64`，不会退回到 `linux/arm64`；其他 ABI 的 Android
主机会提示不支持。脚本只接受当前发布渠道的清单里有的平台；清单里没有的平台会明确报错，
并列出可用的平台。

如果服务端访问不了 github.com，安装链接会返回明确的错误（HTTP 503，并说明原因）。这时有三种
办法：用 `--release-url` 指向一个与 GitHub 目录结构相同的镜像；使用“完整构建”（见下文）；或者把
agent 放到 `./data/releases/`（在源码目录里运行 `task release:dev`），再重启服务端。

## 4. 作为服务长期运行（Linux）

```bash
sudo platypus-server install --external-addr platypus.example.com:9443
```

`install` 会把程序复制到 `/usr/local/bin`，写入
`/etc/systemd/system/platypus-server.service` 并启动服务：

- 数据放在 `/var/lib/platypus`（`StateDirectory`），服务以临时的非特权用户运行
  （`DynamicUser`），并启用 systemd 的沙箱限制；
- 密钥加密密钥（KEK）生成在 `/etc/platypus/ca.kek`，只有 root 能读，通过 systemd credential
  传给服务，所以数据目录里不会有能解开 CA 私钥的密钥；
- 其他配置以 `PLATYPUS_*` 变量的形式写在 `/etc/platypus/platypus.env`
  （见[配置参考](../configuration.md)）。

加上 `--dry-run` 就只显示服务文件和要执行的步骤，不做改动。这个命令只支持 Linux；在其他系统上，
请用你自己的服务管理工具运行 `platypus-server`，或者使用容器镜像。

之后用 `journalctl -u platypus-server -f` 查看日志，第一个管理员的密钥在
`/var/lib/platypus/bootstrap.secret`。

## 用于生产环境

完整的清单（包括 TLS 和网络访问控制）见[安全加固](hardening.md)。

- 把 `--external-addr` 设为 agent 使用的域名，它会写进 TLS 证书和每一个安装链接。
- 不要把 KEK 和数据放在一起（`install` 已经这样做了）：同时拿到数据目录和 `ca.kek` 的人，能解开
  所有 CA 私钥。直接运行 `platypus-server` 时，KEK 在 `./data/ca.kek`，日志里会有警告
  （`ca_kek_in_data_dir`）。
- 先停止服务端，再备份 `/var/lib/platypus`（或 `./data`）；KEK 要另外单独备份。
- 如果前面有终止 TLS 的反向代理，见[配置参考](../configuration.md)里的 `--listen-plain`；指标和
  健康检查见[可观测性](../observability.md)。

## 其他运行方式

- **容器镜像**：`ghcr.io/wangyihang/platypus-server` 和
  `ghcr.io/wangyihang/platypus-agent`（linux/amd64、linux/arm64），标签就是版本号；`latest`
  只跟随正式版。agent 镜像和 Helm chart 要从 v2.0.0-rc.2 起才能拉取，该版本还没有发布。
  用 [Docker Compose](deploy-compose.md) 可以运行服务端镜像，还可以选配可观测性组件和反向代理。
- **Kubernetes**：Helm chart 是 `oci://ghcr.io/wangyihang/charts/platypus`（或源码里的
  `deploy/helm/platypus`），可以选装集群内的可观测性组件，另有 Argo CD 示例和 kustomize 基础配置，
  见 [Kubernetes 部署](deploy-kubernetes.md)。
- **完整构建**（在源码目录里运行 `scripts/task build:full`）：网页界面、agent，以及地理位置数据库
  （需要先运行 `scripts/task data -- v6`）都打包进服务端，运行时完全不需要网络。它会先构建界面和一份
  签名的开发版 agent（需要 Node、`goreleaser` 和 `openssl`），体积很大：约 650 MB，因为包含所有平台的
  agent。在还没有任何发布版本时，也可以用这种方式得到单个文件：`./build/platypus-server-full`，
  然后从第 2 步继续。
- **从源码构建**：运行 `scripts/task build`，见 README。
