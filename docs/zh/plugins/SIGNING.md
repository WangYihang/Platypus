# 为系统插件签名

写给持有系统密钥的维护者。系统插件改动以后，只有用新的版本号签名，并且放进服务端，主机才会得到它。

1. 从最新的 `main` 开始，没有未提交的改动，并且有完整的历史（如果是浅克隆，运行 `git fetch --unshallow`）。
2. 把系统密钥放在 `scripts/.system-signing.secret`。Git 会忽略它。
3. `scripts/task plugins:changes` 列出这次签名会发布哪些插件。最后一行必须是 `0 need a new version`。
4. `scripts/task plugins:changes -- -permissions` 显示这些插件以后可以读取、写入或运行什么。同意才签名。
5. `scripts/task plugins:stage` 构建、签名并验证所有插件。
6. `(cd website && pnpm install && pnpm docs:matrix)` 更新平台对照表。
7. 这时 `scripts/task plugins:changes` 应该显示 `0 new, 0 with a new version`。
8. `go test ./internal/agent/plugin ./internal/api ./internal/server/...`
9. 提交 `internal/server/sysplugins` 和 `docs/plugins/CROSS_PLATFORM.md`，然后推送。
10. 最后这一步不需要密钥，可以以后再做，也可以由别人做：在 `website/` 里运行 `pnpm check`，对它列出的系统重新运行
    `pnpm test:platforms`。在这之前，检查一直是红的。

## 以前的签名

在 v2.0.0-rc.1 及之前，签名不包括 `plugin.yaml`。服务端、agent 和 CLI 都拒绝安装这样的插件（#568）。
主机上已有的、没有改动过的插件会保留旧的签名，并继续运行，重启之后或者有人停用再启用之后也一样。

所以绝不要提交用旧方式签名的插件，服务端不会使用它。`TestPrebuiltPackagesVerify` 会发现这种情况。
第一台主机连接时，服务端的日志会写明有多少个插件没有使用。

## 哪些插件会签名

每次都会重新构建并签名所有插件，所以没有改动的插件，文件也会不同。版本相同时，主机保留已有的文件。

`plugins:changes` 比较的是源代码，而不是服务端里的 wasm，因为那是用另一个编译器构建的。如果版本相同而源代码不同，
它会把两份都构建出来（不带行号）再比较：只改了注释或测试，不算改动。
