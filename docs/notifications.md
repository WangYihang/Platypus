# The Feishu bot of earlier versions

Up to v2.2.0 the server could tell one Feishu/Lark group of all hosts that go online or offline, with
`--feishu-webhook`. **Since v2.3.0 that bot is gone.** [Channels for all projects](alerts.md#for-all-projects) do the same for
every service, with more in the message, and are set up in the web UI.

The old settings do nothing. The server still starts with them; its log (`feishu_bot_removed`) and the page
*Admin → Server channels* name those that are still set.

## Move to a channel

This is done once, by a global administrator (it needs `admin:settings` and to be able to read all projects). It cannot be prepared
in v2.2.0, so do it right after the upgrade.

1. **Find the old address.** It is the value of `PLATYPUS_FEISHU_WEBHOOK`: with Compose in `.env`, with systemd in
   `/etc/platypus/platypus.env`, else in the command or the secret of the server. If the bot checks signatures, also take
   `PLATYPUS_FEISHU_WEBHOOK_SECRET`. If you do not have them any more, the settings of the bot in the Feishu group show both.
2. Open *Admin → Server channels*, click **Add channel** and choose **Feishu / Lark**.
3. Enter the address as the **URL** and the secret, if there is one, as the **signing key**.
4. Leave *Tell when a host goes online or offline* on. Check the language and the time zone. The old bot also sent IP addresses: if the
   group may see them, switch on *Include IP addresses*. To get alerts of all projects as well, choose from which severity on.
5. Save, and **send a test**. It has to arrive in the group.
6. **Remove the old settings** and restart the server. The note on the page and the warning in the log are gone then. With Compose, delete
   the lines `PLATYPUS_FEISHU_…` and `PLATYPUS_NOTIFY_…` in `.env` and run `docker compose up -d --wait`.

If the test does not arrive, the page says why. A server that reaches the internet only through a proxy needs
[`--alert-channel-proxy`](alerts.md#through-a-proxy), as `HTTPS_PROXY` is not used for channels.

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
