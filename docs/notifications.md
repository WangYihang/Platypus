# The Feishu bot of earlier versions

Up to v2.2.0 the server could tell one Feishu/Lark group of all hosts that go online or offline, with
`--feishu-webhook`. **Since v2.3.0 that bot is gone.** [Channels for all projects](alerts.md#for-all-projects) do the same for
every service, with more in the message, and are set up in the web UI.

The old settings do nothing. The server still starts with them; its log (`feishu_bot_removed`) and the page
*Admin → Server channels* name those that are still set.

## Move to a channel

Somebody with `admin:settings` does this once:

1. Open *Admin → Server channels* and add a channel of the kind Feishu / Lark.
2. Enter what was in `--feishu-webhook` as the URL, and the bot's secret as the signing key.
3. Tick *Tell when a host goes online or offline*. For alerts of all projects, also choose a severity.
4. Save, and send a test.
5. Remove the old settings and restart the server.

| Old setting | In the channel |
|---|---|
| `--feishu-webhook`, `--feishu-webhook-file` | URL |
| `--feishu-webhook-secret`, `--feishu-webhook-secret-file` | Signing key |
| `--notify-language` | Language |
| `--notify-title-template`, `--notify-body-template` | [Template of your own](alerts.md#a-template-of-your-own) |

`--web-url` stays: the links in messages start with it.

## Old templates

- Many fields have the same name, such as `.Host`, `.Project`, `.Online`, `.DiskSummary`, `.LastSeenText` and `.URL`. The preview names those that are gone.
- The text is plain now, so `**bold**` shows its stars.
- Fields on IP addresses need *Include IP addresses*.
- With a template, three or more hosts that change together are one message, no longer one each.

## What else is different

- Messages go through `--alert-channel-proxy`, no longer through `HTTPS_PROXY`.
- Changes from the time between the update and the new channel are not told afterwards.
