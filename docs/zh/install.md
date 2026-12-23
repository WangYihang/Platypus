# 安装

服务端有四种运行方式。如果只想先看看 Platypus 是什么样，可以先运行[容器里的演示](#只想先看看)，
看完用一条命令就能全部删除。

| 方式 | 适合的情况 |
|---|---|
| [单个文件](#单个文件) | 想先试一试，或者不用容器、直接作为系统服务运行 |
| [Docker](#docker) | 已经有 Docker，想用一个容器运行 |
| [Docker Compose](#docker-compose) | 想用 Docker 长期运行 |
| [Helm](#helm) | 有 Kubernetes 集群 |

四种方式目前装到的都是 2.0.0-rc.1，还是测试版：请先在内网试用，不要放到公网上。
下一个版本会带来安全方面的改进。

请把命令里的 `platypus.example.com` 换成你的服务器的域名或地址：浏览器和主机都要能通过它访问
9443 端口，之后每条安装 agent 的命令里也会用到它。服务端使用自己生成的证书，
所以浏览器会提示一次证书不受信任。

## 单个文件

支持 Linux 和 macOS，amd64 和 arm64。

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
platypus-server
```

**创建管理员。** 服务端会打印访问地址和一个密钥。打开地址，粘贴密钥，也就是链接中
`#bootstrap=` 后面的部分。密钥也保存在 `./data/bootstrap.secret`。

**数据和密钥。** 都在启动时所在目录的 `./data` 里。其中 `./data/ca.kek` 能解开服务端 CA 的私钥。
试用时这样放没有问题。

**长期运行（使用 systemd 的 Linux）。** 下面的命令会创建一个系统服务，数据和密钥分开存放：
`/var/lib/platypus` 和 `/etc/platypus/ca.kek`。它从空白状态开始，不会带上 `./data` 里的内容。

```bash
sudo platypus-server install --external-addr platypus.example.com:9443
sudo cat /var/lib/platypus/bootstrap.secret
```

**升级。** 先[备份](upgrading.md)。重新运行上面的 `curl` 命令，再重新启动服务端；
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
  -p 9443:9443 -v platypus_data:/app/data \
  -e PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 \
  ghcr.io/wangyihang/platypus-server:v2.0.0-rc.1
```

**创建管理员。** 打开 `https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
docker cp platypus:/app/data/bootstrap.secret - | tar -xO
```

**数据和密钥。** 都在 `platypus_data` 这个卷里。拿到这个卷的副本，也就拿到了能解开服务端 CA 私钥的
`ca.kek`。如果你在意这一点，请用 [Docker Compose](#docker-compose)，它把两者分开存放。

**升级。** 先[备份](upgrading.md)。然后删除容器（卷会保留），再用新版本号重新运行第一条命令：

```bash
docker stop platypus && docker rm platypus
```

**卸载**，所有数据也会一起删除：

```bash
docker rm -f platypus
docker volume rm platypus_data
```

## Docker Compose

在一个空目录里运行：

```bash
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/quick/compose.yaml
echo PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 > .env
docker compose up -d --wait
```

**创建管理员。** 打开 `https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO
```

**数据和密钥。** 服务端会自己生成密钥，放在单独的卷 `platypus_platypus_key` 里，数据在
`platypus_platypus_data` 里。这样只拿到数据的人解不开服务端 CA 的私钥。密钥丢了，这些私钥也就没了，
所以请另外保存一份：

```bash
docker compose cp platypus-server:/home/nonroot/ca.kek - | tar -xO
```

**升级。** 先[备份](upgrading.md)。这个文件里写的总是最新版本，所以重新下载再启动即可：

```bash
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/quick/compose.yaml
docker compose up -d --wait
```

**卸载**，所有数据和密钥也会一起删除：

```bash
docker compose down --volumes
```

用于生产环境时，如果需要使用自己的密钥、自动 HTTPS 和监控，请用[完整的 Compose 配置](deploy-compose.md)。
它可以[接着使用这里的数据](deploy-compose.md#沿用简易-compose-文件的数据)。

## Helm

需要 `helm`（3.14 或更新版本）、`git`、默认的 StorageClass，以及能给 LoadBalancer 分配地址的集群。
目前还不能直接拉取 chart，所以要先下载源码：

```bash
git clone --depth 1 --branch v2.0.0-rc.1 https://github.com/WangYihang/Platypus
Platypus/deploy/helm/deps.sh
helm install platypus Platypus/deploy/helm/platypus -n platypus --create-namespace \
  --set externalAddr=platypus.example.com:9443 --set service.type=LoadBalancer \
  --set observability.enabled=false
```

从 2.0.0-rc.2 起（还没有发布），前两条命令就不需要了，chart 的地址是
`oci://ghcr.io/wangyihang/charts/platypus`。

**创建管理员。** 让域名指向服务的地址（用 `kubectl -n platypus get service platypus` 查看），打开
`https://platypus.example.com:9443`，粘贴下面命令显示的密钥：

```bash
kubectl -n platypus rollout status statefulset/platypus
kubectl -n platypus debug -q -i platypus-0 --image=busybox:1.37 \
  --target=platypus --profile=restricted -- cat /proc/1/root/app/data/bootstrap.secret
```

**数据和密钥。** 数据在卷里，密钥在名为 `platypus-kek` 的 Secret 里。密钥丢了，服务端 CA 的私钥也就没了，
所以请另外保存一份。

**升级。** 先[备份](upgrading.md)。然后使用新版本的 chart：

```bash
helm upgrade platypus Platypus/deploy/helm/platypus -n platypus --reset-then-reuse-values
```

**卸载**，所有数据和密钥也会一起删除：

```bash
helm uninstall platypus -n platypus
kubectl delete namespace platypus
```

Ingress、自己的证书、多副本和监控见 [Kubernetes 部署](deploy-kubernetes.md)。

## 只想先看看

[deploy/compose/demo/compose.yaml](../../deploy/compose/demo/compose.yaml) 会用容器启动服务端和三台演示主机，
只能从你自己的电脑访问。需要 Docker 28 或更新版本。演示主机里放了一些编造的配置错误，供 Platypus 检查。可以看什么、
这些容器能做什么、哪些数据会离开你的电脑，见[单独的说明](https://platypus.execve.workers.dev/zh/try/)。

在一个空目录里运行（在 Windows PowerShell 里，请把 `curl` 写成 `curl.exe`）：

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

在网页界面打开项目，点击 **Enroll agent**，会得到一条要在主机上运行的命令。
agent 已经包含在 Docker 镜像里；使用单个文件或 Helm 时，服务端会在第一次需要时从 GitHub 下载。执行后，主机会出现在
*Hosts* 里，等你点击 **Approve** 批准。

只有管理员同意后，Platypus 才会发送使用统计，内容见[单独的说明](https://platypus.execve.workers.dev/zh/usage-statistics/)。

如果手头没有合适的机器，可以在任何一台装了 Docker 的机器上用容器代替。下面的命令会打开容器里的 shell，
把服务端给出的命令粘贴进去运行即可：

```sh
docker run --rm -it --hostname guest-1 --cap-drop ALL --security-opt no-new-privileges --memory 256m --pids-limit 200 buildpack-deps:26.04-curl
```

输入 `exit` 退出后，容器会自动删除。这台主机仍在列表里，显示为离线；打开它，点击 **Archive host** 就能移出列表。
