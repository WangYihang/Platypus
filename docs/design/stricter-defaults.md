# Stricter defaults for new servers (#708)

**Status: a proposal, for v2.14.0. Nothing is built.** What has to be decided is in [Decisions](#decisions).

**In short.** The setup of a new server offers a passkey or an authenticator app, and to require one of everybody. New servers
delete recordings after 180 days and ask for passwords of 15 characters. Common passwords are refused everywhere.
`upgrade.sh` encrypts its backup. A new page, *Admin → Protections*, lists what is off and leads to the setting. Servers that exist
keep their settings, and see the difference on that page.

## What a person sees

The pictures are of the real web UI with a throwaway change and made-up data.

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
| Recordings | kept for ever | deleted after 180 days | `recordings.retention_days` |
| Password length | 8 characters | 15 | `MinPasswordLength` in `internal/user`, becomes `auth.min_password_length` |
| Common passwords | accepted | refused, also on servers that exist | `user.HashPassword` |
| Backup of `upgrade.sh` | not encrypted, stays until somebody deletes it | encrypted. The same for every server | `scripts/upgrade.sh` |

### The second factor

After the first administrator is created, one page offers it. Both ways to that point, the wizard and the tab *First-time setup*,
lead there. It is the place of `SecondFactorRequired` with a way out: the app uses `SecondFactorSetup` and `RecoveryCodesDialog`, the
passkey the dialog of the account page.

- **A passkey is offered only where it works**: at a domain name with a certificate that the browser trusts. Most new servers have
  neither in the first minute, so most people see the app only.
- *Require this of everybody* is saved after the user's own second factor works, as the server demands that today. The default of the
  setting itself stays *nobody*: a server that is set up by a script has nobody to ask, and *Not now* must not lock out the next user.
- **In daily use**: a code at each sign-in, at least once in 30 days. Each new user sets one up at the first sign-in. Tokens go on working. Who has only
  a passkey and loses it needs `platypus-server user remove-passkeys` or another administrator.
- Nothing asks again after *Not now*. The page Protections shows it.

### Recordings

- **180 days**: about six months, and what the command history and the changes of a host have today. China's Cybersecurity Law of 2016
  asks for at least six months of network logs (Article 21; its number may differ since the amendment of 2026). Whether a recording is
  such a log is a question for a lawyer; the activity log is kept for ever in any case.
- **The line above the list** says how long recordings are kept and that they can contain typed passwords. It takes the place of the box that is there
  only with a limit. While recording is off, the warning stays as it is.
- **In daily use**: recordings older than that are gone. Who needs them longer sets a year, or 0.
- **A shorter time deletes within the hour**, and nothing brings them back. So the setting says before saving how many recordings that is, as
  *Require a second factor* does with people. *Back to default* asks first: on a server that exists it would mean 180 days.
- The recordings themselves are not searched for passwords and masked: what is typed after a prompt cannot be told from other text for sure.

### Passwords

| [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html), 3.1.1.2 | Here |
|---|---|
| At least 15 characters where the password is the only factor, 8 with a second one | 15 for everybody: when the password is chosen, the second factor is not there yet |
| At least 64 characters allowed | bcrypt takes 72 bytes, which is 72 Latin or 24 Chinese characters. The refusal has to say so in plain words |
| Compared as a whole with a list of common passwords, and the reason given | Yes |
| No rules about digits and signs, no change after a time | As today: none |

- **The list** is built in, so that no server asks a website: passwords of 8 characters and more from the 100,000 most used ones of the British NCSC (47,369), and
  those of 15 and more from two lists of a million (15,960). About 285 KB compressed, from [SecLists](https://github.com/danielmiessler/SecLists) (MIT). Upper and lower case are the
  same. Also refused: the user name, `platypus`, and these or one character repeated.
- **Only new passwords.** Nobody is asked to change one, and a short one goes on working. The server cannot tell who has one, as it has only
  the hash, so no page can say it.
- **The setting** takes 8 to 64. The pages ask the server for the number in place of the 8 that is written in five forms today.
- **What a script meets**: `--bootstrap-admin-password` with 10 characters stops the first start of a new server, with the reason. This is for the changelog, and the
  examples and tests need longer ones. After the first start it is not read again.
- `user set-password` and links for a new password follow the same rule.

### The backup of `upgrade.sh`

It lies beside the data that it was made from, so a password in a file there would protect nothing. The script makes a random one,
shows it before the restart and at the end, and has it in memory for going back by itself. With `PLATYPUS_BACKUP_PASSWORD` set it
takes that one.

- **In daily use**: one more line to copy. Whoever loses it cannot go back days later, but can still delete the file.
- An encrypted backup has the keys too, so it also works on another machine. It needs about 320 MB of memory for a moment: `--no-encryption` keeps
  the way of today, and the script names it when the backup fails.
- The script lists backups of earlier upgrades that are still in the folder, with the command that deletes them. It does not delete
  them itself, nor can the server: with Compose it does not see that folder.
- The server counts an encrypted backup as the last one and is quiet for 7 days. This one is on the same disk, so it must not count. The old
  server makes it, so that works from the second upgrade on.
- To try before it is built: going back by itself with a password, in Compose with a KEK as a secret and with systemd.

**Instead**: deleting it after a time. Nothing on the machine would do that reliably: the script has ended, a timer is lost with a restart,
and the server cannot see the file.

### The page Protections

*Admin → Protections*, for who has `admin:settings`. One sentence, then a row for each, those that are off first. A row says what is
the case and what can happen, and has one button that leads to the setting. Where a new server has another default, it says which.

| Row | On when | Leads to |
|---|---|---|
| Second factor | required of everybody | the setting |
| Keeping recordings | there is a limit, or recording is off | the setting |
| New passwords | 15 characters or more | the setting |
| Plugin publishers | unknown ones are refused | the setting |
| Messages about accounts | a server channel gets them | *Server channels* |
| Encryption key | it is not in the data directory | [the guide](../hardening.md#do-these-first) |
| Approval of new hosts | required | the setting |

- **It does not nag.** No number in the status bar, no colour elsewhere: an administrator may have chosen so. That a protection is off is not a
  fault, so it is not among the checks of *Server status*.
- **The button** opens the settings at that row. The page has over 20 cards today and cannot be linked into.
- No button turns something on by itself: most of these need a look first.
- With a second factor for administrators only, the row is off and says so.

## Servers that exist

A migration writes the values of today for a server that has a project or a host already: `recordings.retention_days` = 0 and
`auth.min_password_length` = 8, unless there is a value. Migrations 000068 and 000085 did the same for plugin publishers and the mesh. So
the upgrade deletes no recording and refuses no script. These settings then read *changed*, not *default*.

- The one thing that changes at once is that a new password must not be a common one.
- A backup of an older server, restored on a new one, counts as existing.
- An older version ignores the new setting after going back, and reads the 0 for recordings as before.
- **The test that matters most**: a server with old recordings is upgraded, from SQLite and PostgreSQL, and the hourly cleaning deletes none.

## What is reused

| For | Is there |
|---|---|
| Different values for old and new servers | the pattern of migration 000068, with its test |
| Rows of the page | `internal/checks` and the rows of `ServerChecks.tsx` |
| The step in the setup | `CenteredPage`, `ChoiceGroup`, `SecondFactorSetup`, `RecoveryCodesDialog`, the passkey dialog |
| "How many does this touch" | the pattern of `WhoIsWithout.tsx` |
| Rule for passwords | `user.HashPassword`, through which every new one goes |
| Encrypting | `platypus-server backup` and `restore`, as they are |

New are one setting, one migration, one page, one step, the list, and two reading calls: the protections, and the number of recordings older than some days.

## Other defaults

| Default | Proposal |
|---|---|
| Output of bulk tasks is kept for ever | **Take it along**, with 180 days: it can hold secrets as recordings do. The same line in the migration, no page |
| Command history is stored with secrets in it, `full` | Not here. Masking would hide values that people look for, and it is a choice for each project. [The guide](../host-inventory.md#policy) has it |
| Sessions last 24 hours without use, 30 days at most | Leave it. Shorter ones cost everybody a code each day; since v2.13.0 what outlives a session asks again |
| The start-up enrollment token has no end | Leave it. Machines that start by themselves need it, and only who writes it into the configuration has one |
| Login events, alerts, reports, activity log are kept for ever | Leave it. They are the evidence, and have no typed text by design |
| Agents ask a website for their public address | Leave it. It concerns privacy, not protection, and can be switched off |
| Grafana of the Compose profile starts with `admin` / `admin` | Leave it. It listens on 127.0.0.1, and the guide says to change it |

**Left out on purpose**: a score or grade, hiding rows, reminders by message, a meter for the strength of a password, asking Have I Been Pwned, rules about
characters, passwords that expire, several profiles such as "strict" and "relaxed".

## Decisions

1. **Second factor in the setup**: offered, may be skipped, *everybody* is ticked. *Or* it cannot be skipped: safer, but somebody without a phone at hand cannot
   look at the product.
2. **Recordings: 180 days.** *Or* 90: less for a thief and for the disk, but below six months. *Or* a year.
3. **Passwords: 15 characters**, as NIST asks. *Or* 12, as for the password of a backup: easier to type, and below that rule while there is no second factor.
4. **Common passwords are refused on servers that exist too.** *Or* only on new ones, with one more setting.
5. **The backup of the upgrade is encrypted** with a password that the script shows. *Or* it stays as it is and the script only reminds: one thing less to copy,
   and a file with the whole database that anybody who gets it can read.
6. **Output of bulk tasks: 180 days** as well. *Or* for ever, as today.

## Size

Estimated from the code that is there, with tests and texts: server 700 lines, web UI 600, `upgrade.sh` 150, guides in two languages 200. No new dependency.
