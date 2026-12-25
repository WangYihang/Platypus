# 2.2.0 的新内容

这里列出从 v2.1.0 升级到 v2.2.0 有哪些变化。每一处变化，以及相关的接口和设置，都写在[更新日志](../../CHANGELOG.md)里。

- **从 v2.0.0 升级**：还要看[v2.1.0 带来的变化](https://github.com/WangYihang/Platypus/blob/v2.1.0/docs/zh/whats-new.md#升级之前)。
- **第 1 版**：第 2 版是另一个程序，不能从第 1 版升级过来。请看本页最后一节。

## 升级之前

升级的步骤和退回的方法，见[升级服务端](upgrading.md#从-v210-升级到-v220)。

- **每次都要先备份。** [用一条命令升级](upgrading.md#用一条命令升级)时，会自动备份；使用 PostgreSQL 时，请先自己导出数据库。
- **不再有 Swagger UI。** 原来的地址会转到*帮助*里的 API 参考，需要先登录。程序仍然可以从 `/swagger/doc.json` 读取接口描述。
- **浏览器里有两处快捷键变了**：新建文件夹是 `Alt+N`；切换服务端只能用 `Alt` 加数字。桌面应用里仍然可以用 `Ctrl`。
- **JSON webhook 有新的取值**：告警的 `event` 还可能是 `taken` 或 `released`。如果你的程序把 `opened` 以外的值都当作告警结束，需要修改。
- **暂时没有可以下载的桌面应用。** 请使用网页界面，或者用源代码[自己构建](../../desktop/README.md#build)。
- **不需要升级 agent**，就能使用本页的所有新功能。要在命令行里打开容器的终端，需要新版 `platypus-cli`。

## v2.1.0 之后的新内容

### 远程桌面

- [在浏览器里使用主机的桌面](remote-desktop.md)：Windows 使用 RDP，其他系统使用已经在运行的 VNC 服务。由管理员开启，服务端和每个项目都要开启。
  已在 Windows Server 2022 上试过，还没有在 macOS 上试过。
- 每次使用桌面都会录像，包括所有输入，除非服务端关闭了录像。播放时会显示指针、点击和按键。

### 终端

- 播放[终端录像](terminal.md#录像)时会显示按键，只有有权查看输入内容的人能看到。
- 终端会如实显示是否正在录像，录像无法写入时也会说明。
- 打开的终端或桌面会让你保持登录，最长到登录后 30 天。

### 用户和访问

- [用链接邀请他人](permissions.md#邀请链接和设置新密码的链接)：打开链接的人自己选择用户名和密码。忘记密码时，也用这样的链接设置新密码。
- [会自动结束的访问](permissions.md#会自动结束的访问)：适合只来帮忙一周的人。

### 协作

- [谁正在操作主机](hosts.md#谁正在操作主机)：主机页面会显示打开的终端、正在进行的传输和任务；重启或停止之前会先询问，并列出其他人。
- 对告警选择[*由我处理*](alerts.md#谁在处理告警)后，其他人就知道不必再看；还可以写下原因。同一台主机再次发生同样的问题时，会显示这些评论。

### SSH 公钥

- 一次[在多台主机上添加或移除公钥](inventory/access.md#添加和移除公钥)，例如有人离职时。如果移除后没有人能登录某台主机，会先等待你批准；*恢复…*可以还原原来的文件。

### 帮助和 API

- 用户菜单里的**帮助**包含当前运行版本的使用指南，有中文和英文，可以搜索，没有互联网时也能查看。
- [API 参考](https://platypus.execve.workers.dev/zh/docs/api-reference/)在帮助和网站里都有：每个接口的参数、响应和所需权限，以及 curl、各语言 SDK 和 `platypus-cli` 的示例。

### 只用键盘操作

- 每个页面都有[键盘快捷键](keyboard.md)：按 `?` 查看当前页面可用的快捷键；`Ctrl+K` 还可以搜索使用指南里的章节。
- 打开第一个页面时，需要下载的代码更少。使用 SQLite 时，在大量命令历史里搜索，速度大约是以前的三倍。

### 容器

- 可以在网页界面里或用 `platypus-cli` [在容器里打开终端](inventory/software.md#container-terminal)，支持 Docker 和 Podman。和主机上的终端一样会录像。

### 脚本

- [现成脚本](scripts.md#现成脚本)：十个，用于清理旧日志、安装 Docker、添加用户等常见工作。会删除内容的脚本，默认只显示将要删除什么。
- [在新主机上运行脚本](scripts.md#新主机)：此后批准的每台主机都会运行一次，可以是所有主机，也可以只是带某个标签的主机。

### 告警

- [中文消息](alerts.md#渠道)：每个通知渠道可以选择中文或英文。已有的渠道仍然使用英文。
- 每周向渠道发送[摘要](alerts.md#每周摘要)：快满的磁盘、未安装的更新、一周内的告警和不再连接的主机。

## 如果你用过第 1 版

第 1 版是反弹 shell 管理工具。第 2 版是另一个程序，用来管理你自己的主机。不能从第 1 版升级过来，它的 `config.yml` 和连接都不会保留。
请把第 2 版当作新程序[安装](install.md)，再用**添加主机**逐台添加。

- **每台主机上运行一个 agent**，由它通过 TLS 连接服务端。新主机要等你批准后才能使用。服务端不再监听反弹 shell。
- **在浏览器里操作**，有用户、角色和项目。第 1 版的命令行，包括 `Jump`、`Interact` 等命令，已经没有了。
- **REST API 完全不同。** 为第 1 版写的脚本和它的 Python SDK 都不能用。见[使用 REST API](api.md)。

第 1 版不会再有修复。它的最后一个版本 [v1.5.1](https://github.com/WangYihang/Platypus/releases/tag/v1.5.1) 仍可以在 GitHub 上找到。介绍第 1 版的演讲资料也在那里：
[KCon 2019](https://github.com/WangYihang/Presentations/blob/master/2019-08-24%20Introduction%20to%20Platypus%20(KCon)/Introduction%20to%20Platypus%20on%20KCon%202019.pdf) 和
[GCSIS 2021](https://github.com/WangYihang/Presentations/blob/master/2021-04-24%20Introduction%20to%20Platypus%20(GCSIS)/Introduction%20to%20Platypus%20on%20GCSIS%202021.pptx)。
