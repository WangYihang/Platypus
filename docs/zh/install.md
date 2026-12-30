# 安装

服务端有四种运行方式：

| 方式 | 适合的情况 |
|---|---|
| [单个文件](#单个文件) | 试用，或不使用容器、直接作为系统服务运行 |
| [Docker](#docker) | 已安装 Docker，使用单个容器运行 |
| [Docker Compose](#docker-compose) | 使用 Docker 长期运行 |
| [Helm](#helm) | 有 Kubernetes 集群 |

请将命令中的 `platypus.example.com` 替换为服务端的域名或地址，浏览器和主机必须能通过该地址访问
9443 端口。服务端使用自己生成的证书，因此浏览器会提示一次证书不受信任。
服务端接入不可信网络之前，请先阅读[安全加固](hardening.md)。

## 单个文件

支持 Linux 和 macOS，amd64 和 arm64。

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
platypus-server
```

**创建管理员。** 服务端会打印访问地址和一个密钥。打开地址，粘贴密钥，也就是链接中
`#bootstrap=` 后面的部分。

**长期运行（使用 systemd 的 Linux）。** 停止上面启动的服务端，再创建系统服务。该服务使用全新的数据：

```bash
sudo platypus-server install --external-addr platypus.example.com:9443
```

几秒后，打开 `https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
sudo cat /var/lib/platypus/bootstrap.secret
```

**升级。** 先[备份](backup.md)。重新运行上面的 `curl` 命令，再重新启动服务端；
如果是系统服务，运行 `sudo systemctl restart platypus-server`。

完整说明见[快速开始](quickstart.md)。

## Docker

```bash
docker run -d --name platypus --restart unless-stopped --stop-timeout 40 \
  -p 9443:9443 -p 9443:9443/udp -v platypus_data:/app/data \
  -e PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 \
  ghcr.io/wangyihang/platypus-server:v2.11.0
```

**创建管理员。** 打开 `https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
docker cp platypus:/app/data/bootstrap.secret - | tar -xO
```

**升级。** 先[备份](backup.md)。用 `docker stop platypus && docker rm platypus` 删除容器（数据会保留），
再用新版本号重新运行第一条命令。

## Docker Compose

在一个空目录中运行：

```bash
curl -fsSLO https://github.com/WangYihang/Platypus/releases/latest/download/compose.yaml
echo PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 > .env
docker compose up -d --wait
```

**创建管理员。** 打开 `https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO
```

**升级。** 使用[升级脚本](upgrading.md#用一条命令升级)，脚本会先备份。

完整说明（包括自动 HTTPS 和监控）见[用 Docker Compose 部署](deploy-compose.md)。

## Helm

需要 `helm`（3.14 或更新版本）、默认的 StorageClass，以及能给 LoadBalancer 分配地址的集群：

```bash
helm install platypus oci://ghcr.io/wangyihang/charts/platypus --version 2.11.0 \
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

**升级。** 先[备份](backup.md)。然后运行：

```bash
helm upgrade platypus oci://ghcr.io/wangyihang/charts/platypus --version <new version> \
  -n platypus --reset-then-reuse-values
```

完整说明（包括 Ingress 和自己的证书）见 [Kubernetes 部署](deploy-kubernetes.md)。

## 添加第一台主机

在网页界面打开项目，点击**添加主机**，会得到一条要在主机上运行的命令。使用单个文件时，
服务端此时需要访问 GitHub，以下载 agent。执行后，主机会出现在*主机*列表中，等待**批准**。

如果没有可用的机器，可以在任何一台安装了 Docker 的机器上用容器代替。以下命令会打开容器中的 shell，
将服务端提供的命令粘贴到其中运行即可：

```sh
docker run --rm -it --hostname guest-1 --cap-drop ALL --security-opt no-new-privileges --memory 256m --pids-limit 200 buildpack-deps:26.04-curl
```

输入 `exit` 退出后，容器会自动删除。该主机仍保留在列表中，显示为离线；如需移出列表，请打开该主机并点击**归档主机…**。

## 备份

添加主机后，请设置[备份](backup.md)。加密服务端 CA 私钥的密钥一旦丢失，所有 agent 都需要重新安装；备份中包含该密钥。
另见[数据和密钥的位置](configuration.md#数据和密钥的位置)。

## 演示环境

[deploy/compose/demo/compose.yaml](../../deploy/compose/demo/compose.yaml) 会用容器启动服务端和三台演示主机，
只能从你自己的电脑访问。需要 Docker 28 或更新版本。容器的权限以及会离开本地电脑的数据，
见[单独的说明](https://platypus.overflow.host/zh/try/)。

<details><summary>命令</summary>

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

</details>

## 卸载

以下命令会删除服务端及其全部数据和密钥，但保留已下载的镜像。主机上的 agent 不会随之删除，请先在主机在线时，
在网页界面中[移除主机](agent-link.md#停止-agent-或移除主机)。

<details><summary>单个文件</summary>

停止服务端，然后在启动它时所在的目录中运行：

```bash
sudo rm /usr/local/bin/platypus-server
rm -r data
```

</details>

<details><summary>单个文件，作为系统服务</summary>

```bash
sudo systemctl disable --now platypus-server
sudo rm -rf /etc/systemd/system/platypus-server.service /etc/platypus /var/lib/platypus /var/lib/private/platypus
sudo rm -f /usr/local/bin/platypus-server /usr/local/bin/platypus-server.old
```

</details>

<details><summary>Docker</summary>

```bash
docker rm -f platypus
docker volume rm platypus_data
```

</details>

<details><summary>Docker Compose</summary>

在 `compose.yaml` 所在的目录中运行：

```bash
docker compose down --volumes
```

</details>

<details><summary>Helm</summary>

```bash
helm uninstall platypus -n platypus
kubectl delete namespace platypus
```

</details>
