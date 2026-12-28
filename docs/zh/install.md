# 安装

服务端有四种运行方式。如需先了解 Platypus，可以运行[容器中的演示环境](#演示环境)，
之后用一条命令即可全部删除。

| 方式 | 适合的情况 |
|---|---|
| [单个文件](#单个文件) | 试用，或不使用容器、直接作为系统服务运行 |
| [Docker](#docker) | 已安装 Docker，使用单个容器运行 |
| [Docker Compose](#docker-compose) | 使用 Docker 长期运行 |
| [Helm](#helm) | 有 Kubernetes 集群 |

四种方式安装的版本均为 2.10.0。服务端接入不可信网络之前，请先阅读[安全加固](hardening.md)。

请将命令中的 `platypus.example.com` 替换为服务端的域名或地址：浏览器和主机必须能通过该地址访问
9443 端口，之后每条安装 agent 的命令中也会用到它。服务端使用自己生成的证书，
所以浏览器会提示一次证书不受信任。

## 单个文件

支持 Linux 和 macOS，amd64 和 arm64。

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
platypus-server
```

**创建管理员。** 服务端会打印访问地址和一个密钥。打开地址，粘贴密钥，也就是链接中
`#bootstrap=` 后面的部分。密钥也保存在 `./data/bootstrap.secret`。

**数据和密钥。** 都在启动时所在目录的 `./data` 中。其中 `./data/ca.kek` 可用于解密服务端 CA 的私钥。
仅用于试用时，可以这样存放。

**长期运行（使用 systemd 的 Linux）。** 下面的命令会创建一个系统服务，数据和密钥分开存放：
`/var/lib/platypus` 和 `/etc/platypus/ca.kek`。该服务使用全新的数据，不包含 `./data` 中的内容。

```bash
sudo platypus-server install --external-addr platypus.example.com:9443
sudo cat /var/lib/platypus/bootstrap.secret
```

**升级。** 先[备份](backup.md)。重新运行上面的 `curl` 命令，再重新启动服务端；
如果是系统服务，运行 `sudo systemctl restart platypus-server`。

**卸载。** 停止服务端，删除程序和数据：

```bash
sudo rm /usr/local/bin/platypus-server
rm -r data
```

如果是系统服务，用下面的命令删除，所有数据和密钥也会一起删除：

```bash
sudo systemctl disable --now platypus-server
sudo rm -rf /etc/systemd/system/platypus-server.service /etc/platypus /var/lib/platypus /var/lib/private/platypus
```

完整说明见[快速开始](quickstart.md)。

## Docker

```bash
docker run -d --name platypus --restart unless-stopped --stop-timeout 40 \
  -p 9443:9443 -p 9443:9443/udp -v platypus_data:/app/data \
  -e PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 \
  ghcr.io/wangyihang/platypus-server:v2.10.0
```

**创建管理员。** 打开 `https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
docker cp platypus:/app/data/bootstrap.secret - | tar -xO
```

**数据和密钥。** 都在 `platypus_data` 这个卷中。获得该卷副本的人也会得到可解密服务端 CA 私钥的
`ca.kek`。如需将两者分开存放，请使用 [Docker Compose](#docker-compose)。

**升级。** 先[备份](backup.md)。然后删除容器（卷会保留），再用新版本号重新运行第一条命令：

```bash
docker stop platypus && docker rm platypus
```

**卸载**，所有数据也会一起删除：

```bash
docker rm -f platypus
docker volume rm platypus_data
```

## Docker Compose

在一个空目录中运行：

```bash
curl -fsSLO https://github.com/WangYihang/Platypus/releases/latest/download/compose.yaml
echo PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 > .env
docker compose up -d --wait
```

这个文件来自最新的版本，里面写明了版本号。从 v2.1.0 开始，每个版本都有自己的文件，地址是
`https://github.com/WangYihang/Platypus/releases/download/<version>/compose.yaml`。

**创建管理员。** 打开 `https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO
```

**数据和密钥。** 服务端会自动生成密钥，保存在单独的卷 `platypus_platypus_key` 中，数据保存在
`platypus_platypus_data` 中。因此，仅凭数据副本无法解密服务端 CA 的私钥。密钥丢失后，这些私钥无法恢复，
请另外保存一份密钥：

```bash
docker compose cp platypus-server:/home/nonroot/ca.kek - | tar -xO
```

**升级。** 以下命令先显示将执行的步骤，再备份并升级；新版本无法启动时会自动退回旧版本（[详细说明](upgrading.md#用一条命令升级)）：

```bash
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/upgrade.sh
sh upgrade.sh --dry-run
sh upgrade.sh
```

脚本不会改动 `compose.yaml`。如果更新日志说明这个文件有变化，请在升级后重新下载它，再运行 `docker compose up -d --wait`。

**卸载**，所有数据和密钥也会一起删除：

```bash
docker compose down --volumes
```

用于生产环境时，如果需要使用自己的密钥、自动 HTTPS 和监控，请用[完整的 Compose 配置](deploy-compose.md)。
它可以[接着使用这里的数据](deploy-compose.md#沿用简易-compose-文件的数据)。

## Helm

需要 `helm`（3.14 或更新版本）、默认的 StorageClass，以及能给 LoadBalancer 分配地址的集群：

```bash
helm install platypus oci://ghcr.io/wangyihang/charts/platypus --version 2.10.0 \
  -n platypus --create-namespace \
  --set externalAddr=platypus.example.com:9443 --set service.type=LoadBalancer \
  --set observability.enabled=false
```

**创建管理员。** 让域名指向服务的地址（用 `kubectl -n platypus get service platypus` 查看），打开
`https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
kubectl -n platypus rollout status statefulset/platypus
kubectl -n platypus debug -q -i platypus-0 --image=busybox:1.37 \
  --target=platypus --profile=restricted -- cat /proc/1/root/app/data/bootstrap.secret
```

**数据和密钥。** 数据在卷中，密钥在名为 `platypus-kek` 的 Secret 中。密钥丢失后，服务端 CA 的私钥无法恢复，
请另外保存一份密钥。

**升级。** 先[备份](backup.md)。然后使用新版本的 chart：

```bash
helm upgrade platypus oci://ghcr.io/wangyihang/charts/platypus --version <new version> \
  -n platypus --reset-then-reuse-values
```

**卸载**，所有数据和密钥也会一起删除：

```bash
helm uninstall platypus -n platypus
kubectl delete namespace platypus
```

Ingress、自己的证书、多副本和监控见 [Kubernetes 部署](deploy-kubernetes.md)。

## 演示环境

[deploy/compose/demo/compose.yaml](../../deploy/compose/demo/compose.yaml) 会用容器启动服务端和三台演示主机，
只能从你自己的电脑访问。需要 Docker 28 或更新版本。演示主机预置了一些配置错误，供 Platypus 检查。可查看的内容、
容器的权限以及会离开本地电脑的数据，见[单独的说明](https://platypus.overflow.host/zh/try/)。

在一个空目录中运行（在 Windows PowerShell 中，请把 `curl` 写成 `curl.exe`）：

```sh
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/demo/compose.yaml
docker compose up -d
```

打开 `https://localhost:9443`，用下面的命令显示的用户名和密码登录：

```sh
docker compose logs password
```

**删除**，所有数据也会一起删除：

```sh
docker compose down --volumes
```

如果下载的镜像也要删除，请改用下面这条命令，其他容器正在使用的镜像不会被删除：

```sh
docker compose down --volumes --rmi all
```

## 添加第一台主机

在网页界面打开项目，点击**添加主机**，会得到一条要在主机上运行的命令。
agent 已经包含在 Docker 镜像中；使用单个文件或 Helm 时，服务端会在第一次需要时从 GitHub 下载。执行后，主机会出现在
*主机*列表中，等待**批准**。

如果没有可用的机器，可以在任何一台安装了 Docker 的机器上用容器代替。以下命令会打开容器中的 shell，
将服务端提供的命令粘贴到其中运行即可：

```sh
docker run --rm -it --hostname guest-1 --cap-drop ALL --security-opt no-new-privileges --memory 256m --pids-limit 200 buildpack-deps:26.04-curl
```

输入 `exit` 退出后，容器会自动删除。该主机仍保留在列表中，显示为离线；如需移出列表，请打开该主机并点击**归档主机…**。
