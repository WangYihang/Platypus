# 2.5.0 的新内容

这里列出下一个版本有、而 v2.4.0 没有的变化。每一处变化，以及相关的接口和设置，都写在[更新日志](../../CHANGELOG.md)里。

- **从 v2.3.0 或更早的版本升级**：还要看[v2.4.0 带来的变化](https://github.com/WangYihang/Platypus/blob/v2.4.0/docs/zh/whats-new.md#升级之前)；
  从 v2.2.0 或更早的版本升级时，再看[v2.3.0 带来的变化](https://github.com/WangYihang/Platypus/blob/v2.3.0/docs/zh/whats-new.md#升级之前)。
- **第 1 版**：第 2 版是另一个程序，不能从第 1 版升级过来。请看本页最后一节。

## 升级之前

升级的步骤和退回的方法，见[升级服务端](upgrading.md#从-v240-升级到-v250)。

- **升级后，所有项目都会开启 [SSH 工具](ssh-tools.md)。** 可以打开终端的成员，也可以对 agent 已升级的主机使用 `ssh`、`scp` 和 VS Code。
  其中[有些操作不会录像](ssh-tools.md#哪些会录像哪些不会)：shell 会录像，`scp`、VS Code 和不带终端的命令不会。
  如果要求所有会话都有录像，请在升级 agent 之前，先在项目里关闭 SSH 工具。
- **服务端端口还需要开放 UDP**（默认 9443）。这样 agent 可以从你的服务端得知自己的公网地址，不必询问网站。
  [操作步骤](upgrading.md#从-v240-升级到-v250)很短。不开放时，主机仍和以前一样工作。
- **每次都要先备份。** [用一条命令升级](upgrading.md#用一条命令升级)时，会自动备份；使用 PostgreSQL 时，请先自己导出数据库。
- **服务端升级后，再升级 agent。** 已有的 agent 可以继续使用，但 SSH 工具、STUN，以及识别拖入文件的目标文件夹和用户，都需要新版 agent。
- **暂时没有可以下载的桌面应用。** 请使用网页界面，或者用源代码[自己构建](../../desktop/README.md#build)。

### 升级后自动生效的变化

- **SSH 工具默认开启**，已有的项目和新项目都一样。
- **服务端会监听 UDP 9443**，只告诉 agent 它的来源地址，不提供其他信息。`--stun-listen=off` 可以关闭。
- **主机显示的公网地址可能与以前不同**，也可能有多个；每个地址下面会说明是怎样得到的。
- **服务端前面有 `--trusted-proxy` 里的代理时，出口 IP** 改为主机自己的地址，不再是代理的地址。
- **服务端停止或重启时，终端会立刻结束**，远程桌面、SSH 连接和端口转发也一样，`PLATYPUS_SHUTDOWN_GRACE` 设得再长也不会保留。
  只有请求、命令和文件传输会[使用这段时间](upgrading.md#服务端收到-sigterm-后做什么)。

## v2.4.0 之后的新内容

### 用自己的 SSH 工具

- 在自己的电脑上，[用 `ssh`、`scp`、`rsync`、`git` 和 VS Code](ssh-tools.md) 操作项目里的所有主机，包括 Windows 主机。
  `platypus-cli ssh setup` 会把主机写入你的 SSH 配置，之后运行 `ssh web-01` 即可连接。
- 主机不需要 SSH 服务，也不需要开放端口；你也不需要密钥。
- [使用的主机用户](ssh-tools.md#你在主机上是谁)和所需的权限，都与 Platypus 的终端相同。
- `ssh -L` 可以访问[主机自己的端口](ssh-tools.md#主机的端口)。
- 主机页面提供这些命令，并显示谁连接过、运行过什么命令。

### 文件

- [把文件和文件夹拖到](transfers.md#拖入文件)终端、远程桌面或*文件*页面上即可上传，一次最多 1000 个文件。
- 拖到终端上时，文件传到 shell 当前所在的文件夹；拖到桌面上时，传到下载文件夹。文件属于正在那里操作的用户。
- 松开之前，页面会显示目标文件夹和用户。不能确定时，页面会先询问。

### 主机

- [公网地址](hosts.md#公网地址)优先从 agent 的连接或你的服务端得到。只有两者都没有结果时，agent 才会询问网站，也可以关闭这项查询。

## 如果你用过第 1 版

第 1 版是反弹 shell 管理工具。第 2 版是另一个程序，用来管理你自己的主机。不能从第 1 版升级过来，它的 `config.yml` 和连接都不会保留。
请把第 2 版当作新程序[安装](install.md)，再用**添加主机**逐台添加。

- **每台主机上运行一个 agent**，由它通过 TLS 连接服务端。新主机要等你批准后才能使用。服务端不再监听反弹 shell。
- **在浏览器里操作**，有用户、角色和项目。第 1 版的命令行，包括 `Jump`、`Interact` 等命令，已经没有了。
- **REST API 完全不同。** 为第 1 版写的脚本和它的 Python SDK 都不能用。见[使用 REST API](api.md)。

第 1 版不会再有修复。它的最后一个版本 [v1.5.1](https://github.com/WangYihang/Platypus/releases/tag/v1.5.1) 仍可以在 GitHub 上找到。介绍第 1 版的演讲资料也在那里：
[KCon 2019](https://github.com/WangYihang/Presentations/blob/master/2019-08-24%20Introduction%20to%20Platypus%20(KCon)/Introduction%20to%20Platypus%20on%20KCon%202019.pdf) 和
[GCSIS 2021](https://github.com/WangYihang/Presentations/blob/master/2021-04-24%20Introduction%20to%20Platypus%20(GCSIS)/Introduction%20to%20Platypus%20on%20GCSIS%202021.pptx)。
