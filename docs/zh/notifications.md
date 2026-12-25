# 早期版本的飞书机器人

v2.2.0 及更早的版本可以用 `--feishu-webhook` 把所有主机的上线和离线发到一个飞书 / Lark 群。**从 v2.3.0 起，这个机器人已移除。**
[用于所有项目的渠道](alerts.md#用于所有项目的渠道)可以做到同样的事，支持所有种类的服务，消息内容更丰富，并且在网页界面里设置。

旧的设置不再起作用。保留它们时服务端仍能启动，日志（`feishu_bot_removed`）和*管理 → 服务端渠道*页面会列出仍然存在的设置。

## 改用渠道

由拥有 `admin:settings` 权限的人操作一次：

1. 打开*管理 → 服务端渠道*，添加一个飞书 / Lark 渠道。
2. URL 填写 `--feishu-webhook` 原来的值，签名密钥填写机器人的密钥。
3. 勾选*主机上线或离线时通知*。如果还需要所有项目的告警，请选择严重程度。
4. 保存，然后发送测试。
5. 删除旧的设置，重新启动服务端。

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
