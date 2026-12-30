# A second factor at sign-in (#610)

**Status: being built.** This is the first step: the codes of an authenticator
app (TOTP). Passkeys come later. What was decided is in
[Decisions](#decisions).

**In short.** A user scans a QR code with an authenticator app. From then on
signing in takes the password and a code of six digits. Ten recovery codes
help when the phone is gone, then an administrator, then a command on the
server. An administrator can require it for nobody, administrators or
everybody. Tokens go on working as they are. The server needs no new
dependency, the web UI a small one for the QR code.

* [What a person sees](#what-a-person-sees)
* [Checking a code](#checking-a-code)
* [Recovery](#recovery)
* [Requiring it](#requiring-it)
* [Sessions, tokens and other ways in](#sessions-tokens-and-other-ways-in)
* [Storage](#storage)
* [API and activity log](#api-and-activity-log)
* [Dependencies](#dependencies)
* [Threats](#threats)
* [Tests](#tests)
* [Order of work](#order-of-work)
* [Decisions](#decisions)

## What a person sees

| Drawing | Shows |
|---|---|
| `1-sign-in` | The code after the password, and the same field with a wrong code |
| `2-setup` | *Account → Sign-in*: QR code, typed key, first code |
| `3-recovery-codes` | The ten codes, shown once |
| `4-account` | The page once it is on |
| `5-required` | Somebody without one, on a server that requires it |
| `6-admin` | The users with their second factor, the setting, removing one |

The tab *Password* of the account page becomes *Sign-in* and has both.

**Setup.** The password first, so that somebody at an unlocked browser cannot
add a phone of their own; right after signing in it is not asked for twice.
Then the QR code, and below it the same key as text in groups of four. On a
phone the QR code cannot be scanned by the phone itself, so there a button
opens the app (`otpauth://` link) and the key can be copied. A code from the
app finishes the setup. Until it is right, the server stores nothing: a setup
that is broken off changes nothing.

**Another phone.** The same page with the password and a current code, or a
recovery code. The old phone works until the new one has given a code.
Turning it off and new recovery codes ask for the same.

**Names in the app.** `Platypus (platypus.example.com)` and the user name, so
that two servers are two entries.

## Checking a code

The standard is [RFC 6238](https://www.rfc-editor.org/rfc/rfc6238): SHA-1, six
digits, 30 seconds, a secret of 20 random bytes. Other values are safer only
on paper, and some apps ignore them and then show wrong codes.

`POST /auth/login` gets an optional field `code`. The web UI sends name and
password; if the answer is `second_factor_required`, it asks for the code and
sends all three. So there is no half signed-in state on the server that could
be stolen or left behind.

1. The password is checked as today, with its [limits](../api.md#limits).
2. Without a second factor the user is in.
3. Without `code`, or with a wrong one: 401 `second_factor_required`. This
   ends no count of wrong passwords and adds none.
4. With a right one: a session.

This tells somebody who guesses that the password was right. Hiding it would
mean asking everybody for a code, also those who have none.

**Clocks.** The code of now, the one before and the one after are good, so the
phone may be 30 seconds off. At setup the server also looks ten minutes in
both directions, only to say "the clocks of your phone and the server differ
by about 4 minutes" in place of "wrong code". At sign-in it does not say so:
somebody guessing would learn a code of the near future. There the page shows
the time of the server when a code was wrong. If the server's own clock is
wrong, no code works for anybody; recovery codes and the command below still
do.

**Only once.** The server keeps the number of the last 30 seconds it accepted
(`last_step`), and only later ones are good. The last code used again is
refused with "wait for the next code" and is no wrong guess. Who signs in
twice in a row waits up to 30 seconds.

**Guessing.** Only somebody with the right password gets here. So a stranger
cannot use this limit to lock a user out, and it can be strict. It counts for
each user, whatever the address, in the row of the second factor:

- Five wrong codes in a row are free. Then the codes are locked for 30
  seconds, doubling up to 24 hours. A right code ends the count.
- That is about 17 guesses in the first day and one a day later. With three
  good codes in a million, the chance in a whole year is about 0.1%.
- Reading the row, comparing and writing are one write transaction. These run
  one after the other, also over several replicas, so parallel guesses and the
  same code twice at once do not get through.
- A recovery code works during the lock. The lock ends with time, with a
  recovery code, or when an administrator removes the second factor. No new
  password ends it, whoever sets it: they could set one after every five
  guesses.
- After signing in, the page says "4 wrong codes since your last sign-in.
  Somebody may know your password", with a link to change it.

## Recovery

**Recovery codes.** Ten, each for one sign-in, such as `k7qm-2xwd-pfra-t4hc`:
80 random bits in base32. They are shown once, to copy or save as a file. The
field for the code takes them too. A used one is deleted. After signing in
with one the page says how many are left and leads to setting up the new
phone. New codes replace all old ones.

**An administrator.** *Admin → Users → Remove second factor.* The rule is that
of resetting a password: `admin:users`, and every permission that the user
has, on the server and in each project. The user signs in with the password
alone and sets up a new phone; their sessions end, because the lost phone may
have one, and their tokens stay. The dialog says to make sure who is asking,
for example by calling them. For oneself the button is refused: that takes the
password and a code, on the account page. An access token cannot do it, whatever its scopes.

**The last administrator.** On the server itself, as `link-key` works today:

```console
$ platypus-server user remove-second-factor alice
Removed the second factor of alice and ended 2 sessions. alice now signs in
with the password alone.
```

It writes to the database, so it needs the server's configuration and its
account, for example with `docker compose exec platypus-server` in front. The
server can keep running; it notices within 30 seconds. Whoever can do this can
read the database and the key already, so it gives nobody more than they have.

## Requiring it

*Admin → Server settings → Sign-in → Require a second factor*: **nobody** (the
default), **administrators**, **everybody**. Key `auth.require_second_factor`.
An administrator is who has the global role `admin` or another global role
with an `admin:` permission. Admins of a project are not meant: with them,
choose everybody.

- **Somebody without one signs in with the password** and sees one page: set
  it up, or sign out. The session can do nothing else.
- **People who are signed in** see that page at their next click. Their
  terminals and tunnels end within 15 seconds, as after any lost permission,
  and their live events at the next check.
  Before saving, the page says how many people that is.
- **Whoever turns it on must have one**, so they have seen that it works. No
  one is locked out by the setting: setting one up is always possible.
- While it is required, one can replace it but not turn it off.
- *Admin → Users* shows who has one, and filters by it.

**Where it is checked.** `TokenVerifier` puts `MustSetUp` on the principal of
a browser session when it reads the user's role, and again at each re-check.
`authz.Authorize` then refuses every action but two: setting up and signing out.
Authentication (`admit`) refuses it too, for the few routes without an
operation. So a new route is closed without anybody thinking of it. The answer
is 403 `second_factor_setup_required`. A changed role clears the cache of sessions on every replica today; a change of
this setting will too.

## Sessions, tokens and other ways in

| Way in | With this |
|---|---|
| Browser sessions | As today: 24 hours without use, 30 days at most. Turning it on ends the user's other sessions, which were made with the password alone |
| "Do not ask again on this computer" | Not offered ([decision 4](#decisions)) |
| Access tokens (REST, scripts) | Not affected, also where it is required: a program has no phone. Making one takes a session and the question again. The tokens of a user stay when it is turned on; the page links to them |
| MCP | A token, so the same |
| CLI | The sign-in through the browser ([#627](https://github.com/WangYihang/Platypus/issues/627)) gives its code only to a signed-in session. The CLI never asks for the six digits |
| Port forwarding codes | Made by a session, and end with it. No change |
| Schedules and bulk tasks | Go on |
| Desktop app | Has the same sign-in page. An app older than this says "wrong user name or password" for a user with a second factor, so upgrade the app first |
| `POST /auth/login` in scripts | Answers `second_factor_required` for such a user. Use a token |

A token cannot read or change the second factor of its owner, remove that of
somebody else, or change `auth.require_second_factor`, whatever its scopes:
these operations take a browser session, as making a token does (403
`session_required`). This follows #609, where tokens no longer change the
account.

**Asking for the password and the code again.** For what would give the thief
of a session more than the session, or take it from its user. One rule for
administrators: a change to who is one, or to the account of one, needs the
person.

| Asked before | Because |
|---|---|
| Making and downloading a backup of the server (#642) | The file has every secret |
| A new access token, a new secret, wider rights, a sign-in of the CLI ([#706](confirm-identity.md)) | It stays when the session ends |
| [Giving somebody else access](confirm-identity.md#other-people): a user, an invitation, a password, more rights, a member; removing a second factor. One answer counts for 5 minutes | It stays when the session ends |
| Giving somebody the role `admin`, or a global role with an `admin:` permission | It stays when the session ends |
| Taking such a role away, or deleting the user | It locks the others out. And a role taken away first would leave an ordinary account, whose password takes no question |
| Setting the password or removing the second factor of such a user | The same, with their account |
| Adding an `admin:` permission to a global role that somebody has, or taking one out | The same, for all of them |
| One's own second factor: another phone, turning it off, new recovery codes | With the code alone, wrong ones would lock the codes of the user |

One check does it for all (`operations/confirm.go`): the password first, so that
a wrong one uses up no code, then the code of who has a second factor. The
password has the same limits as for changing it. The page sends the request
without either; the server answers 403 `confirmation_required`, the page asks,
and sends it again. The storage decides in the transaction of the change whether
it is about an administrator, so a role that changes in the same moment does not
slip through. A code works once: making a backup and downloading it within 30
seconds takes two.

A token cannot do any of this (`session_required`). A script makes an
administrator, or sets the password, with `platypus-server user make-admin` and
`set-password` on the server; for the rest there is the page.

It is not asked before terminals or deleting something else. Who has stolen a signed-in browser can already run
commands on the hosts, and one more question at a few buttons does not change
that; it only teaches people to type codes without thinking ([decision 3](#decisions)). A token is different: it lives on when the
session has ended. So a new one asks since v2.13.0 (#706), and the answer counts for 5 minutes; see [its design](confirm-identity.md).

## Storage

Migration **000116**, new tables only, the same SQL for SQLite and PostgreSQL:

```sql
CREATE TABLE user_totp (
    user_id         TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    secret          TEXT NOT NULL,              -- sealed with the KEK: nonce and ciphertext, base64
    last_step       BIGINT NOT NULL,            -- the last 30 seconds whose code was used
    failures        BIGINT NOT NULL DEFAULT 0,  -- wrong codes in a row
    locked_until_ms BIGINT NOT NULL DEFAULT 0,
    created_at_ms   BIGINT NOT NULL
);
CREATE TABLE user_recovery_codes (
    code_hash TEXT PRIMARY KEY,                 -- SHA-256 of 80 random bits
    user_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX idx_user_recovery_codes_user ON user_recovery_codes(user_id);
```

- **The secret** is sealed by `cryptobox` with the key-encryption key (KEK),
  as CA keys and project secrets are. It cannot be a hash: the server needs it
  to calculate codes. It is shown at setup and never again.
- **Recovery codes** are hashes. A slow hash is not needed for 80 random bits,
  and they work even if the KEK is lost.

| Somebody has | They get |
|---|---|
| The database | Who has a second factor. No code, no recovery code |
| The database and the KEK | The codes. They still need the password, stored with bcrypt. [Keep the KEK apart from the data](../hardening.md#do-these-first), in backups too |
| Write access to the database | Everything, as today: they can delete the row |

**Several replicas.** Nothing is kept in memory: the last step, the count and
the recovery codes are in the database, and all replicas have the same KEK.
Their clocks must agree, which `--cluster` needs already.

**Upgrade.** An older server does not know the tables and would take the
password alone. So during a rolling upgrade nobody can set one up until every
replica knows them, with the mechanism for [new
formats](../upgrading.md#new-on-disk-formats) that exists. After going back to
an older release the password alone is enough again; the upgrade guide says
so.

## API and activity log

| Call | |
|---|---|
| `POST /auth/login` | `code` added. The session comes with `must_set_up_second_factor`, `wrong_codes` and `recovery_codes_left`; the refusal with `reason`, `methods` and `server_time` |
| `GET /account/second-factor` | On or off, since when, recovery codes left, required or not |
| `POST /account/second-factor/new` | A new secret, as text and as `otpauth://` URI. Stores nothing |
| `PUT /account/second-factor` | `secret`, `code` from the app, `account_password` and, for another phone, `current_code`. Turns it on or changes the phone; answers the recovery codes |
| `POST /account/second-factor/recovery-codes` | `account_password` and `code`. New ones |
| `POST /account/second-factor/remove` | `account_password` and `code` |
| `POST /users/{id}/second-factor/remove` | For administrators. Of another administrator with `account_password` and `code` |
| `GET /admin/second-factor` | How many administrators and users there are, and how many have none |

New error codes: `second_factor_required` (401),
`second_factor_setup_required` (403) and, from #609, `session_required` (403).
The texts of the first two say what is missing and that
programs use a token. During the lock the answer is 429 `rate_limited` with
`Retry-After`. Without a KEK, setting up answers `not_configured`.

The browser sends the new secret back in `PUT` instead of the server keeping
it. That needs no row for setups that are never finished. A user could send a
weak one, but could as well give their secret away.

| Activity | |
|---|---|
| `user.login` | `method`: password, authenticator app or recovery code |
| `user.login_failed` | New reason `wrong_code`; `code_locked` while locked. Asking for a missing code is no failure and no row |
| `user.second_factor_on`, `_changed`, `_off` | By the user |
| `user.recovery_codes_new` | |
| `user.second_factor_remove` | By an administrator, or by the system for the command on the server |

Codes, secrets and recovery codes are never in the activity log, the log or
traces.

## Dependencies

| For | Choice | Instead of |
|---|---|---|
| Codes | Standard library (`crypto/hmac`, `crypto/sha1`, `encoding/base32`), about 15 lines. A trial gives the values of the RFC. `gosec` needs a reason for SHA-1: HMAC-SHA-1 is what the standard asks for, and is not broken | `pquerna/otp`, which also brings a library for bar codes |
| QR code | `uqr` in the web UI: MIT, no dependencies, 3.9 KB compressed, loaded with the setup page only | `qrcode-generator`, 7.6 KB, or `qrcode.react`, 6.2 KB. Writing one: a few hundred lines to maintain. None: everybody types 32 characters |

The QR code is drawn in the browser. It holds the secret, so no outside
service may draw it.

## Threats

| Threat | Answer |
|---|---|
| A stolen or guessed password | Not enough for a session |
| Guessing codes with the right password | The lock, for each user over all addresses and replicas; the user is told |
| A code read over the shoulder or from the network | Works once |
| Changing the phone with a stolen session | Needs the password and a current code. For a first phone, the password |
| Locking or using up the codes of somebody with their session | The password comes first; its limit is counted per session |
| Making oneself an administrator with a stolen session, or taking the others away | Needs the password and a code |
| Talking an administrator into removing it | The dialog says to check who is asking; the activity log has it |
| A copy of the database | See [Storage](#storage) |

**What stays open**, for the [threat model](threat-model.md):

- A false sign-in page can ask for password and code and use both at once.
  Only passkeys stop that.
- It does not protect a session or token that is stolen.
- Where it is required, somebody with the password of a user who has not set
  one up yet can do so first. Requiring it early keeps that time short, and
  *Admin → Users* shows who is missing.
- A right password without a code leaves no row in the activity log. The page
  always asks in two steps, so every sign-in would leave one, and nobody would
  look at them. The first wrong code is there.
- Whoever has the password can keep the codes locked with wrong ones. A
  recovery code works all the same.

## Tests

- The values of RFC 6238; one step before and after; two steps off refused.
- The same code twice, also at the same moment and on two replicas: one
  session.
- Parallel wrong codes count each; the lock grows, survives a restart, and
  ends with a right code, not with a new password by the user or an
  administrator. A recovery code works during it, and ends it.
- A recovery code works once; new ones end the old ones.
- `internal/server/access`: every route, WebSocket and MCP tool with a session
  that must set up first is refused, but for setup and signing out. A token of
  the same user works, and is refused for the second factor itself.
- Turning on the setting ends a running terminal and a tunnel of a session
  without one, and not of a session with one; also when a role changes to
  administrator.
- Who may remove it: each kind of caller, as for resetting a password; no
  token, which may not change the setting either.
- The command, on SQLite with the server running and on PostgreSQL.
- Setting up is refused while a replica of the older version is alive.
- Secrets: a planted secret, code and recovery code are in no log, trace,
  activity row or plain column.
- A lost KEK: sign-in fails closed, a recovery code works.
- UI: the flows of the drawings, by keyboard and at 390 px. One e2e test signs
  in with a code that it calculates itself.

## Order of work

1. **Server**: migration, codes, sign-in, account, setting, administrator,
   command, tests; API, hardening and upgrade guides in English and Chinese.
2. **Web UI**: sign-in, account, users, setting.
3. **Later, passkeys**: a table of their own beside `user_totp`. The page, the
   recovery codes, the setting and `second_factor_required` stay; its
   `methods`, now `totp` and `recovery_code`, get one more.

#609 and #627 can be built before or after: they touch the same page and
`Authorize`, but no table or rule of this.

## Decisions

1. **Nobody has to use it after the upgrade.** Who runs the server turns the
   setting on when they are ready.
2. **A requirement applies at once.** Before saving, the page says how many
   people it sends to the setup.
3. **A code is asked for again** to change the second factor itself, to back up
   the server, to change who is an administrator or the account of one, and since v2.13.0 before a new token. Not before other
   dangerous things: who sits at an open browser can already run
   commands on the hosts.
4. **No "do not ask again on this computer"** in the first version. It is easy
   to add.
5. **An administrator's button is enough** for somebody who lost the phone,
   with the reminder to make sure who is asking. A new password would end the
   user's tokens and scripts too.
