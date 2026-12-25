# 早期版本的飞书机器人

v2.2.0 及更早的版本可以用 `--feishu-webhook` 把所有主机的上线和离线发到一个飞书 / Lark 群。**从 v2.3.0 起，这个机器人已移除。**
[用于所有项目的渠道](alerts.md#用于所有项目的渠道)可以做到同样的事，支持所有种类的服务，消息内容更丰富，并且在网页界面里设置。

旧的设置不再起作用。保留它们时服务端仍能启动，日志（`feishu_bot_removed`）和*管理 → 服务端渠道*页面会列出仍然存在的设置。

## 改用渠道

由全局管理员操作一次（需要 `admin:settings` 权限，并且能查看所有项目）。在 v2.2.0 里无法提前设置，请在升级后立即操作。

1. **找到原来的地址。** 它是 `PLATYPUS_FEISHU_WEBHOOK` 的值：使用 Compose 时在 `.env` 里，使用 systemd 时在 `/etc/platypus/platypus.env` 里，
   其他情况在服务端的启动命令或 secret 里。如果机器人开启了签名校验，还需要 `PLATYPUS_FEISHU_WEBHOOK_SECRET`。找不到时，可以在飞书群的机器人设置里查看这两项。
2. 打开*管理 → 服务端渠道*，点击**添加渠道**，种类选择**飞书 / Lark**。
3. **URL** 填写原来的地址；如果有密钥，填写到**签名密钥**。
4. 保持勾选*主机上线或离线时通知*，并检查消息语言和时区。原来的机器人还会发送 IP 地址：如果群里的人可以看到，请勾选*附带 IP 地址*。如果还需要所有项目的告警，请选择最低严重程度。
5. 保存，然后**发送测试**，确认群里收到了消息。
6. **删除旧的设置**，重新启动服务端，页面上的提示和日志里的警告随之消失。使用 Compose 时，删除 `.env` 里 `PLATYPUS_FEISHU_…` 和 `PLATYPUS_NOTIFY_…` 开头的行，然后运行 `docker compose up -d --wait`。

如果没有收到测试消息，页面会说明原因。服务端只能通过代理访问互联网时，需要设置 [`--alert-channel-proxy`](alerts.md#通过代理发送)，渠道不使用 `HTTPS_PROXY`。

| 旧的设置 | 渠道里的对应项 |
|---|---|
| `--feishu-webhook`、`--feishu-webhook-file` | URL |
| `--feishu-webhook-secret`、`--feishu-webhook-secret-file` | 签名密钥 |
| `--notify-language` | 消息语言 |
| `--notify-title-template`、`--notify-body-template` | [自己的模板](alerts.md#自己的模板) |

`--web-url` 仍然保留，消息里的链接以它开头。

## 旧的模板

- 许多字段的名称不变，例如 `.Host`、`.Project`、`.Online`、`.DiskSummary`、`.LastSeenText` 和 `.URL`。预览会指出已经不存在的字段。
- 正文现在是纯文本，`**粗体**` 会连同星号一起显示。
- IP 地址的字段需要勾选*附带 IP 地址*。
- 使用模板时，三台或更多主机一起变化只发一条消息，不再每台一条。

## 其他变化

- 消息通过 `--alert-channel-proxy` 发送，不再使用 `HTTPS_PROXY`。
- 从更新到添加新渠道之间发生的变化，不会补发通知。
