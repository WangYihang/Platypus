# Platypus 插件

[English](README.md) | 简体中文

[Platypus](https://github.com/WangYihang/Platypus) 的插件。它们不随 Platypus 一起安装，只装在需要的主机上。装好后，主机页面会多出一份报告。

| 插件 | 显示内容 | 系统 |
|---|---|---|
| [NVIDIA GPU](nvidia-gpu) | 每张显卡的使用率、显存、温度、功率，以及显卡上的进程。**还没有在真实显卡上试过** | Linux |
| [fail2ban](fail2ban) | 每个 jail 的登录失败次数、封禁次数，以及当前被封禁的地址 | Linux |

两个插件都只读取信息，只能运行 `plugin.yaml` 中写明的命令，各自的 README 说明了原因。需要 Platypus 2.9.0 或更高版本。从 2.10.0 起显示插件自带的中文。

它们也是示例：复制一个目录，就可以开始写自己的插件。除了 `rust-toolchain.toml` 指定的编译器版本，每个目录不依赖外部的任何文件。参见[如何编写插件](https://github.com/WangYihang/Platypus/blob/main/docs/plugins/AUTHORS.md)（英文）。

## 构建和测试

需要 [rustup](https://rustup.rs)，它会自动下载正确的编译器。

```sh
scripts/build.sh                   # 结果在 dist/，并输出 sha256
(cd fail2ban && cargo test)
```

## 核对发布的文件

切换到对应的标签，例如 `fail2ban-v1.0.0`，运行 `scripts/build.sh fail2ban`。得到的 sha256 应与发布页中 `.wasm` 文件的一致。目前只在 Linux（x86-64）上试过，在其他系统上构建，结果可能不同。

用 `platypus-cli` 检查签名：

```sh
platypus-cli plugin verify --pub platypus-plugin.pub --manifest plugin.yaml --wasm fail2ban.wasm
```

## 发布

供维护者使用。`platypus-cli` 可以在 [Platypus 的发布页](https://github.com/WangYihang/Platypus/releases)下载。

**密钥**，所有插件共用，只需生成一次：

```sh
mkdir -p ~/.platypus/keys
platypus-cli plugin keygen --out-secret ~/.platypus/keys/plugins.secret --out-public platypus-plugin.pub
git add platypus-plugin.pub && git commit -m "The public key" && git push
```

请把 `plugins.secret` 另外备份在安全的地方，不要放进这个仓库。拿到它的人可以用你的名义发布插件；丢失后只能换新密钥，而且每台主机都要重新确认。

**每个版本**，以 `fail2ban` 1.0.0 为例。版本号写在 `plugin.yaml` 和 `Cargo.toml` 中：

```sh
# 1. 构建
scripts/build.sh fail2ban

# 2. 签名，同时把密钥编号写入 plugin.yaml
platypus-cli plugin sign --key ~/.platypus/keys/plugins.secret --set-key-id --force \
    --manifest fail2ban/plugin.yaml --wasm dist/fail2ban/fail2ban.wasm

# 3. 提交签名时的内容
git add fail2ban && git commit -m "fail2ban 1.0.0" && git push

# 4. 检查，并把三个文件放到一起
scripts/release.sh fail2ban
```

`nvidia-gpu` 的 wasm 文件是 `dist/nvidia-gpu/nvidia_gpu.wasm`。

最后一步会输出发布命令，以及 [Platypus 插件目录](https://github.com/WangYihang/Platypus/blob/main/docs/plugins/PUBLISHING.md)所需的条目，其中包含每个文件的 sha256。签名后不要再改动文件，因为签名也覆盖 `plugin.yaml`。

## 许可证

[Apache-2.0](LICENSE)。`nvidia-gpu/testdata` 中的输出记录来自 [Telegraf](https://github.com/influxdata/telegraf)，遵循[它的 MIT 许可证](nvidia-gpu/testdata/LICENSE)。
