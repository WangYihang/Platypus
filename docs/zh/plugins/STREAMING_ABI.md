# 流式插件 ABI 的设计

> **状态：** 这是实现之前写的设计草案，当时的计划是迭代 C8–C10。现在 `internal/agent/plugin/` 里已经实现了流式插件，
> 但与草案有不同。编写插件时请以代码为准：清单里的 `streams:` 用 `name`、`stream_type` 和 `host_handler: wasm:<method>`；
> `STREAM_TYPE_PLUGIN_STREAM` 的编号是 10；权限是 `process`、`net.dial`、`net.listen`、`fs.read` 和 `fs.write`；
> 没有 `StreamCtx::fork`，也没有每个流单独的 `resources`；`STREAM_TYPE_TUNNEL_PULL` 已经删除。

## 为什么需要

一次性调用的插件 ABI 是请求和响应：进来一个 `PluginCallRequest`，出去一个 `PluginCallResponse`。这适合 SysInfo、ProcessList 和 Mkdir
这样短小、数据量有限的 RPC，但不适合：

- **PTY 会话**（`STREAM_TYPE_PROCESS_OPEN`）：用户的终端与 agent 主机上的子进程之间的双向字节流。会持续几分钟到几小时，
  读和写以字节为单位交错进行。
- **文件流**（`STREAM_TYPE_FILE_READ` / `_WRITE` / `_SCAN` / `_ARCHIVE`）：服务端从 agent 上读取、写入或遍历文件。
  每块有几 MB，一次调用往往有很多块。
- **隧道代理**（`STREAM_TYPE_TUNNEL_PULL`）：通过 agent 代理的完整 TCP 字节流，用起来就像一个套接字。

如果没有流式 ABI，要把这些做成插件，要么得把全部内容放进内存（打包 10 GB 的文件时不现实），要么得把一次操作拆成很多次请求和响应
（交互式 PTY 会慢得没法用）。

## 要求

流式插件 ABI 必须做到：

1. 让插件**读取**没有长度限制的输入（用户的按键、收到的 TCP 数据、源文件的内容），而不用全部放进内存。
2. 让插件**写出**没有长度限制的输出（PTY 回显、文件内容、套接字数据）。
3. 使用与一次性插件相同的**权限**和**资源限制**模型。流式插件仍有内存上限；每次调用的时限变为每个流的最长存续时间
   （可以设置，对 PTY 可以是无限）。
4. 用户取消时（Ctrl-C、关闭浏览器标签页）能干净地结束。wasm 里的 `host_stream_read` 必须返回 `Cancelled` 错误，不能一直阻塞。
5. 与现有的一次性 ABI 并存，不要求插件二选一。一个插件可以同时导出 `(input) -> output` 方法和流处理函数。

## 设计

### 在清单里声明

`plugin.yaml` 在原有的 `rpc:` 旁边增加流的部分：

```yaml
rpc:
  - name: scan
    request:  { proto: ScanRequest }
    response: { proto: ScanResponse }
streams:
  - name: shell
    type: bidirectional
    request:  { proto: ProcessOpenRequest }
  - name: file_read
    type: server_to_client
    request:  { proto: FileReadRequest }
```

`type` 是下面的一种：

| 值 | 方向 | 用于 |
|---|---|---|
| `bidirectional` | 主机 ⇄ 插件（交错进行，以字节为单位） | PTY、隧道 |
| `server_to_client` | 主机 → 插件 → 连接（插件产生字节） | file_read、file_archive |
| `client_to_server` | 连接 → 插件 → 主机（插件消费字节） | file_write、file_scan |

### 传输协议

在 `common.proto` 里增加 `STREAM_TYPE_PLUGIN_STREAM = 13`（实现时是 10）。头部的元数据是
`PluginStreamRequest{plugin_id, stream_name, payload bytes}`；`payload` 里是原来的请求 proto（例如 `ProcessOpenRequest`），
所以 agent 不需要为每种流增加一个 oneof 分支。

在 `StreamAccept` 之后，数据以 `PluginStreamFrame{kind: DATA|EOF|ERROR, data bytes, error string}` 传输。
agent 在 wasm 和连接之间原样转发这些字节；分帧由 agent 负责，运行时不理解内容。

### 主机函数

增加三个主机函数，在 `platypus` 命名空间里：

