# Confirm who you are before a new access token (#706)

**Status: built, for v2.13.0.** What was decided is in [Decisions](#decisions). It continues [the second factor](second-factor.md) and [passkeys](passkeys.md).

**In short.** Making an access token, or giving one more rights, asks for a passkey, or for the password and the code. It is
the check that backups and administrators have today. After an answer the page does not ask again for 5 minutes. A new
password revokes the tokens unless the user keeps them. Existing tokens go on working.

**Why.** A stolen session ends with the sign-out or after 30 days. A token made with it lives up to 365 days and stays when the
session ends, so whoever sits at an open browser for a minute can come back for a year.

## What a person sees

The pictures are of the real web UI with a throwaway change.

| Picture | Shows |
|---|---|
| With a passkey: [wide](confirm-identity/1-passkey-first-1440.webp), [narrow](confirm-identity/1-passkey-first-390.webp) | A new token. The passkey is the first answer; the password is one click away |
| Without one: [wide](confirm-identity/2-password-and-code-1440.webp), [narrow](confirm-identity/2-password-and-code-390.webp) | Password, and the code of who has a second factor |
| Command line: [wide](confirm-identity/3-command-line-1440.webp), [narrow](confirm-identity/3-command-line-390.webp) | The page that `platypus-cli login` opens. It asks before it shows the code |
| New password: [wide](confirm-identity/4-new-password-1440.webp), [narrow](confirm-identity/4-new-password-390.webp) | The tokens that go with it, and the box that keeps them |

A passkey comes first only if the account has one for the address in the browser. The new order holds wherever the dialog is
used today. Its text:

| Where | English | Chinese |
|---|---|---|
| Tokens | So that nobody else can use your signed-in browser to create an access token. After this, the page does not ask again for 5 minutes. | 以防他人使用你已登录的浏览器创建访问令牌。确认后，在此页面中 5 分钟内不再询问。 |
| A channel | So that nobody else can use your signed-in browser to stop messages about accounts and rights. After this, the page does not ask again for 5 minutes. | 以防他人使用你已登录的浏览器关闭账号和权限消息。确认后，在此页面中 5 分钟内不再询问。 |
| Everything else | So that nobody else can use your signed-in browser for this. | 以防他人使用你已登录的浏览器执行此操作。 |

## What asks

| Asks | Does not ask |
|---|---|
| A new token, on the token page and for an AI client | Looking at tokens |
| A new secret for a token | Ending the old secret, revoking |
| The code for `platypus-cli login` | Name and description |
| The code for its [terminals](terminal-cli.md) | Fewer rights |
| Wider rights: a permission or project more, "all projects", an address more, or no limit of addresses any more | |
| Stopping what a channel tells of [accounts and rights](account-messages.md#turning-the-messages-off) (#707) | Any other change of a channel |

"Wider" compares the lists as they are written. A smaller network in place of a larger one is a new entry, so it asks too: a
question too many, but a rule that is easy to check. The transaction of the change refuses a token that is not the one that was compared.

## One check

`confirmIdentity` in `operations/confirm.go` stays the only one: a passkey, the password and the code, or the way of an
edition through its hook. Its limits for wrong answers stay.

1. The page sends its request. The server answers 403 `confirmation_required`, as for backups today.
2. The page asks and sends the answer to the new `POST /account/confirm`, which runs the check and answers with a **receipt**.
3. The page sends its request again, with the receipt in the header `X-Platypus-Confirmation`.

The bodies of the token calls do not change. Backups, administrators, the second factor and passkeys take no receipt: they ask each time, as today.

## "Just confirmed"

| Question | Answer |
|---|---|
| How long | 5 minutes from the answer. Using it does not extend it |
| What it is | The way and the end, with a MAC that also covers the session, the password hash and which second factors there are. The key comes from the KEK, as for the challenges of passkeys; without a KEK it is a random one of the process |
| Where it is kept | In the memory of the page. Not in `localStorage`, where the session token is, and not in the database |
| What it is good for | The actions in the table above, with this one session. It ends with the session, with a new password, and when an app or a passkey is added or removed |
| Several replicas | Any of them can check it |
| Reloading, another tab | Asks again |
| Signing in on the page | Gives one too, so `platypus-cli login` right after signing in does not ask twice. A sign-in of an edition gives none; its hook decides |

**A copied session** (there is no cookie; the web UI sends a token in a header) has no receipt, and cannot get one without the
passkey or password. So it makes no token, also while its user has just confirmed.

**What is left**: whoever controls the page itself, by a script in it or malware on the computer, can use the 5 minutes, or
wait for the next answer. Asking each time would not stop that either.

## A new password

*Account → Sign-in → Change password* revokes the tokens and the links made for others and for wall screens. The page lists
the tokens with their last use, and has the box **Keep these tokens and links** (保留这些令牌和链接), not ticked. Somebody who thinks that the
password is known elsewhere is then safe without knowing about tokens. An administrator who resets a password revokes them already.

In the API `revoke_tokens` stays `false` when it is absent, so scripts do not change. The page always sends it.

## Programs and the CLI

| | Meets |
|---|---|
| A program or AI client with a token | Nothing. A token cannot make personal tokens today either |
| `platypus-cli login` and its terminals | The question in the browser, before the code. The protocol is the same, so older CLIs work. `--token-stdin` too |
| A script that signs in with the password and makes a token | 403 `confirmation_required`. It calls `POST /account/confirm` first. This is for the changelog and the upgrade guide; our own tests and scripts do it too |
| A web page that was open during the upgrade | An error at a new token, until it is reloaded |

This holds for every server after the upgrade, without a setting: nothing that runs stops, and a setting would be one more thing that a thief looks for.

## Activity log

- `confirmed_with` on a new token, a new secret, wider rights and a sign-in for terminals: `passkey`, `password`,
  `password_and_code`, `password_and_recovery_code` or what an edition calls its own. Before, only passkeys and editions were written there; backups and administrators have the others too.
- A refused answer is a row of its own, `user.confirm`. With `for` it says what for: `new_token`, `new_secret`, `wider_token`, `cli_code` or `terminal_code`. The page sends that with the answer; it is what the client says, not what the receipt is good for. The right password without the code of the second factor is the same row, as at sign-in. The first answer 403, which every new token gets, leaves no row.

## Texts that changed with it

[second-factor.md](second-factor.md#sessions-tokens-and-other-ways-in) said that making a token does not ask, because who has a stolen browser can already
run commands. That is right for commands and wrong for tokens: a command needs the session, a token outlives it.

| Where | New text |
|---|---|
| "It is not asked before terminals, …" | It is not asked before terminals or deleting something else. Who has stolen a signed-in browser can already run commands on the hosts, and one more question at a few buttons does not change that; it only teaches people to type codes without thinking. **A token is different: it lives on when the session has ended.** |
| Table "Asked before" | One more row: A new access token, a new secret, wider rights, a sign-in of the CLI. *It stays when the session ends* |
| Table of ways in, *Access tokens* | "Making one takes a session **and the question again**" |
| Decision 3 | A code is asked for again also before a new token |

Also: SRV-12 and R-21 of the [threat model](threat-model.md), [terminal-cli.md](terminal-cli.md), and the guides for
the CLI, passkeys, tokens and upgrades, in both languages.

## What stays open

With a stolen session one can still run commands, make schedules and enrollment tokens. With that of an administrator one can also
get lasting access as an ordinary user, with a role in any project: create one with a password, invite one, set the password of one, or
make a link for a new password. Only what concerns an administrator asks. Some of this lasts longer than the session, so the
receipt does not close every way to stay; it closes the one by a token of the user themselves. The activity log has all of it.

## Tests

- Each action in the left column without an answer, with a wrong one, and with each right one. Each in the right column without.
- The receipt with another session, after a new password or second factor, after 5 minutes, changed, after signing out, on a second replica, for a backup: refused, except on the replica.
- Wider rights: each kind, and two changes at the same moment.
- An older CLI signs in. A new password with and without the box, and by the API without the field.
- One browser test makes two tokens and is asked once.

## Size

No migration, no new dependency. Lines with tests and texts, estimated from the code that is there.

| Part | Lines |
|---|---|
| Server: call, receipt, the actions, activity log | 700 |
| Web UI: dialog, receipt, tokens, command line, password | 450 |
| Our scripts and tests; guides in two languages | 350 |

## Decisions

1. **"Just confirmed" is 5 minutes.**
2. **The API keeps the tokens** when a script changes the password and does not say, as today. Only the page has the new default.
