# 发布插件

本文说明怎样让你的插件加入 Platypus 网站的插件目录。目前**还没有开放提交**，这里写的是以后的流程。在那之前，
别人可以[从文件安装你的插件](USERS.md#网页界面)。

源代码、发布的版本和密钥都留在你自己手里。你只需要用 pull request 向本仓库提交一个小文件，写明它们在哪里。
程序会自动检查插件的文件，每个版本都由人审核；通过以后，网站提供的是审核过的那份文件的副本。

## 提交之前

1. 编写、构建并签名插件，见 [AUTHORS.md](AUTHORS.md)。ID 要用属于你的名称开头，例如 `com.example.disk` 或 `io.github.you.disk`。
   `com.platypus.*` 已被占用。
2. 在 `plugin.yaml` 里填写 `name`、`author.name` 和 `license`（各最多 60 个字符）以及 `description`，用 `runtime.os_targets`
   写明用于哪些系统，并且只请求需要的权限。如果用了 `"*"` 和 `/`，审核的人会问原因。
3. `plugin.yaml` 要写成普通的 YAML，不要使用锚点、标签（tag）和 Platypus 不认识的字段。
4. 把 `plugin.yaml`、`.wasm` 和它的 `.minisig` 放在不用登录就能通过 https 下载的地方，例如 GitHub release。
   大小上限依次是 1 MiB、64 MiB 和 8 KiB。

## 要提交的文件

每个插件一个文件，`website/registry/<id>.yaml`：

```yaml
# yaml-language-server: $schema=schema.json
id: com.example.disk
category: look            # look, manage, audit or other
repository: https://github.com/example/disk
public_key: RW...         # the second line of your .pub file
versions:
  - version: 1.0.0
    manifest:
      url: https://github.com/example/disk/releases/download/v1.0.0/plugin.yaml
      sha256: ...         # sha256sum plugin.yaml
    wasm:
      url: https://github.com/example/disk/releases/download/v1.0.0/disk.wasm
      sha256: ...
    signature:
      url: https://github.com/example/disk/releases/download/v1.0.0/disk.wasm.minisig
      sha256: ...
```

名称、作者、说明、支持的系统和权限不用写在里面，它们取自插件的 `plugin.yaml`。

可以先自己检查，需要安装 Go、Node 和 pnpm：

```sh
cd website
pnpm install
pnpm check:registry --base origin/main
```

然后创建一个 pull request，只修改这一个文件。在填写 pull request 的页面地址后面加上
`?expand=1&template=plugin_submission.md`，就会出现需要填写的内容。

**发布新版本**时，在 `versions` 里加一项。原有的不要动：审核过的版本不能修改。

**更换密钥**时，整个文件都要换成新密钥，所以用旧密钥签名的版本必须删除。请在 pull request 里说明为什么更换。

## 自动检查的内容

它会下载每个版本的三个文件，下面任何一条不符合就停止：

- 这个文件符合 [schema](https://github.com/WangYihang/Platypus/blob/main/website/registry/schema.json)，并且没有别人使用这个 key id；
- 每个文件的 sha256 正确，之前版本的文件都没有变；
- 签名用的是这个密钥，签的是这份 wasm 和这份 `plugin.yaml`，并且 `plugin.yaml` 里写的也是这个密钥；
- `plugin.yaml` 里的 ID 和版本与提交的文件一致，并且 agent 能接受它；
- agent 和网站从中读出的权限相同；
- 当前的 agent 具备 wasm 需要的所有主机函数和功能。

然后它会列出每个新版本能做什么，包括每个路径、命令和地址，以及与上一个版本相比有什么变化。

它从不运行插件。只通过 https 下载，只访问公网地址，并且限制大小和时间。

## 给审核的人

1. **先看改动了哪些文件。** 提交插件只会修改 `website/registry` 里的一个文件。如果还改了脚本或 workflow，
   检查程序可能已经不是原来的，它的结果也就不能说明什么。
2. 阅读 *Plugin registry* 任务摘要里的报告，重点看 “Look at” 下面的内容。
3. 发布者真的是他自称的那个人吗？如果是新版本：是发布者提交的吗？签名只能证明这两个文件是密钥的主人制作的，
   不能证明是他要求加入目录的。插件自己的仓库里应该有同样的版本。
4. 按插件自己的说明，每项权限都是必需的吗？它做的事在源代码里能找到吗？
5. 自动检查无法判断 wasm 是不是由那份源代码构建的，也不会查找有害的代码。审核针对的是插件被允许做什么。

要从网站上撤下一个插件或一个版本，把它从文件里删除。服务端下次读取索引后就不再提供它；已经安装它的主机会继续保留。
