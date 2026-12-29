# Messages about accounts and rights (#707)

**Status: accepted, for v2.13.0, without the [user's own mail](#later-the-users-own-mail).** Built as below; [what is different](#built-differently) is at the end. What was decided is in [Decisions](#decisions). It uses the [channels of the server](unified-messages.md) and their test message (#704).

**In short.** The channels of the server tell of five things: a new administrator, a second factor or passkeys that somebody
else removed, a token with wide rights, an administrator who signs in from a new network, and many failed sign-ins. New
channels have them on; for existing ones a hint asks once. Later, users may give a mail address and be told about their own account.

## What a person sees

The pages are the real web UI with a throwaway change, the mails the real template. The cards are drawn as Feishu shows them.

| Picture | Shows |
|---|---|
| Hint: [wide](account-messages/1-hint-1440.webp), [narrow](account-messages/1-hint-390.webp) | After the upgrade, on *Admin → Server channels* |
| Channel: [wide](account-messages/2-channel-1440.webp), [narrow](account-messages/2-channel-390.webp) | The new group in the dialog of a channel |
| Messages: [wide](account-messages/3-messages-1440.webp), [narrow](account-messages/3-messages-390.webp) | All of them, and several in one |
| Mail: [wide](account-messages/4-mail-1440.webp), [narrow](account-messages/4-mail-390.webp) | The first one in a mail channel |
| Activity: [wide](account-messages/5-activity-1440.webp), [narrow](account-messages/5-activity-390.webp) | The new page that a message leads to |
| Own address: [wide](account-messages/6-own-address-1440.webp), [narrow](account-messages/6-own-address-390.webp) | *Account → Sign-in*. Later, not in v2.13.0 |
| Own mail: [wide](account-messages/7-own-mail-1440.webp), [narrow](account-messages/7-own-mail-390.webp) | A mail to the user. Later, not in v2.13.0 |

## The five events

The group is called **Accounts and rights** (账号和权限). It exists only for channels of the server. All five are on in a new one.

| Event | In the dialog | Told when |
|---|---|---|
| `account.new_admin` | A new administrator · 出现新的管理员 | Somebody gets the role `admin` or a global role with an `admin:` permission, also by an invitation or the command on the server, or a role in use gets such a permission |
| `account.protection_removed` | Second factor, passkeys or an administrator's password changed by somebody else · 他人移除第二步验证或 passkey，或更改管理员密码 | An administrator or the command did it, also by a link. Not when users do it themselves. Also when *Require a second factor* asks fewer users |
| `account.wide_token` | An access token with wide rights · 创建权限较大的访问令牌 | A new or widened token has an `admin:` permission, or one of the [wide rights](#wide-rights) in two or more projects. Also from `platypus-cli login`. Also for a new secret: whoever has a session could take the token over with it |
| `account.new_network` | An administrator signs in from a new network · 管理员从新的网络登录 | See [below](#a-new-network) |
| `account.failed_sign_ins` | Many failed sign-ins · 多次登录失败 | 10 wrong passwords in a row for a user, which is when the server starts to slow them down; 5 wrong codes after the right password; or 10 sign-ins in a row that end where the code is asked for |

A sixth, `account.messages_off`, cannot be chosen or left out: it is [the last message](#turning-the-messages-off) of a channel.

Not told: ordinary users and roles, single failures, names that do not exist, and one try each at many names. The activity log has them.

## The texts

Each message is a title, a line with who and when, what it means, what to do, and the button **View activity** (查看活动).

**1. New administrator** (red)

| | English | Chinese |
|---|---|---|
| Title | bob is now an administrator | bob 成为管理员 |
| Line | By alice, today 14:30 (UTC+8) | 由 alice 操作，今天 14:30 (UTC+8) |
| Line, by the command | By a command on the server, today 14:30 (UTC+8) | 由服务端上的命令操作，今天 14:30 (UTC+8) |
| Means | bob can now manage this server and all hosts. | bob 现在可以管理此服务端及所有主机。 |
| Means, other role | bob now has the role "auditor", which can manage parts of this server. | bob 现在拥有角色“auditor”，可以管理此服务端的部分功能。 |
| To do | If this was not expected, take the role away in *Admin → Users* and make sure that alice is the one using the account of alice. | 如果这不是预期的操作，请在“管理 → 用户”中撤销该角色，并确认 alice 的账号是否由本人使用。 |

If a role in use got the permission, the title is `The role "ops" can now manage this server` (角色“ops”现在可以管理此服务端)
and the meaning `3 users have it: bob, lina, wanglei.` (3 个用户拥有该角色：bob、lina、wanglei。), up to ten names.

**2. Second factor or passkeys removed** (orange)

| | English | Chinese |
|---|---|---|
| Title | The second factor of bob was removed | bob 的第二步验证已被移除 |
| Title, passkeys | The passkeys of bob were removed | bob 的 passkey 已被移除 |
| Line | as in 1 | |
| Means, if neither is left | bob now signs in with the password alone. | bob 现在仅凭密码即可登录。 |
| To do | If bob did not ask for this, reset the password of bob. | 如果 bob 没有提出此请求，请重置 bob 的密码。 |
| Title, password | The password of the administrator bob was changed | 管理员 bob 的密码已被更改 |
| To do, password | If bob did not ask for this, make sure that alice is the one using the account of alice, and set another password. | 如果 bob 没有提出此请求，请确认 alice 的账号是否由本人使用，并重新设置密码。 |
| Title, fewer must | The server no longer requires a second factor | 服务端不再要求第二步验证 |

**3. Token with wide rights** (orange)

| | English | Chinese |
|---|---|---|
| Title | alice created an access token with wide rights | alice 创建了权限较大的访问令牌 |
| Title, changed | alice gave an access token wide rights | alice 为访问令牌授予了较大的权限 |
| Title, new secret | alice gave an access token with wide rights a new secret | alice 更换了权限较大的访问令牌的密钥 |
| Line | Token "deploy", valid until 2027-03-29 · today 14:30 (UTC+8) | 令牌“deploy”，有效期至 2027-03-29 · 今天 14:30 (UTC+8) |
| Means, commands | It can run commands on the hosts of all projects. | 该令牌可在所有项目的主机上执行命令。 |
| Means, several projects | It can run commands on the hosts of 3 projects. | 该令牌可在 3 个项目的主机上执行命令。 |
| Means, `admin:` | It can manage this server. | 该令牌可管理此服务端。 |
| To do | If this was not alice, reset the password of alice. That also revokes the sessions and tokens of alice. | 如果这不是 alice 本人的操作，请重置 alice 的密码。该操作会同时吊销其会话和令牌。 |

**4. New network** (orange)

| | English | Chinese |
|---|---|---|
| Title | alice signed in from a new network | alice 从新的网络登录 |
| Line | Zhejiang, China Telecom · today 14:30 (UTC+8) | 浙江，中国电信 · 今天 14:30 (UTC+8) |
| Means | alice is an administrator and has not signed in from this network in the last 90 days. Signed in with: password and code. | alice 是管理员，过去 90 天内未从此网络登录。登录方式：密码和验证码。 |
| To do | as in 3 | |

**5. Many failed sign-ins** (orange; with the right password, red)

| | English | Chinese |
|---|---|---|
| Title | 10 failed sign-ins in a row for bob | bob 的账号连续 10 次登录失败 |
| Line | The last from Zhejiang, China Telecom · today 14:30 (UTC+8) | 最近一次来自 浙江，中国电信 · 今天 14:30 (UTC+8) |
| Means | The password was wrong. The server now limits how often a password can be tried for this account. | 密码不正确。服务端已限制此账号的密码登录频率。 |
| To do | If bob has not forgotten the password, somebody may be guessing it. A second factor or a passkey protects the account. | 如果 bob 没有忘记密码，则可能有人在猜测密码。建议 bob 启用第二步验证或 passkey。 |
| Title, right password | Somebody may know the password of bob | bob 的密码可能已泄露 |
| Means, right password | The password was right, but 5 codes in a row were wrong. | 有人输入了正确的密码，但连续 5 次输入了错误的验证码。 |
| To do, right password | Ask bob. If it was somebody else, reset the password of bob. | 请联系 bob 确认。如果不是本人的操作，请重置 bob 的密码。 |
| Means, no code | The password was right in 10 sign-ins in a row, but nobody entered a code or used a passkey. | 连续 10 次登录输入了正确的密码，但没有输入验证码或使用 passkey。 |

**The last message** (red)

| | English | Chinese |
|---|---|---|
| Title | alice deleted the channel "ops" | alice 删除了渠道“ops” |
| Title, others | alice turned off the channel "ops" · alice turned off messages about accounts and rights in the channel "ops" · alice changed the address or key of the channel "ops" | alice 停用了渠道“ops” · alice 在渠道“ops”中关闭了账号和权限消息 · alice 更改了渠道“ops”的地址或密钥 |
| Means | This is the last message of this channel. | 这是此渠道的最后一条消息。 |
| To do | If this was not expected, check *Admin → Server channels* and make sure that alice is the one using the account of alice. | 如果这不是预期的操作，请检查“管理 → 服务端渠道”，并确认 alice 的账号是否由本人使用。 |

**Several in one**

```text
Whole server: 3 events about accounts and rights     整个服务端：3 个账号和权限事件
[New administrator] bob, by alice, 14:30 (UTC+8)     [新的管理员] bob，由 alice 操作，14:30 (UTC+8)
[Second factor removed] lina, by alice, 14:30        [移除第二步验证] lina，由 alice 操作，14:30
[Token with wide rights] "deploy" of bob, 14:31      [权限较大的令牌] bob 的“deploy”，14:31
```

## What is in a message

- User names, always: they are what it is about. Of a name that is a mail address only the start: `al***@example.com`.
- Names in messages for people are no links or mentions in any kind of channel, and all names are one line without direction characters.
- Names of tokens and roles. **Never a token, code or password**, not even a part.
- IP addresses only where the channel has *Include IP addresses* on, which is off by default. Without it, province and provider if the server knows them, else "a new network".
- The JSON webhook gets the same under `events[]`: `type`, `user`, `by`, `token_name`, `network`, `activity_id`.
- The test message of #704 names the group as one item, "Accounts and rights".

## No flood

- A channel sends at most one message in 30 seconds, mail one in 5 minutes. What comes in between goes into one message of at most 50 lines. This exists.
- Failed sign-ins: one message a day for a user, and five a day for the server. The fifth says that there are no more today and links to the activity log. Administrators have a limit of their own, 20 a day, so guessing at five ordinary names cannot hide them and guessing at all cannot flood. A right password with wrong codes counts apart, so guessing at many names cannot hide it.
- A new network: once for each user and network, as from then on it is known.
- The other three, and the last message, need somebody with the rights to do them. They are never held back, because the one that is left out could be the one that matters.

An event is written in the transaction of the change, as events of projects are. So none is lost when the server stops, and several replicas send one.

## A new network

- A network is country, province and provider where the server can look them up. Else it is the first 16 bits of an IPv4 address or 32 of an IPv6 address.
- It is new if the activity log has no sign-in of this user from it in 90 days. That needs no new table. If the log is kept for less, the text says that number.
- The first sign-in of a user tells nothing. Neither does one from the server itself.
- Behind a reverse proxy that the server does not trust, everybody has the address of the proxy, so nothing is ever new. The help next to the box says so.
- A phone changes networks often. That is why channels hear only of administrators, and why a province is one network and not each address.

## Wide rights

Counted over the projects with hosts: a token is told of when it has one of these rights in two or more of them, or in all. Asking for all of them would let a thief leave out one;
asking for one would tell of everyday tokens. A project without hosts, as each server has at first, does not count. Where only one has hosts, a token for it reaches every host and is told of. The owner needs the right in each of them, as a global administrator or as a member.

| `can` | Permissions | Why |
|---|---|---|
| `manage_server` | `admin:*`, only in a token for all projects; others have no right over the server | |
| `run_commands` | `hosts:exec` | |
| `change_hosts` | `files:write`, `files:delete`, `rpc:invoke`, `plugins:manage`, `desktops:open`, `tunnels:open` | A written file or a plugin runs sooner or later; a desktop and a tunnel reach what runs there |
| `read_secrets` | `projects:secrets`, `projects:pki`, `hosts:enroll`, `inventory:secrets`, `files:read`, `recordings:read-input` | Keys and tokens, a host of one's own in the project, the keys and settings in the files of hosts, and the passwords that somebody typed |

Left out on purpose:

- `inventory:history` and `recordings:read`. They can show a secret by accident, but tokens that only look have them. Such messages would be ignored, and the others with them.
- `projects:settings` can add members, but gives only rights that the token has itself.
- `hosts:manage`, `hosts:upgrade`, `hosts:scan`, `inventory:refresh`, `inventory:policy`: they archive, update and look with what the server has. None runs what the caller brings.

## Turning the messages off

Whoever steals a session would do this first. So for a channel of the server with any of these events, turning it off, deleting it, taking one of them away, and
changing its address or key take the confirmation of [#706](confirm-identity.md), as a new token does: one answer counts 5 minutes. **An access token cannot do it** (403 `session_required`), since it cannot confirm.
It can still change the name, the language and all else, and a channel without these events.

- A last message goes to where the channel sent until now: who did it, how, and the events that had not arrived. With a new address, these go there too.
- It is written in the transaction of the change into `server_state` (key `goodbye:…`), with the sealed settings of before. So it outlives the channel and needs no migration.
- It is sent as any other, with the same attempts, and forgotten after the last. The change does not wait for it.
- Changing the address many times with one answer must not hold up others. A channel leaves at most 5 an hour, and a sixth change is refused (429 `rate_limited`, with
  `Retry-After`): made without a last message, it would hide what was waiting. Deleting is not refused and does not count. It happens once to a channel, always leaves a last message, and an
  administrator needs it when somebody else has moved the channel five times.
- Each round sends to the channels first, then at most 4 last messages, those tried least first. Of one channel it is only the oldest that is due, so the first address, that of the
  administrators, is told first and has the mail beside the limit.

## The limit for mails

All channels of the server share `--smtp-hourly-limit`. Whoever has only `admin:settings` could use it up, without a confirmation, and nobody would get a mail about accounts for the hour. So two counts are apart (in `server_state`):

- Tests of the server's channels: 30 mails an hour, and never from the count of all.
- When the count of all is used up, each channel may send one more message an hour if it is about accounts, and leave one last message. Together these have as many mails as the limit once more, and at least 200: the
  20 channels that there may be with 10 recipients each. With less, somebody could make 19 channels that use it up. So the server's channels send at most twice the limit, or the limit and 200, and the tests. What does not fit waits for the next hour. A channel that already waits for the limit is woken by such an event.

## Right password, no code

The web page signs in twice: without the code first, and the answer asks for it. So one sign-in that ends there says nothing and has no row in the activity log.
The server counts them for each user in memory, per replica, and a sign-in that works starts again at 0. The tenth in a row within 24 hours gets a row (`user.login_failed`, `no_code`) and counts as wrong codes do.

## Existing servers

An upgrade turns nothing on. *Admin → Server channels* shows a hint until somebody answers, once for the server:

| | English | Chinese |
|---|---|---|
| Title | No channel is told when accounts or rights change | 账号和权限变更时，目前没有渠道会收到消息 |
| Text | For example a new administrator, an access token with wide rights, or an administrator signing in from a new network. | 例如出现新的管理员、创建权限较大的访问令牌，或管理员从新的网络登录。 |
| Buttons | Turn on for all 2 channels · Leave off | 为全部 2 个渠道开启 · 不开启 |

Turning them on takes `admin:settings`, as any change of these channels, and `activity:read` for the whole server, since the channel will show what is there.

## Admin → Activity

Today no page shows the activity of the server itself; the API does (`GET /api/v1/activities`). A message needs something to
link to, so *Admin* gets the tab **Activity** (活动): the table of the projects, for sign-ins, accounts, rights and server
settings. `/admin/activity?entry=4182` opens the entry. It takes `activity:read` for the whole server.

## Later: the user's own mail

**Not in v2.13.0.** Users have no mail address today. *Account → Sign-in* gets **Messages about your account** (账号变更通知) with one optional address,
only where the server can send mail (`--smtp-*`).

- The server sends a code to the address, and uses it only after the code was typed in. Setting, changing or removing it asks who one is ([#706](confirm-identity.md)). The old address is told of a change.
- Told: a new password, second factor on, changed or off, passkey added or removed, new token or secret, wider rights, a changed global role, a sign-in from a new network. For everybody, not only administrators.
- Administrators do not see the address. It is not for signing in or for resetting a password.

| | English | Chinese |
|---|---|---|
| Card | Mail to this address when your password, second factor, passkeys, access tokens or role change, and when you sign in from a new network. | 密码、第二步验证、passkey、访问令牌或角色发生变更，以及从新的网络登录时，向此地址发送邮件。 |
| Subject | Your account has a new access token | 你的账号有新的访问令牌 |
| Text | The token "deploy" was created and is valid until 2027-03-29. | 令牌“deploy”已创建，有效期至 2027-03-29。 |
| To do | If this was you, there is nothing to do. If not, revoke the token and change your password. | 如果是你本人的操作，无需处理。否则请吊销该令牌并修改密码。 |
| Foot | This mail goes to the address that you gave in *Account → Sign-in*. You can stop it there. | 此邮件发送到你在“账号 → 登录”中填写的地址，可在该页面停止发送。 |

The other mails have the same form: what changed, and "If not, change your password", or "ask an administrator" for a role.

## What stays open

- An administrator who means harm can turn the channels off with their own password. The last message tells of it.
- A token for one project is told to nobody if others have hosts too, and neither are several of them, made one by one. The activity log has each.
- A viewer who becomes administrator of projects, and a session used from another network. Both can come later.
- Whoever can write to the database can do all this unseen.
- Slow guessing below ten in a row, and one password tried at many names, tell nobody.

## Tests

- Each event on each way that leads to it (page, API, invitation, command), and that the neighbours tell nothing.
- The texts in both languages for each kind of channel; a planted token, code and password in none of them.
- The limits of a day over two replicas and a restart; three events in one message.
- New network: known, 91 days old, first sign-in, IPv6, unknown provider, untrusted proxy.
- After an upgrade no channel has the events, and a new one has all five.
- The link opens its entry; without the right it says so.

## Size and order

Lines with tests and texts, estimated from the code that is there.

| Order | Part | Lines | Migration |
|---|---|---|---|
| 1 | Five events, texts, limits | 1100 | maybe, for the count of a day |
| 2 | Group in the dialog, defaults, hint | 350 | no |
| 3 | *Admin → Activity* | 250 | no |
| | Guides in two languages | 200 | |
| Later | The user's own mail | 900 | yes, the address |

1 to 3 go together, after [#706](confirm-identity.md).

## Decisions

1. **Channels are told of new networks for administrators only.** For everybody it would be noise.
2. **No mail addresses for users in v2.13.0.** That part stays here for later.
3. **The page *Admin → Activity* is built**, so that a message has something to link to.
4. **Each `platypus-cli login` of an administrator counts** as a token with wide rights. It can do as much as the others, and comes about every 90 days for each computer.

## Built differently

- An event is written in the transaction of its row in the activity log, not of the change itself. The row follows the change at once, but a server that is killed in between loses both.
- The JSON webhook keeps its `event` and `actor`, and has the rest in `account`: `user`, `token_name`, `network`, `activity_id` and others.
- An invitation cannot make an administrator, so it is no way to `account.new_admin`.
- A day is one of UTC. Wrong passwords where the page asks again who one is do not count as sign-ins.
- The names of places come from the lookup database as they are, as in messages about hosts.
- One call, `POST /api/v1/admin/alert_channels/account_events`, answers the hint for all channels.
- `GET /api/v1/activities` takes the `id` of an entry, and `GET /api/v1/account/access` without a project now has `activity:read` for the log of the server.
