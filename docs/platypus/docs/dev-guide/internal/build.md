# 编译

Platypus 使用 [Task](https://taskfile.dev)（`Taskfile.yml`）完成编译、测试与发布。
仓库中的 `scripts/task` 会运行固定版本的 Task：若已安装同版本的 `task` 则直接使用，
否则通过 `go install` 构建一次后缓存。也可以直接执行
`go run github.com/go-task/task/v3/cmd/task@v3.55.0 <参数>`。

## 编译环境

* Go（版本见 `go.mod`）
* Node.js 与 pnpm（Web 前端、文档站点）
* Rust 与 `wasm32-unknown-unknown` 目标（插件）：`rustup target add wasm32-unknown-unknown`
* 可选：`protoc`（重新生成 protobuf 代码）、`goreleaser`（发布）、`upx`

`scripts/task tools:check` 会列出已安装与缺失的工具及安装方法。

## 完整编译

```bash
git clone https://github.com/WangYihang/Platypus.git
cd Platypus
scripts/task build
```

编译产物位于 `./build`（`platypus-server`、`platypus-agent`、`platypus-cli`），
Web 前端会被嵌入到 `platypus-server` 中，插件编译为 wasm。

## 单独编译

`--` 之后的参数可以把任意动词限定到部分范围：

```bash
scripts/task build -- ts     # 仅编译 Web 前端并嵌入服务端
scripts/task build -- go     # 仅编译 Go 二进制文件
scripts/task build -- rust   # 仅编译插件（等同于 scripts/task plugins）
scripts/task build -- docs   # 编译文档站点
```

## 发布

```bash
scripts/task release:snapshot          # 使用 goreleaser 在本地交叉编译所有平台，不发布
VERSION=v1.2.3 scripts/task release    # HEAD 需已打上该标签：goreleaser 发布并构建镜像
```

目标平台在 `.goreleaser.yaml` 中配置。`scripts/task --list` 列出所有任务。
