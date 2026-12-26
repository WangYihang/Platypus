# 端口、防火墙和网络中的机器

## 网络

*网络* 显示主机**当前**监听的端口；在 Linux 上，还显示每个端口对应的进程、用户、systemd 服务和容器。
每次均直接从主机读取，不保存，因此主机离线时不显示任何内容。这需要 `rpc:invoke`，要看到容器名还需要 `inventory:read`。

![一台主机的网络视图：每个打开的端口，以及进程、用户、服务和容器](../screenshots/host-network.webp)

- *可访问范围* 说明端口绑定在哪个地址上，不考虑防火墙。
- **UDP 客户端** 标记由内核分配的 UDP 端口。服务如果使用这个范围中的端口，也会这样标记。
- 服务显示为 *登录会话*，表示该进程由用户手动启动。
- Docker 的端口属于 `docker-proxy`。容器来自上次的[采集](software.md#容器)。
- *未找到*：在 agent 可见的进程中，没有进程使用该端口。agent 不以 root 运行时，只能查看自身用户的进程。
- 查找进程时最多检查 50,000 个打开的文件，达到上限后停止查找，并显示提示。

**不包括**：其他网络命名空间，例如容器未发布的端口；只由防火墙转发的端口（不使用 `userland-proxy` 的 Docker、Kubernetes 的 NodePort）；
Unix socket 和原始 socket。在 macOS 和 Windows 上，端口没有进程。

## 网络安全

*网络安全* 显示主机上可被访问的服务、防火墙对其他流量的处理方式、所用的 DNS 服务器，以及主机上的 TLS 证书。

**不扫描，不查询，也不连接任何东西。** 采集程序只读取文件、`/proc`，以及 `nft` 和 `iptables-save` 的规则。

| 检查项（`network_security.…`） | 严重程度 |
|---|---|
| 其他主机可以访问通常没有登录验证的服务 `data_service_exposed`：Docker API、Redis、Memcached、MongoDB、Elasticsearch、etcd、CouchDB、ZooKeeper 或只读 kubelet 的端口 | 高；有 `default_deny` 时为中 |
| 其他主机可以访问数据库 `database_exposed`：MySQL、PostgreSQL、SQL Server、Oracle、Cassandra | 中；有 `default_deny` 时为低 |
| 其他主机可以访问以明文传输密码的服务 `cleartext_service_exposed`：Telnet、FTP、TFTP、rsh、rlogin、rexec | 中；有 `default_deny` 时为低 |
| 这台主机上没有防火墙过滤入站连接 `no_firewall`：不拦截任何流量，并且有外部可以访问的监听端口 | 中 |
| 防火墙过滤 IPv4，但不过滤 IPv6 `ipv6_not_filtered`：只有 IPv4 是 `default_deny`，而主机有公网 IPv6 地址 | 中 |
| 防火墙只阻止一部分入站连接 `firewall_allows_the_rest`：`partial`，并且有外部可以访问的监听端口 | 低 |
| 证书已过期 `certificate_expired` | 中 |
| 证书即将过期 `certificate_expires_soon`：剩余时间不到有效期的四分之一，并且不超过 30 天 | 低；剩 14 天起为中 |
| 证书的加密强度不够 `weak_certificate`：RSA 少于 2048 位，或者由其他证书用 MD5 或 SHA-1 签名 | 中 |
| 任何用户都能修改这台主机的 DNS 服务器设置 `resolver_file_writable` | 高 |
| 主机使用了不常见的公共 DNS 服务器 `resolver_unknown` | 低 |

- *对外暴露* 是指监听所有地址、公网地址或私有地址。端口只能说明那里通常运行什么，所以可信度是中。
- `default_deny`：没有规则允许的流量，防火墙全部拦截。`partial`：只拦截一部分。Docker 发布的端口不经过这些规则，
  所以 `default_deny` 不会降低它们的严重程度。
- 查找证书的位置是 `/etc/ssl`、`/etc/ssl/certs`、`/etc/pki/tls/certs`、`/etc/nginx/{ssl,certs}`、`/etc/{apache2,httpd}/ssl`、
  `/etc/haproxy/certs`、`/etc/kubernetes/pki` 和 `/etc/letsencrypt/live`，每个文件取第一个证书。同一个文件中的私钥不会发送。

**不包括**：主机以外的防火墙，例如安全组；某个端口是否有规则允许；容器中没有发布端口的服务；`iptables-save` 是 nftables 版本时，
iptables-legacy 的规则；其他位置的证书、二进制格式的证书、Java 和 PKCS #12 证书库中的证书，以及证书是否正在使用。
agent 不以 root 运行时，无法获知端口对应的程序和防火墙的状态。

## 网络中的机器

此功能用于查找主机所在网络中没有 agent 的机器。Linux 保存最近几分钟内响应过主机的机器的地址和 MAC。
*网络邻居* 显示单台主机的记录，*主机资产 → 网络中的机器* 显示整个项目的记录。
**不会向网络发送任何内容**，因此只能发现与主机通信过的机器：通常是网关、数据库和虚拟化平台，而非所有设备。

**它默认关闭。** 可在 *设置 → 数据采集* 中开启，或通过 API 中的[策略](../host-inventory.md#策略)只为单台主机开启。
在办公网络中，请先设置列表的[保留时间](../host-inventory.md#存储和清理)：列表也会包含个人手机及其出现的时间。

| 保存的内容 | 保存到什么时候 |
|---|---|
| 每台主机：MAC、地址、网卡，以及每个地址上次响应的时间 | 这台主机的下一次采集 |
| 每个项目：MAC、地址、首次和最近出现的时间、最近发现该机器的主机，以及标记时填写的备注 | 永久，或者最近一次出现之后 `inventory.neighbours_retention_days` 天；标记过的会保留 |
| 主机自己网卡的 MAC 和地址 | 发生变化，或者主机被删除 |

关闭它不会删除任何内容。每个 MAC 占一行，状态取下面最先符合的一个：

| 状态 | 什么情况 |
|---|---|
| `agent` | MAC 属于项目中的某台主机；默认不显示，需要时可以显示 |
| `expected` | 已由用户标记并填写备注，例如“二楼的打印机”（`hosts:annotate`） |
| `on_server` | 显示为 *服务端已知*：MAC 属于不在本项目中的一台主机。不会显示具体的主机及其所属项目 |
| `router` | 主机通过它向其他网络发送数据 |
| `host_address` | 项目中有主机使用它的 IP 地址，但报告的 MAC 不同 |
| `no_agent` | 以上都不符合 |

- 不包括主机内部的网络，例如 Docker 的网桥。容器中的 agent 无法获取网卡信息，页面会说明。
- 由软件生成的 MAC（例如虚拟机和手机的 MAC）标为 *随机生成*。同一台机器之后可能使用新的 MAC，并显示为新的一行。
- 一个 MAC 对应大量 IPv4 地址时，通常是代替其他机器应答的路由器。只保留最近的 100 个地址。
- agent 版本过低时，服务端只有主机主网卡的信息，主机的其他网卡可能显示为 `no_agent`。请升级 agent。
- 网络中的任何人都可以伪造 MAC 和地址。
- 一个项目有 10,000 台机器后，不再加入新的机器，页面会说明。

这里没有安全问题，不显示厂商名称，也不查询域名。不支持 macOS 和 Windows。