| 主机函数 | 权限 | 行为 |
|---|---|---|
| `host_stream_read` | （按流） | 阻塞，直到从输入端读到最多 N 字节。EOF 时返回 0。 |
| `host_stream_write` | （按流） | 向输出端发送 N 字节。对方来不及接收时，可能只写入一部分。 |
| `host_stream_close` | （按流） | 在输出端表示 EOF。之后再写入会返回 Cancelled。 |

在 typed 流里（`FILE_READ`、`FILE_WRITE`、`PROCESS_OPEN` 等），主机函数返回的内存块只在插件下一次调用主机函数之前有效：
到那时 agent 会释放它，这样流的长度就不受 `max_memory_mb` 限制。需要保留的内容请自己复制；Rust PDK 的 `#[host_fn]` 会复制。

“按流的权限”是指，管理员为某种流授予的权限，对应到一组主机函数：

- `cap.pty`：允许在双向流上读、写和关闭。另外有允许运行的子进程命令，与 `exec` 相同。
- `cap.fs.write`：允许在 `client_to_server` 文件流上写和关闭。另外有允许的路径（类似 `fs.read`）。
- `cap.tunnel`：允许在双向流上使用两个方向。另外有允许的远程地址（host:port）。

### 插件的写法（Rust PDK）

```rust
#[plugin_stream(name = "shell", type = "bidirectional")]
pub fn shell_stream(req: ProcessOpenRequest, ctx: StreamCtx) -> StreamResult<()> {
    // Spawn the child via host_exec.
    let child = host::exec_pipe(&req.command, &req.args)?;

    // Reader: bytes from the operator's terminal -> child stdin.
    let to_child = ctx.fork(|reader| {
        let mut buf = [0u8; 4096];
        loop {
            let n = reader.read(&mut buf)?;
            if n == 0 { break; }
            child.stdin.write_all(&buf[..n])?;
        }
        Ok(())
    });

    // Writer: child stdout/stderr -> operator's terminal.
    let from_child = ctx.fork(|writer| {
        let mut buf = [0u8; 4096];
        loop {
            let n = child.stdout.read(&mut buf)?;
            if n == 0 { break; }
            writer.write_all(&buf[..n])?;
        }
        Ok(())
    });

    to_child.join()?;
    from_child.join()?;
    Ok(())
}
```

`StreamCtx::fork` 用单独的 fuel 预算安排一个 wasm 函数，这样读和写可以交错进行。底层仍是单线程的 wasm，由各方主动让出执行
（在 extism / wazero 里，调用主机函数的地方就是自然的让出点）。

### agent 一侧的桥接

每次收到 `STREAM_TYPE_PLUGIN_STREAM`：

1. 用 `plugin_id` + `stream_name` 找到插件。
2. 确认清单声明了这个流，并且管理员授予了对应的权限。
3. 创建一个 `pluginStreamCtx`，里面有两个字节通道（`incoming`、`outgoing`）、这个流的时限，以及已授予的权限。
4. 调用 wasm 导出的函数；`host_stream_read` 和 `host_stream_write` 使用这两个通道。
5. 把通道与连接接起来：一个 goroutine 从连接读取 `PluginStreamFrame`，把字节放进 `incoming`；另一个从 `outgoing` 读取，
   把 `PluginStreamFrame` 写到连接。
6. wasm 返回、出错或 context 取消时，取完通道里的内容，写出最后的 `PluginStreamFrame{kind=EOF}` 或 `kind=ERROR`，然后关闭流。

### 资源限制

插件作者在清单里声明每个流的限制：

```yaml
streams:
  - name: shell
    type: bidirectional
    request: { proto: ProcessOpenRequest }
    resources:
      max_lifetime_ms: 0          # 0 = unbounded (PTY default)
      max_bytes_in:  104857600    # 100 MiB ceiling on inbound
      max_bytes_out: 104857600
```

agent 这样执行：

- `max_lifetime_ms` 通过上级 context 的时限实现。
- `max_bytes_in` / `max_bytes_out` 通过统计经过桥接的字节数实现；超过任意一个，就用 `ERROR{kind="resource_exhausted"}` 关闭流。

### 取消

- 用户关闭终端标签页 → 服务端取消这个流 → agent 的 context 取消 → `host_stream_read` 返回 `Cancelled`，
  `host_stream_write` 返回 `Cancelled`，wasm 函数应该返回。
- 插件从函数返回 → agent 写完剩余的内容，发出 `EOF`，关闭流。
- 网络中断 → 流出错，agent 发现后取消 context；对插件来说，与用户取消一样。

### 不变的部分

