# Stricter defaults for new servers (#708)

**Status: decided and built, for v2.14.0.** What was decided is in [Decisions](#decisions).

**In short.** The setup of a new server offers a passkey or an authenticator app, and to require one of everybody. New servers
ask for passwords of 12 characters. Common passwords are refused everywhere. Recordings are kept for ever, as before; the page says that they can
contain typed passwords, and the setting how many a shorter time deletes. `upgrade.sh` says where its backup is, that it is not
encrypted, and how to delete it. A new page, *Admin → Protections*, lists what is off and leads to the setting. Servers that exist keep their settings.

## What a person sees

The pictures are of the web UI with made-up data.

| Page | English | Chinese |
|---|---|---|
| Setup: the password, here a common one | [wide](stricter-defaults/1-setup-password-en-1440.webp), [narrow](stricter-defaults/1-setup-password-en-390.webp) | [wide](stricter-defaults/1-setup-password-zh-1440.webp), [narrow](stricter-defaults/1-setup-password-zh-390.webp) |
| Setup: the new step after it | [wide](stricter-defaults/2-setup-protect-en-1440.webp), [narrow](stricter-defaults/2-setup-protect-en-390.webp) | [wide](stricter-defaults/2-setup-protect-zh-1440.webp), [narrow](stricter-defaults/2-setup-protect-zh-390.webp) |
| The same where passkeys do not work, as at an IP address | [wide](stricter-defaults/2b-setup-protect-no-passkey-en-1440.webp), [narrow](stricter-defaults/2b-setup-protect-no-passkey-en-390.webp) | [wide](stricter-defaults/2b-setup-protect-no-passkey-zh-1440.webp), [narrow](stricter-defaults/2b-setup-protect-no-passkey-zh-390.webp) |
| Protections, on a server that existed before | [wide](stricter-defaults/3-protections-existing-en-1440.webp), [narrow](stricter-defaults/3-protections-existing-en-390.webp) | [wide](stricter-defaults/3-protections-existing-zh-1440.webp), [narrow](stricter-defaults/3-protections-existing-zh-390.webp) |
| Protections, on a new server where the setup and a channel are done | [wide](stricter-defaults/4-protections-new-en-1440.webp), [narrow](stricter-defaults/4-protections-new-en-390.webp) | [wide](stricter-defaults/4-protections-new-zh-1440.webp), [narrow](stricter-defaults/4-protections-new-zh-390.webp) |
| Settings: how many recordings a shorter time deletes | [wide](stricter-defaults/5-settings-retention-en-1440.webp), [narrow](stricter-defaults/5-settings-retention-en-390.webp) | [wide](stricter-defaults/5-settings-retention-zh-1440.webp), [narrow](stricter-defaults/5-settings-retention-zh-390.webp) |
| Recordings: one line above the list | [wide](stricter-defaults/6-recordings-en-1440.webp), [narrow](stricter-defaults/6-recordings-en-390.webp) | [wide](stricter-defaults/6-recordings-zh-1440.webp), [narrow](stricter-defaults/6-recordings-zh-390.webp) |

## Each point

| | Today | New server | Where |
|---|---|---|---|
| Second factor | required of nobody; the setup does not mention it | the setup offers it, with *Require this of everybody* ticked. *Not now* skips both | `auth.require_second_factor` |
| Password length | 8 characters | 12 | `auth.min_password_length` |
| Common passwords | accepted | refused, also on servers that exist | `internal/user` |
| Recordings | kept for ever | the same. The administrator can set a time | `recordings.retention_days` |
| Output of bulk tasks | kept for ever | the same. The administrator can set a time | `bulk_tasks.retention_days` |
| Backup of `upgrade.sh` | not encrypted, stays until somebody deletes it | the same, with a clear reminder, on every server | `scripts/upgrade.sh` |

### The second factor

After the first administrator is created, one page offers it. Both ways to that point, the wizard and the tab *First-time setup*,
lead there. It is the place of `SecondFactorRequired` with a way out: the app uses `SecondFactorSetup` and `RecoveryCodesDialog`, the
passkey the dialog of the account page.

- **A passkey is offered only where it works**: at a domain name with a certificate that the browser trusts. Most new servers have
  neither in the first minute, so most people see the app only.
- **With a new passkey, one more page asks to sign in with it once.** Then it is sure that it works, and the server lets only a session that was made with a passkey, or a user with an app, require one of others.
- *Require this of everybody* is saved after the user's own second factor works, as the server demands that today. The default of the
  setting itself stays *nobody*: a server that is set up by a script has nobody to ask, and *Not now* must not lock out the next user.
- **In daily use**: a code at each sign-in, at least once in 30 days. Each new user sets one up at the first sign-in. Tokens go on working. Who has only
  a passkey and loses it needs `platypus-server user remove-passkeys` or another administrator.
- ***Not now* with *everybody* ticked requires nothing of anybody.** The tick is sent only after the user's own second factor works, and the server refuses it from
  somebody without one. So the only administrator cannot be locked out. Leaving the page or closing the browser is the same as *Not now*.
- Nothing asks again after *Not now*. The page Protections shows it.

### Recordings

- **Kept for ever by default, also on new servers.** How long is for the administrator to set, as today.
- **The line above the list** says how long recordings are kept and that they can contain typed passwords. It takes the place of the box that is there
  only with a limit. While recording is off, the warning stays as it is.
- **A shorter time deletes within the hour**, and nothing brings them back. So the setting says before saving how many recordings that is, as
  *Require a second factor* does with people.
- The recordings themselves are not searched for passwords and masked: what is typed after a prompt cannot be told from other text for sure.

### Passwords

| [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html), 3.1.1.2 | Here |
|---|---|
| At least 15 characters where the password is the only factor, 8 with a second one | 12 for everybody. Without a second factor that is below the rule, so no text of the product names it |
| At least 64 characters allowed | bcrypt takes 72 bytes, which is 72 Latin or 24 Chinese characters. The refusal says so |
| Compared as a whole with a list of common passwords, and the reason given | Yes |
| No rules about digits and signs, no change after a time | As today: none |

- **The list** is built in, so that no server asks a website: passwords of 8 characters and more from the 100,000 most used ones of the British NCSC, and
  those of 12 and more from two lists of a million. They are from [SecLists](https://github.com/danielmiessler/SecLists) (MIT). Upper and lower case are the
  same. Also refused: the user name, `platypus`, and these or one character repeated.
- **Only new passwords.** Nobody is asked to change one, and a short one goes on working. The server cannot tell who has one, as it has only
  the hash, so no page can say it.
- **The setting** takes 8 to 64. The pages ask the server for the number in place of the 8 that is written in five forms today.
- **What a script meets**: `--bootstrap-admin-password` with 10 characters stops the first start of a new server, with the reason. This is for the changelog, and the
  examples and tests need longer ones. After the first start it is not read again.
- `user set-password` and links for a new password follow the same rule.

### The backup of `upgrade.sh`

It is not encrypted, as before. After the upgrade the script says in one block where it lies, that it holds the whole database, and the command that deletes
it. Only its owner can read the file (mode 600), also while it is written. Backups of earlier upgrades that are still in the folder are named too. The
script deletes none itself, nor can the server: with Compose it does not see that folder.

### The page Protections

*Admin → Protections*, for who has `admin:settings`. One sentence, then a row for each, those that are off first. A row says what is
the case and what can happen, and has one button that leads to the setting.

| Row | On when | Leads to |
|---|---|---|
| Second factor | required of everybody | the setting |
| New passwords | 12 characters or more | the setting |
| Plugin publishers | unknown ones are refused | the setting |
| Messages about accounts | a server channel gets them | *Server channels* |
| Encryption key | it is not in the data directory | [the guide](../hardening.md#do-these-first) |
| Approval of new hosts | required | the setting |

- **It does not nag.** No number in the status bar, no colour elsewhere: an administrator may have chosen so. That a protection is off is not a
  fault, so it is not among the checks of *Server status*.
- **The button** opens the settings at that row, as `/admin/settings#auth.min_password_length`.
- No button turns something on by itself: most of these need a look first.
- With a second factor for administrators only, the row is off and says so.
- Recordings have no row. Keeping them for ever is the default that was chosen, not a protection that is off.

## Servers that exist

A migration writes `auth.min_password_length` = 8 for a server that has a project or a host already, unless there is a value. Migrations 000068 and 000085 did the
same for plugin publishers and the mesh. So the upgrade refuses no script. The setting then reads *changed*, not *default*. No other default changes.

- The one thing that changes at once is that a new password must not be a common one.
- A backup of an older server, restored on a new one, counts as existing.
- An older version ignores the new setting after going back.
- Tests upgrade from the schema of v2.13.0, with SQLite and PostgreSQL.

## What is reused

| For | Is there |
|---|---|
| Different values for old and new servers | the pattern of migration 000068, with its test |
| Rows of the page | `internal/checks` and the rows of `ServerChecks.tsx` |
| The step in the setup | `CenteredPage`, `ChoiceGroup`, `SecondFactorSetup`, `RecoveryCodesDialog`, the passkey dialog |
| "How many does this touch" | the pattern of `WhoIsWithout.tsx` |
| Rule for passwords | `internal/user`, through which every new one goes |

New are one setting, one migration, one page, one step, the list, and two reading calls: the protections, and the number of recordings older than some days.

## Other defaults

| Default | Proposal |
|---|---|
| Output of bulk tasks is kept for ever | Leave it. The setting is there |
| Command history is stored with secrets in it, `full` | Not here. Masking would hide values that people look for, and it is a choice for each project. [The guide](../host-inventory.md#policy) has it |
| Sessions last 24 hours without use, 30 days at most | Leave it. Shorter ones cost everybody a code each day; since v2.13.0 what outlives a session asks again |
| The start-up enrollment token has no end | Leave it. Machines that start by themselves need it, and only who writes it into the configuration has one |
| Login events, alerts, reports, activity log are kept for ever | Leave it. They are the evidence, and have no typed text by design |
| Agents ask a website for their public address | Leave it. It concerns privacy, not protection, and can be switched off |
| Grafana of the Compose profile starts with `admin` / `admin` | Leave it. It listens on 127.0.0.1, and the guide says to change it |

**Left out on purpose**: a score or grade, hiding rows, reminders by message, a meter for the strength of a password, asking Have I Been Pwned, rules about
characters, passwords that expire, several profiles such as "strict" and "relaxed".

## Decisions

1. **Second factor in the setup**: offered, may be skipped, *everybody* is ticked.
2. **Recordings and the output of bulk tasks**: kept for ever, and the administrator can set a time. *Proposed was* 180 days.
3. **Passwords: 12 characters** on new servers. *Proposed was* 15.
4. **Common passwords are refused on servers that exist too**, for passwords that are set from then on.
5. **The backup of the upgrade is not encrypted**, and the script reminds of deleting it. *Proposed was* a password that the script shows.
