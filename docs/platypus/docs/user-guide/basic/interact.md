# 交互式 Shell

!!! Note
    Windows Agent 通过 ConPTY 提供交互式 Shell，需要 Windows 10 1809 / Windows Server 2019 或更高版本；更早的 Windows 会返回明确的错误。

Platypus 通过 Agent 与 Server 之间的 TLS + Protobuf 通道转发 PTY 数据，您可以对任意已上线的 Agent 打开完全交互式 Shell（体验接近 SSH）。

## 通过 Admin CLI

已知目标 Agent 的哈希为 `134dd4cad7b110a021d46bd9dfe68d62`：

```
platypus-admin --server http://127.0.0.1:7331 --secret <S> exec 134dd4cad7b110a021d46bd9dfe68d62 -- /bin/bash
```

## 通过 Desktop / Web UI

打开 **Sessions** Tab，在目标行点击 **Open Terminal**。Terminal 面板是基于 xterm.js 的全功能终端，支持 `vim`、`htop`、`Ctrl+C/Z`、窗口大小自适应等。

关闭 Terminal Tab 会请求 Agent 终止该进程；您可以为同一 Agent 打开任意数量的 Terminal，彼此互不影响。

### 选择 Shell

默认情况下，Server 按主机操作系统依次尝试一组 Shell，打开第一个能启动的：Linux 等 Unix 上为 bash → sh，macOS 上为 zsh → bash → sh，Windows 上为 PowerShell → cmd.exe。

主机页终端按钮旁的下拉箭头（以及底部终端面板中新建 Shell 的菜单）可以选择本次要打开的 Shell：**Default**（上述默认链）、该操作系统常见的 Shell，或 **Custom shell…** 输入任意路径（例如 `/usr/bin/fish`）。成功启动的 Shell 会按主机记在浏览器中，下次在该主机打开终端时沿用；选回 **Default** 即恢复默认。启动失败的 Shell 不会被记住；若记住的 Shell 后来无法启动，会被自动清除，下次改用默认 Shell。终端标签页上会显示实际启动的 Shell（例如默认链回退到了 `sh`）。

明确指定的 Shell 不会回退：若主机上没有该 Shell，或 Agent 的进程白名单不允许，终端会关闭并显示 Agent 返回的错误（例如 `no such file or directory`）。