- 一次性的 ABI（`STREAM_TYPE_RPC` + `PluginCallRequest`）完全不变。插件可以在同一份清单里同时有一次性方法和流。
- 签名、安装、权限和目录的流程都相同；流只是对运行时和清单的扩展。
- 系统插件的自动安装，对流式插件和一次性插件是一样的。

## 未决的问题

1. **背压的粒度。** `host_stream_write` 应该返回接受了多少字节（像 POSIX 那样），由插件处理只写入一部分的情况，
   还是一直阻塞到全部送达？先做成总是全部写入；只有真的有插件需要时，才增加部分写入。

2. **怎样传递每个流的上下文。** PTY 执行命令时，需要把用户的凭据交给子进程（sudo 提示等）。凭据是像现在这样放在 `ProcessOpenRequest` 里，
   还是用专门的 `host_stream_context()` 调用？倾向于：留在请求 proto 里，与传输格式保持一致。

3. **fork 原语。** `StreamCtx::fork` 需要真正的 wasm 线程（component model 的提案还是草案），或者由 PDK 管理的协作式 fiber。
   在 MVP 里，插件只能写顺序执行的代码，交替地读和写；这对 PTY 以外的流可行，对 PTY 很麻烦。等 wasm 线程的提案稳定后再考虑。

4. **每个流的内存限制。** 一个双向流如果要缓冲突然到来的 100 MiB 输入，可能会用完插件的 `max_memory_mb`。
   agent 应该像 TCP 窗口那样限制对方，还是相信插件会及时取走？倾向于在桥接里使用窗口（默认高水位 1 MiB），
   这样处理慢的插件不会耗尽内存。

## 分阶段实施（迭代 C8–C10）

1. **C8a：协议。** 在 `common.proto` / `plugin.proto` 里增加 `STREAM_TYPE_PLUGIN_STREAM` + `PluginStreamRequest` / `PluginStreamFrame`，
   重新生成代码。只测试 proto 的编码和解码。
2. **C8b：agent 一侧的桥接。** 新的子包 `internal/agent/plugin/stream/`，包括通道、桥接、权限检查和限制。
   wasm 一侧先用桩代码，测试时使用 Go 写的假插件。
3. **C8c：主机函数。** 把 `host_stream_read` / `_write` / `_close` 接入现有的 host_funcs 注册流程。
4. **C8d：迁移 file_read。** 第一个真正的流式插件，替换内置的 FileRead 处理函数。包括一个用于流的 Rust PDK 宏的例子。
5. **C9：迁移 PTY。** 双向的情况。可能需要 StreamCtx::fork 原语，或者先用顺序执行的写法。
6. **C10：迁移隧道。** 与 PTY 相同，但使用类似 net.Dial 的权限。

C10 之后，`internal/agent/serve_link.go` 不再把 `STREAM_TYPE_PROCESS_OPEN` / `STREAM_TYPE_TUNNEL_PULL` / `STREAM_TYPE_FILE_*`
交给内置的处理函数，它们都通过 `STREAM_TYPE_PLUGIN_STREAM` 交给迁移后的系统插件。然后由 C11 删除旧的分支。

## 迁移状态（2026-05-03）

这一节记录的是当时的状态。之后切换已经完成：旧的 Go 处理函数、`sys-streams` 和 `host_link_*_frame` 都已删除，表里的文件插件合并成了
`examples/plugins/system/` 下的 `sys-files-read` 和 `sys-files-write`，PTY 由 `sys-process` 处理，隧道的流类型已经去掉。

流式 ABI 已经发布（`wasm_*.go` 里的第 1 到 5 部分）。**全部六种**旧的流处理函数都有了 wasm 参考插件，集成测试证明它们能完整工作：

| 流类型 | 插件 | 状态 |
|---|---|---|
| `PLUGIN_STREAM`（echo 演示） | `examples/plugins/echo-stream` | 已发布。以 pump 方式分派。 |
| `FILE_READ` | `examples/plugins/sys-file-read` | 插件和端到端测试已完成。等系统签名密钥才能切换。 |
| `FILE_SCAN` | `examples/plugins/sys-file-scan` | 插件和端到端测试已完成。等系统签名密钥才能切换。 |
| `FILE_WRITE` | `examples/plugins/sys-file-write` | 插件和端到端测试已完成。等系统签名密钥才能切换。 |
| `FILE_ARCHIVE` | `examples/plugins/sys-file-archive` | 用 flate2 支持 TAR 和 TAR_GZ；有意不支持 ZIP（与旧实现的差别，见插件的 README）。等系统签名密钥才能切换。 |
| `PROCESS_OPEN` | `examples/plugins/sys-process-open` | 插件和端到端测试已完成（正常情况和策略拒绝）。使用 spawn + 主机转发的结构：wasm 决定能不能启动，主机负责 PTY/管道的双向传输。等系统签名密钥才能切换。 |
| `TUNNEL_PULL` | `examples/plugins/sys-tunnel-pull` | 插件和端到端测试已完成（echo 往返和策略拒绝）。使用 dial + 主机转发的结构：wasm 决定能不能连接，主机负责转发原始字节。等系统签名密钥才能切换。 |

