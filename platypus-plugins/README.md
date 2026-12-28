# Platypus plugins

English | [简体中文](README.zh-CN.md)

Plugins for [Platypus](https://github.com/WangYihang/Platypus). They are not part of it: each is installed on the hosts
that need it. Each adds a report to the page of a host.

| Plugin | Shows | Systems |
|---|---|---|
| [NVIDIA GPU](nvidia-gpu) | use, memory, temperature and power of each card, and its processes. **Not tried on a real card yet** | Linux |
| [fail2ban](fail2ban) | failed logins and bans of each jail, and the addresses banned now | Linux |

Both only read. Each may run only the exact commands in its `plugin.yaml`; its README says why it needs them. They need
Platypus 2.9.0 or later; their Chinese is shown from 2.10.0 on.

They are also examples: copy a folder to start your own. A folder needs nothing from outside it, except the version of
the compiler in `rust-toolchain.toml`. [How to write a plugin](https://github.com/WangYihang/Platypus/blob/main/docs/plugins/AUTHORS.md).

## Build and test

You need [rustup](https://rustup.rs); it gets the right compiler by itself.

```sh
scripts/build.sh                   # into dist/, and prints the sha256
(cd fail2ban && cargo test)
```

## Check a release

Check out its tag, such as `fail2ban-v1.0.0`, and run `scripts/build.sh fail2ban`. The sha256 has to be that of the
`.wasm` in the release. This was tried on Linux (x86-64) only; on another system the bytes may differ.

`platypus-cli` checks the signature:

```sh
platypus-cli plugin verify --pub platypus-plugin.pub --manifest plugin.yaml --wasm fail2ban.wasm
```

## Release

For the maintainer. `platypus-cli` is on the [release page of Platypus](https://github.com/WangYihang/Platypus/releases).

**The key**, once for all plugins:

```sh
mkdir -p ~/.platypus/keys
platypus-cli plugin keygen --out-secret ~/.platypus/keys/plugins.secret --out-public platypus-plugin.pub
git add platypus-plugin.pub && git commit -m "The public key" && git push
```

Keep a copy of `plugins.secret` in a safe place, never in this repository. Who has it can publish as you; without it you
need a new key, and every host has to accept that.

**Each version** of a plugin, here `fail2ban` 1.0.0. The version is in `plugin.yaml` and `Cargo.toml`:

```sh
# 1. Build
scripts/build.sh fail2ban

# 2. Sign. This also writes the id of the key into plugin.yaml
platypus-cli plugin sign --key ~/.platypus/keys/plugins.secret --set-key-id --force \
    --manifest fail2ban/plugin.yaml --wasm dist/fail2ban/fail2ban.wasm

# 3. Commit what was signed
git add fail2ban && git commit -m "fail2ban 1.0.0" && git push

# 4. Check, and put the three files together
scripts/release.sh fail2ban
```

For `nvidia-gpu` the wasm is `dist/nvidia-gpu/nvidia_gpu.wasm`.

The last step prints the command that publishes the release, and the entry for the
[directory of Platypus](https://github.com/WangYihang/Platypus/blob/main/docs/plugins/PUBLISHING.md) with every sha256.
Do not change a file after signing: the signature covers `plugin.yaml` too.

## Licence

[Apache-2.0](LICENSE). The recorded outputs in `nvidia-gpu/testdata` come from [Telegraf](https://github.com/influxdata/telegraf), under [its MIT licence](nvidia-gpu/testdata/LICENSE).
