# 2.7.0 的新内容

这里列出下一个版本有、而 v2.6.0 没有的变化。每一处变化，以及相关的接口和设置，都写在[更新日志](../../CHANGELOG.md)中。

- **从更早的版本升级**：还需阅读所跳过的各个版本的“新内容”页面：[v2.6.0](https://github.com/WangYihang/Platypus/blob/v2.6.0/docs/zh/whats-new.md#升级之前)、
  [v2.5.0](https://github.com/WangYihang/Platypus/blob/v2.5.0/docs/zh/whats-new.md#升级之前)、
  [v2.4.0](https://github.com/WangYihang/Platypus/blob/v2.4.0/docs/zh/whats-new.md#升级之前)和
  [v2.3.0](https://github.com/WangYihang/Platypus/blob/v2.3.0/docs/zh/whats-new.md#升级之前)。
- **1.x 版本**：2.x 版本是另一个程序，无法从 1.x 版本升级。见本页最后一节。

## 升级之前

升级的步骤和退回的方法，见[升级服务端](upgrading.md#从-v260-升级到-v270)。

- **每次都要先备份。** [用一条命令升级](upgrading.md#用一条命令升级)时，会自动备份；使用 PostgreSQL 时，请先自己导出数据库。
- **服务端升级后，再升级 agent。** 已有的 agent 可以继续使用，但插件的设置和直连复制需要新版 agent。
- **直连复制还需要新版 `platypus-cli`**，并且服务端端口（默认 9443）要开放 UDP。
- **暂时没有可以下载的桌面应用。** 请使用网页界面，或者用源代码[自己构建](../../desktop/README.md#build)。

### 升级后自动生效的变化

- **预设和安装链接的 `plugin_specs` 不能再引用密钥**，服务端会拒绝。以前，这种引用会原样发给 agent，不起作用。
- **服务端停止或重启时，终端会立即结束**，远程桌面、SSH 连接和端口转发同样如此，与 `PLATYPUS_SHUTDOWN_GRACE` 的设置无关。
  只有请求、命令和文件传输会[使用这段时间](upgrading.md#服务端收到-sigterm-后的处理过程)。

直连复制默认关闭。只有在标签页中打开主机后，才会出现标签页。

## v2.6.0 之后的新内容

### 同时打开多台主机

- [在标签页中打开主机](hosts.md#同时打开多台主机)。每个标签页保留各自的页面、筛选条件和远程桌面，并显示主机是否离线，以及未结束告警的数量。
- 可以并排显示两台主机，便于比较。两边显示同一个页面，图表使用相同的刻度。

### 插件的设置和密钥

- 在主机的*插件*页面[填写插件的设置](plugins/USERS.md#设置和密钥)。
- 密码和令牌使用项目的密钥，按名称选择。agent 只把密钥的值保存在内存中。
- 插件会得到密钥的值，能控制主机的人也可以读取它。对话框会显示插件可以访问哪些地址。
- 更换或吊销密钥后，使用它的插件会立即收到变化。

### 大文件

- [`platypus-cli cp` 可以在你的电脑和主机之间直接复制大文件](command-line.md#直接复制大文件)，前提是这样比经过服务端更快。直连中断时，会继续经过服务端复制。
- 需要管理员先为服务端开启，再为项目开启。复制权限仍由服务端控制，每次复制均有记录。

### 服务端重启

- 服务端停止时不再等待已打开的终端。终端的标签页[会保留，并说明结束的原因](upgrading.md#服务端收到-sigterm-后的处理过程)；服务端和主机恢复连接后，可以在那里打开新的终端。
- 重启或连接中断后，[浏览器中的下载会继续](transfers.md#断开后继续下载)。文件夹的打包下载会从头开始。

### 用户

- [所有用户都可以删除](permissions.md#删除用户)，包括创建过项目或传输过文件的用户。所有访问会立刻结束，历史记录会保留名称，显示为*ada（已删除）*。

## 2.6.0 的新内容

v2.6.0 是 v2.5.0 之后的版本。升级步骤见[升级服务端](upgrading.md#从-v250-升级到-v260)。

### 主机自动加入

- 使用[加入密钥](join-key.md)，新主机可以自动加入项目：运行 `platypus-agent join <key>`，或者把密钥放在镜像的文件中。不需要填写服务端地址，也不需要批准。
  新主机会在所在网络中查找此项目的主机并通过它注册；如果密钥包含服务端地址，也可以直接使用该地址。
- **此功能默认关闭。** 请在每个项目的*设置 → 通用 → 加入密钥*中开启。需要在网络中查找主机时，还要为服务端和项目开启[经由其他主机连接](hosts-behind-hosts.md#开启)。
- 应答的主机和新主机都需要 v2.6.0 的 agent。
- 除非另行设置，密钥在 30 天后或加入 100 台主机后失效。在*主机 → 注册 → 加入密钥*中创建、查看和吊销密钥。
- **创建者离开后，密钥仍然有效。** 移除成员、修改角色或限制主机时，对话框会列出该成员创建的密钥，方便你吊销。

## 从 1.x 版本迁移

1.x 版本是反弹 shell 管理工具。2.x 版本是另一个程序，用于管理自己的主机。无法从 1.x 版本升级，其 `config.yml` 和连接均不会保留。
请将 2.x 版本作为新程序[安装](install.md)，再用**添加主机**逐台添加。

- **每台主机上运行一个 agent**，由它通过 TLS 连接服务端。新主机要等你批准后才能使用。服务端不再监听反弹 shell。
- **在浏览器中操作**，有用户、角色和项目。1.x 版本的命令行已移除，包括 `Jump`、`Interact` 等命令。
- **REST API 完全不同。** 为 1.x 版本编写的脚本及其 Python SDK 均无法使用。见[使用 REST API](api.md)。

1.x 版本不再提供修复。其最后一个版本 [v1.5.1](https://github.com/WangYihang/Platypus/releases/tag/v1.5.1) 仍可在 GitHub 上获取。GitHub 上还有介绍 1.x 版本的演讲资料：
[KCon 2019](https://github.com/WangYihang/Presentations/blob/master/2019-08-24%20Introduction%20to%20Platypus%20(KCon)/Introduction%20to%20Platypus%20on%20KCon%202019.pdf) 和
[GCSIS 2021](https://github.com/WangYihang/Presentations/blob/master/2021-04-24%20Introduction%20to%20Platypus%20(GCSIS)/Introduction%20to%20Platypus%20on%20GCSIS%202021.pptx)。