### 长时间双向流的结构

`PROCESS_OPEN` 和 `TUNNEL_PULL` 把工作分成两部分：**wasm 决定策略，主机转发数据**。wasm 插件是单线程的，不能直接表达
“一边从服务端读，一边向服务端写”。所以 wasm 先检查请求，再交给一个主机函数，由它在 goroutine 里双向传输，并一直阻塞到 EOF。
转发结束后，控制权回到 wasm。

已经发布的部分：

- `host_process_spawn(spec) → handle` / `host_process_relay(handle)` / `host_process_kill(handle)`
- `host_net_dial(spec) → handle` / `host_net_relay(handle)` / `host_net_close(handle)`
- `manifest.go` 和 `lib/capabilities.ts` 里的新权限 `process` 和 `net.dial`（网页界面的对话框把两者都标为高风险；
  目标为 `*` 的 `net.dial` 警告最重）
- `pluginCtx` 上每个插件自己的句柄表，由 `loaded.close` 调用 `reapProcessHandles` / `reapNetHandles`，
  所以插件在转发途中崩溃，也不会留下子进程或连接

策略由 wasm 决定（可以替换，可以审查，也可以为不同的主机规定允许的范围）；传输字节的部分留在 Go 里。

### 切换（逐个插件）

每种已迁移的流类型，在完成下面几步之前，仍由旧的 Go 处理函数处理生产环境的流量：

1. 插件的 `.wasm` 用 `PLATYPUS_SYSTEM_KEY`（不放在仓库里）签名，并放到
   `internal/agent/plugin/system/embedded/<id>/<version>/` 下。
2. 从 `examples/plugins/sys-streams/plugin.yaml` 的 `streams:` 列表里删除对应的条目，重新构建并签名 sys-streams（`task plugins:stage`）。
3. 删除 `internal/agent/<type>_stream.go`，以及 `cmd/platypus-agent/stream_adapters.go` 里对应的那一行。

六种都切换以后，`internal/agent/serve_link.go` 就可以完全删除按旧的流类型分派的 switch：
每种流都经过统一的 `Registry.DispatchStream`。

在那之前，旧的处理函数继续工作；wasm 的替代品放在 `examples/plugins/` 里，证明迁移在技术上可行，
端到端的测试是 `internal/agent/plugin/<type>_integration_test.go`。

已经发布的基础部分（`internal/agent/plugin/wasm_legacy_dispatch.go`、`host_link_read_frame` / `host_link_write_frame` /
`host_fs_read_range` / `host_fs_write_range`）可以给其余几种流重复使用；每种只需要针对自己协议的 Rust 插件，以及 proto 的编码和解码。

### 切换（逐个插件）的步骤

这里与上一节相同，再列一次。在完成下面几步之前，仍由旧的 Go 处理函数处理生产环境的流量：

1. 插件的 `.wasm` 用 `PLATYPUS_SYSTEM_KEY`（不放在仓库里）签名，并放到
   `internal/agent/plugin/system/embedded/<id>/<version>/` 下。
2. 从 `examples/plugins/sys-streams/plugin.yaml` 的 `streams:` 列表里删除对应的条目，重新构建并签名 sys-streams（`task plugins:stage`）。
3. 删除 `internal/agent/<type>_stream.go`，以及 `cmd/platypus-agent/stream_adapters.go` 里对应的那一行。

在那之前，旧的处理函数继续工作；wasm 的替代品放在 `examples/plugins/` 里，证明迁移在技术上可行，
端到端的测试是 `internal/agent/plugin/<type>_integration_test.go`。

## 相关文档

- [AUTHORS.md](AUTHORS.md)：给插件作者的一次性 ABI
- [SECURITY.md](SECURITY.md)：权限模型，流的权限是它的扩展
- `internal/agent/serve_link.go`：当时要迁移的内置流分派
