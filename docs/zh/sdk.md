# Python、Go 和 TypeScript SDK

用于编写管理主机的程序：列出主机、执行命令、复制文件。三个 SDK 提供相同的简短调用。
它们从 2.1.0 版开始提供，可用于同版本及之后的所有 2.x 版本的服务端。

[English](../sdk.md)

- [选择哪种方式](#选择哪种方式)
- [安装](#安装)
- [连接](#连接)
- [列出主机](#列出主机)
- [执行命令](#执行命令)
- [复制文件](#复制文件)
- [错误和重试](#错误和重试)
- [更多](#更多)

## 选择哪种方式

| 用途 | 选择 |
|---|---|
| 手动操作、shell 脚本 | [`platypus-cli`](command-line.md) |
| Python、Go 或 TypeScript 程序 | SDK |
| Java、C#、Rust、PHP 或 Ruby | [生成的客户端](other-languages.md) |
| 其他语言 | [REST API](api.md) |
| AI 客户端 | [MCP](mcp.md) |

## 安装

| | 需要 | 安装 |
|---|---|---|
| Python | Python 3.11 | `pip install platypus-client` |
| Go | Go 1.26，在一个模块中（`go mod init`） | `go get github.com/WangYihang/Platypus/sdk/go/v2` |
| TypeScript | Node.js 22.18 | `npm install platypus-client` |

更新的版本也可以。运行程序用 `python list_hosts.py`、`go run .` 或 `node list-hosts.ts`。TypeScript SDK 不能用在网页中：那样所有人都能看到令牌。

## 连接

在网页界面打开**账号 → 令牌 → 创建令牌**。只选择程序要使用的那一个项目，只给它需要的[权限](permissions.md#内置角色)。
本页的全部内容需要 `projects:read`、`hosts:read`、`hosts:exec`、`files:read` 和 `files:write`。

SDK 从环境变量读取地址和令牌：

```sh
export PLATYPUS_SERVER=https://platypus.example.com
printf 'Token: '; read -rs PLATYPUS_TOKEN; echo          # not in the shell's history
export PLATYPUS_TOKEN
```

- 如果令牌可以用于多个项目，用 `PLATYPUS_PROJECT` 指定其中一个。
- 如果服务端使用自己的证书，在**账号 → AI 客户端**下载它的 CA 证书，把文件路径写到 `PLATYPUS_CA`。
  证书检查不能关闭：否则中间人就能读到令牌。

## 列出主机

这是一个完整的程序。循环会自动读取列表的每一页。

```python
from platypus_client import Client

client = Client()  # PLATYPUS_SERVER and PLATYPUS_TOKEN

for host in client.hosts():
    print(host.name, "online" if host.online else "offline")
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

func main() {
	client, err := platypus.New() // PLATYPUS_SERVER and PLATYPUS_TOKEN
	if err != nil {
		log.Fatal(err)
	}
	for host, err := range client.Hosts(context.Background(), platypus.Filter{}) {
		if err != nil {
			log.Fatal(err)
		}
		status := "offline"
		if host.Online {
			status = "online"
		}
		fmt.Println(host.Name, status)
	}
}
```

```ts
import { Client } from "platypus-client";

const client = new Client(); // PLATYPUS_SERVER and PLATYPUS_TOKEN

for await (const host of client.hosts()) {
    console.log(host.name, host.online ? "online" : "offline");
}
```

如果只要其中一部分，可以按标签、文字或状态（例如 `offline`）筛选。

下面各节接着使用 `client`。这些代码连同所有导入语句，在仓库中是一个完整的程序：
[Python](../../sdk/python/examples/guide.py)、[Go](../../sdk/go/examples/guide/main.go)、
[TypeScript](../../sdk/typescript/examples/guide.ts)。

## 执行命令

在一台主机上：

```python
host = client.host(sys.argv[1])  # its name, such as web-1
result = host.exec("uname", "-r")
print(result.exit_code, result.stdout)
```

```go
host, err := client.Host(ctx, os.Args[1]) // its name, such as web-1
if err != nil {
	return err
}
result, err := host.Exec(ctx, "uname", "-r")
if err != nil {
	return err
}
fmt.Println(result.ExitCode, result.Stdout)
```

```ts
const host = await client.host(process.argv[2] ?? ""); // its name, such as web-1
const { exitCode, stdout } = await host.exec("uname", "-r");
console.log(exitCode, stdout);
```

- 退出码不是 0 也是正常结果，不是错误。
- 命令不经过 shell。要使用管道或变量，请运行 `sh`，参数是 `-c` 和整行命令。
- 命令最多运行 5 分钟，超过后会被停止。

在带有某个标签的所有主机上，最多 500 台。哪台主机先完成，就先得到它的结果：

```python
task = client.exec("uptime", tags=["role=web"])
for result in task.results():
    print(result.host, result.state, result.stdout)
```

```go
task, err := client.Exec(ctx, platypus.Filter{Tags: []string{"role=web"}}, "uptime")
if err != nil {
	return err
}
for result, err := range task.Results(ctx) {
	if err != nil {
		return err
	}
	fmt.Println(result.Host, result.State, result.Stdout)
}
```

```ts
const task = await client.exec({ tags: ["role=web"] }, "uptime");
for await (const result of task.results()) {
    console.log(result.host, result.state, result.stdout);
}
```

`state` 是 `succeeded` 或 `failed`；主机没有连接时是 `offline`；`unknown` 表示命令可能已经执行。不写筛选条件会报错，以免误在所有主机上执行命令。

## 复制文件

先从主机下载，再上传到主机：

```python
host.download("/etc/hosts", "hosts.txt", replace=True)
host.upload("hosts.txt", "/tmp/hosts-copy.txt", replace=True)
```

```go
if err := host.Download(ctx, "/etc/hosts", "hosts.txt", platypus.Replace()); err != nil {
	return err
}
if err := host.Upload(ctx, "hosts.txt", "/tmp/hosts-copy.txt", platypus.Replace()); err != nil {
	return err
}
```

```ts
await host.download("/etc/hosts", "hosts.txt", { replace: true });
await host.upload("hosts.txt", "/tmp/hosts-copy.txt", { replace: true });
```

不加 *replace* 时，如果目标文件已经存在，会报错。新文件在传输完成后才会出现。

## 错误和重试

服务端拒绝调用时，会得到带有代码的错误。下面处理的是主机没有连接的情况：

```python
try:
    print(host.exec("df", "-h").stdout)
except errors.Offline:
    print(host.name, "is offline")
```

```go
disks, err := host.Exec(ctx, "df", "-h")
if errors.Is(err, platypus.ErrOffline) {
	fmt.Println(host.Name, "is offline")
	return nil
}
if err != nil {
	return err
}
fmt.Println(disks.Stdout)
```

```ts
try {
    console.log((await host.exec("df", "-h")).stdout);
} catch (e) {
    if (!isCode(e, "offline")) throw e;
    console.log(host.name, "is offline");
}
```

| 情况 | Python（`errors`） | Go | TypeScript |
|---|---|---|---|
| 主机没有连接 | `Offline` | `ErrOffline` | 代码 `offline` |
| 缺少权限，`permission` 写明是哪个 | `Forbidden` | `ErrForbidden` | 代码 `forbidden` |
| 没有这个名称的主机或项目 | `NotFound` | `ErrNotFound` | 代码 `not_found` |
| 命令未能启动 | `NotRun` | `ErrNotRun` | `NotRun` |
| 没有响应，或证书不受信任 | `ConnectionFailed` | `net/http` 的错误 | `ConnectionFailed` |

其他代码见 [API 指南](api.md#错误)。

SDK 会自动重试，最多 3 次，但只在安全的时候：服务端繁忙，或者读取数据时没有得到响应。
命令和其他改动可能已经执行，所以不会重试。复制文件时如果连接中断，会从中断的地方继续。

## 从 v2.8.0 升级到 v2.9.0

本页介绍的调用没有变化。如果通过 `client.api`（Go 是 `client.API()`）使用以下操作，改用 v2.9.0 的 SDK 时需要修改程序：

- **安全扫描、配置审计和主机报告**返回已启动的任务，不再返回结果：前两者返回 `ResumableJobResponse`，主机报告返回 `BulkTaskView`。
- **采集主机资产和检查已安装的文件**返回结果，超过两秒时返回 `StillReadingJSON`；如果其中有 `waiting_task_id`，说明服务端繁忙，稍后才会开始（见 [API](api.md#单台主机上的操作)）。在 Go 中，响应是一个结构体，两者各有一个字段，其中一个为 `nil`；在 TypeScript 中是两者的联合类型；在 Python 中是其中一个类的对象，请用 `isinstance` 判断，因为类型检查工具只识别结果的类型。
- **安装和升级插件**的形式相同：返回结果；设置 `async` 时返回任务。

**v2.8.0 的 SDK 访问 v2.9.0 的服务端时**，这些操作不会报错，但响应中没有预期的字段，在 Python 中也可能是 `None`。使用这些操作时，请与服务端一起升级 SDK。
之后如何查询，见 [REST API](api.md#单台主机上的操作)。

## 更多

- **终端**：如果程序要回答提问，或要停留在某个目录中，用 `host.terminal`，见
  [Python](../../sdk/python/README.md#a-terminal)、[Go](../../sdk/go/README.md#use) 和
  [TypeScript](../../sdk/typescript/README.md#a-terminal) 的说明（英文）。
- **全部调用**见各 SDK 的 README（英文）：[Python](../../sdk/python/README.md#use)、
  [Go](../../sdk/go/README.md#use)、[TypeScript](../../sdk/typescript/README.md#use)。
- **REST API 的其他操作**都在 `client.api` 中，Go 是 `client.API()`，名称与 [swagger.yaml](../swagger.yaml) 一致。
