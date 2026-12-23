# 端口、防火墙和网络中的机器

## 网络

*网络* 显示主机**现在**监听哪些端口；在 Linux 上，还显示每个端口背后的进程、用户、systemd 服务和容器。
每次都直接从主机读取，不保存，所以主机离线时看不到任何内容。这需要 `rpc:invoke`，要看到容器名还需要 `inventory:read`。

![一台主机的网络视图：每个打开的端口，以及进程、用户、服务和容器](../../screenshots/host-network.png)

- *可访问范围* 说明端口绑定在哪个地址上，不考虑防火墙。
- **UDP 客户端** 标记由内核分配的 UDP 端口。服务如果使用这个范围里的端口，也会这样标记。
- 服务显示为 *登录会话*，说明是有人手动启动的。
- Docker 的端口属于 `docker-proxy`。容器来自上次的[采集](software.md#容器)。
- *未找到*：agent 能看到的进程都没有这个端口。agent 不是以 root 运行时，只能看到自己用户的进程。
- 查找进程时，检查 50,000 个打开的文件后停下，并会说明。

**不包括**：其他网络命名空间，比如容器没有发布的端口；只由防火墙转发的端口（不使用 `userland-proxy` 的 Docker、Kubernetes 的 NodePort）；
Unix socket 和原始 socket。在 macOS 和 Windows 上，端口没有进程。

## 网络安全

*网络安全* 显示主机上什么可以被访问到、防火墙怎样处理其他流量、向哪些 DNS 服务器查询，以及主机上的 TLS 证书。

**不扫描，不查询，也不连接任何东西。** 采集程序只读取文件、`/proc`，以及 `nft` 和 `iptables-save` 的规则。

| 检查项（`network_security.…`） | 严重程度 |
|---|---|
| 其他主机可以访问通常没有登录验证的服务 `data_service_exposed`：Docker API、Redis、Memcached、MongoDB、Elasticsearch、etcd、CouchDB、ZooKeeper 或只读 kubelet 的端口 | 高；有 `default_deny` 时为中 |
| 其他主机可以访问数据库 `database_exposed`：MySQL、PostgreSQL、SQL Server、Oracle、Cassandra | 中；有 `default_deny` 时为低 |
| 其他主机可以访问以明文传输密码的服务 `cleartext_service_exposed`：Telnet、FTP、TFTP、rsh、rlogin、rexec | 中；有 `default_deny` 时为低 |
| 这台主机上没有防火墙过滤入站连接 `no_firewall`：什么都不拦截，并且有外部可以访问的监听端口 | 中 |
| 防火墙过滤 IPv4，但不过滤 IPv6 `ipv6_not_filtered`：只有 IPv4 是 `default_deny`，而主机有公网 IPv6 地址 | 中 |
| 防火墙只阻止一部分入站连接 `firewall_allows_the_rest`：`partial`，并且有外部可以访问的监听端口 | 低 |
| 证书已过期 `certificate_expired` | 中 |
| 证书即将过期 `certificate_expires_soon`：剩余时间不到有效期的四分之一，并且不超过 30 天 | 低；剩 14 天起为中 |
| 证书的加密强度不够 `weak_certificate`：RSA 少于 2048 位，或者由别的证书用 MD5 或 SHA-1 签名 | 中 |
| 任何用户都能修改这台主机使用的 DNS 服务器 `resolver_file_writable` | 高 |
| 主机使用的公共 DNS 服务器不在常见之列 `resolver_unknown` | 低 |

- *对外暴露* 是指监听所有地址、公网地址或私有地址。端口只能说明那里通常运行什么，所以可信度是中。
- `default_deny`：没有规则允许的流量，防火墙全部拦截。`partial`：只拦截一部分。Docker 发布的端口不经过这些规则，
  所以 `default_deny` 不会降低它们的严重程度。
- 查找证书的位置是 `/etc/ssl`、`/etc/ssl/certs`、`/etc/pki/tls/certs`、`/etc/nginx/{ssl,certs}`、`/etc/{apache2,httpd}/ssl`、
  `/etc/haproxy/certs`、`/etc/kubernetes/pki` 和 `/etc/letsencrypt/live`，每个文件取第一个证书。同一个文件里的私钥不会发送。

**不包括**：主机以外的防火墙，比如安全组；某个端口有没有规则允许；容器里没有发布端口的服务；`iptables-save` 是 nftables 版本时，
iptables-legacy 的规则；其他位置的证书、二进制格式的证书、Java 和 PKCS #12 证书库里的证书，以及证书有没有在使用。
agent 不是以 root 运行时，不知道是哪个程序，也不知道防火墙的情况。

## 网络中的机器

主机所在的网络里，哪些机器没有 agent？Linux 会记住最近几分钟响应过它的机器的地址和 MAC。
*网络邻居* 显示一台主机看到的，*主机资产 → 网络中的机器* 显示整个项目的。
**不会向网络发送任何内容**，所以只能看到和主机通信过的机器：多半是网关、数据库和虚拟化平台，而不是所有设备。

**它默认关闭。** 可以在 *设置 → 数据采集* 里打开，或者通过 API 里的[策略](../host-inventory.md#策略)只为一台主机打开。
在办公室网络里，请先设置列表[保存多久](../host-inventory.md#存储和清理)：里面也会有个人的手机，以及它们出现的时间。

| 保存的内容 | 保存到什么时候 |
|---|---|
| 每台主机：MAC、地址、网卡，以及每个地址上次响应的时间 | 这台主机的下一次采集 |
| 每个项目：MAC、地址、首次和最近出现的时间、最近是哪台主机看到的，以及标记它的人写的备注 | 永久，或者最近一次出现之后 `inventory.neighbours_retention_days` 天；标记过的会保留 |
| 主机自己网卡的 MAC 和地址 | 发生变化，或者主机被删除 |

关闭它不会删除任何内容。每个 MAC 占一行，状态取下面最先符合的一个：

| 状态 | 什么情况 |
|---|---|
| `agent` | MAC 属于项目里的某台主机；默认不显示，需要时可以显示 |
| `expected` | 有人标记过它，并写了备注，比如“二楼的打印机”（`hosts:annotate`） |
| `on_server` | 显示为 *服务端已知*：MAC 属于不在本项目里的一台主机。不会告诉任何人是哪台主机、属于哪个项目 |
| `router` | 主机通过它向其他网络发送数据 |
| `host_address` | 项目里有主机使用它的 IP 地址，但报告的 MAC 不同 |
| `no_agent` | 以上都不符合 |

- 主机内部的网络，比如 Docker 的网桥，不包括在内。容器里的 agent 看不到网卡，页面会说明。
- 由软件生成的 MAC，比如虚拟机和手机的，会标为 *随机生成*。这台机器下次可能换一个 MAC 出现，成为新的一行。
- 一个 MAC 对应很多 IPv4 地址，多半是在替别的机器应答的路由器。只保留最近的 100 个地址。
- agent 较旧时，服务端只知道主机的主网卡，它的其他网卡可能显示为 `no_agent`。请升级 agent。
- 网络里的任何人都可以伪造 MAC 和地址。
- 一个项目有 10,000 台机器后，不再加入新的机器，页面会说明。

这里没有安全问题，不显示厂商名称，也不查询域名。不支持 macOS 和 Windows。
