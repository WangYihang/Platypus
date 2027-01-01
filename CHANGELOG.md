# Changelog

Notable, breaking, or operator-facing changes.  Grouped by sprint
phase tag (e.g. M0, I3a) so commits are easy to locate.

## Unreleased

### Added (v2.15.0)

- (web, server) **[Usage statistics, only after a yes](docs/usage-statistics.md)** (#578, #580): one message of eight fields a week about the server itself, without anything that tells it from another. A new server asks in its setup, where closing the page is a *no*; a server that exists shows one notice under *Admin → Server status*. **No release has an address to send to yet**, so the question, the notice and the switch are not there, and nothing is sent. The same goes for servers you build yourself.
- (server) `--usage-statistics=off` (`PLATYPUS_USAGE_STATISTICS`) and `DO_NOT_TRACK=1` switch them off for good.
- (API) `GET` and `PUT /api/v1/admin/usage-statistics`, for administrators in a session and not for tokens.
- (website) The receiver (#579, [`website/receiver`](website/receiver/README.md)), which adds a message to the totals of its week and does not keep it. The page with the totals and the privacy notice comes with the first release that has an address.

## v2.14.0

### Upgrading (v2.14.0)

- [The guide](docs/upgrading.md#from-v2130-to-v2140) has the steps. **Your settings stay as they are**: the stricter defaults are for new servers.
- **Common passwords are refused on every server**, for passwords that are set from now on. A script that sets one gets 400 `invalid_argument` with the reason.
- **A new server needs a first password of 12 characters or more.** With a shorter or a common one in `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD` its first start stops and says so. Servers that have an administrator do not read it.
- One migration, 000167, writes the shortest password of 8 characters into the settings of a server that has a project or a host. It takes no time.

### Added (v2.14.0)

- (web) **[The setup of a new server offers a second factor](docs/hardening.md#a-second-factor)** (#708), a passkey or an app, and to require one of everybody, which is ticked. It is required only after your own one has worked. *Not now* requires nothing of anybody.
- (web, server) **[*Admin → Protections*](docs/hardening.md#the-page-protections)** (#708) lists which of six protections are off, and leads to where each is changed.
- (web, server) The setting *Shortest password*, `auth.min_password_length`, from 8 to 64 characters (#708).
- (web, server) **[A refresh waits when the server is busy](docs/hosts.md#tasks)** (#703), in place of being refused: *Collect now* and the check of installed files become a task that starts by itself, also after a restart. The host and the list of tasks say so, and it can be cancelled. Whoever has the fewest collections going on is next.
- (web, server) Before a shorter time for recordings is saved, the setting says how many it deletes (#708).

### Changed (v2.14.0)

- (web, server) **New passwords need 12 characters on new servers**, and are not one of the most used ones, the user name or a character repeated on any server (#708). The list is built in; no website is asked. Passwords that you have go on working.
- (web) The *Recordings* page always says how long recordings are kept, and that they can contain typed passwords (#708). They are still kept for ever unless you set a time.
- (server) `scripts/upgrade.sh` ends with where its backup lies, that it holds the whole database without encryption, and the command that deletes it. It also names backups of earlier upgrades in the same folder (#708).
- (server) The 500 places for readings and for actions on services and containers are now for the whole server process. Before, the REST API, AI clients and actions each had 500 of their own. Readings take at most 400 of them, so a service can be restarted however many hosts are read (#703).
- (server) The install commands and scripts give the token to the agent in its environment. It is no longer an argument of a process. Install commands handed out before, and older agents, keep working.
- (agent) An agent that starts itself again before its host is enrolled, as after `platypus-agent look-only on`, keeps the install token or the join key that it was given in the environment, and goes on enrolling. Before, it ended.

### Fixed (v2.14.0)

- (server) `POST .../env/refresh` and `POST .../command-history/refresh` answer 202, as the other collections do, when it takes longer than two seconds. Since v2.9.0 they answered 500, though the result was stored (#703).
- (agent) An agent that is stopped at the moment it starts itself again, as right after `platypus-agent look-only on`, ends. Before, it could go on, and systemd ended it after 90 seconds.

### API and SDK (v2.14.0)

- A refresh of an inventory on a busy server answers 202, as one that takes long, in place of 503 (#703). `reading` and `GET .../inventory/status` then have [`waiting_task_id`](docs/api.md#work-on-one-host). An AI client gets 409 with the reason after about two seconds, where it got 503 after ten.
- `GET /api/v1/auth/info` has `min_password_length`. Without it, as with an older server, it is 8.
- [A guide to a client in Java, C#, Rust, PHP or Ruby](docs/other-languages.md), generated from the API description in a few minutes, with an [Ansible inventory](docs/other-languages.md#ansible-inventory) of the hosts and tags of a project (#632).
- Client generators accept `docs/swagger.json` as it is. Its types have short names, `HostResponse` in place of `internal_api.hostResponse`, and its integers the format `int64`. The SDKs do not change. A client that you have generated yourself gets the new names when you generate it again (#632).
- New are `GET /api/v1/admin/protections` and `GET /api/v1/admin/old-recordings?days=`, both for `admin:settings`.

## v2.13.0 (2027-01-01)

### Upgrading (v2.13.0)

- This version follows v2.11.0. [The guide](docs/upgrading.md#from-v2110-to-v2130) has the steps, and how to go back.
- **To go back, you need the backup from before the upgrade, made with the recordings.** v2.11.0 cannot play recordings of terminals that this version has packed. Upgrade all replicas soon after each other.
- `scripts/upgrade.sh --with-recordings` makes such a backup. Without it the script now says that the recordings are not in the backup.
- **A script that signs in with a password and then makes an access token** gets 403 `confirmation_required`. It has to send the `confirmation` of the sign-in, or that of `POST /account/confirm`. Existing tokens, programs that use them and older versions of `platypus-cli` go on working.
- **A script that signs in with a password and then gives somebody access** (a user, an invitation, a password, a member, a wider role) gets the same 403 and needs the same header. Scripts with an access token do not change.
- **System plugins signed with a key of your own** (`--system-plugins-custom-key`) need agents built with the same key. Other agents now refuse them with `reserved_id_untrusted_signer`. Nothing changes for the plugins that come with the server.
- **Summaries of recordings**: if you have set `--llm-model` to `gpt-4o-mini` yourself, change it before 14 January 2027, when OpenAI turns this model off. With the default you need do nothing.
- On the page, a new password now revokes your access tokens and links unless you tick *Keep these tokens and links*. The API keeps them, as before, unless `revoke_tokens` is `true`.
- Install commands now check the certificate of the server. Those handed out before keep working.
- Four migrations, 000163 to 000166, add columns and three empty tables, and take no time. The last one clears the boot time of Linux hosts, which was wrong; the right one comes when a host connects.
- Upgrade the agents too: only new ones can be set to look only.

### Added (v2.13.0)

- (web, server) **[Sign in with a passkey](docs/passkeys.md)** (#699): a fingerprint, your face or the PIN of the device in place of the password and the code. It needs a domain name and a certificate that browsers trust. A passkey counts as a second factor where one is required, and confirms who you are where the password is asked for again.
- (web, server, agent) **[Look-only hosts](docs/look-only.md)** (#710): the agent of such a host shows what is there and refuses terminals, commands and changes, whoever asks. It is turned on beside the install command, or on the host with `platypus-agent look-only on`, and turned off only on the host. The host has a mark in the list and on its page. What the agent would refuse is not offered, and tasks, scripts and log searches on several hosts leave these hosts out and say how many. On Windows such a host shows only its system information and usage for now.
- (web, server) **[A new access token asks who you are](docs/hardening.md#a-second-factor)** (#706), with a passkey, or the password and the code: also a new secret, more rights for a token, and the code for `platypus-cli login` and its terminals. So a stolen session is not enough to make a token that works on without it. The page asks once in 5 minutes, and not right after signing in.
- (web, server) **[Giving somebody else access asks who you are too](docs/permissions.md#what-asks-who-you-are)** (#706): a new user or member, an invitation, a password for somebody else or a link for one, more rights, and removing a second factor or passkeys. One answer is enough for several people in a row; about an administrator the page still asks each time.
- (web, server) **[Channels of the server tell of accounts and rights](docs/alerts.md#accounts-and-rights)** (#707): a new administrator, a second factor or passkeys removed by somebody else, an access token with wide rights, an administrator who signs in from a new network, and many failed sign-ins. They are on in new channels. An upgrade turns nothing on; the page asks once.
- (web, server) **[Fix a known vulnerability from its page](docs/inventory/software.md#fix-a-vulnerability)** (#700): *Fix…* checks and then updates its package on the hosts that have a repair, and says where the vulnerability is gone, what needs a restart, and which hosts cannot be updated, with the reason.
- (cli, server) **[Come back to a terminal from the command line](docs/command-line.md#leave-a-terminal-and-come-back)** (#701): `platypus-cli terminal list`, `attach` and `end` for your open terminals, also those of the web UI, and `terminal HOST --keep` for a shell that goes on without the command line.
- (web, server) *Remove passkeys* under *Admin → Users*, and `platypus-server user remove-passkeys NAME`, for somebody who lost a device. When an administrator resets a password, the passkeys of the user can go with it, also with `platypus-server user set-password NAME --remove-passkeys` and `remove_passkeys` in the API.
- (web) *Admin → Activity* shows the activity log of the server: sign-ins, accounts, rights and settings.
- (web) *Account → Command line* lists where `platypus-cli` is signed in for terminals, and ends it.
- (server) The activity log has `confirmed_with` for a new token, a new secret, more rights, a sign-in for terminals, a backup and a change to an administrator.
- (agent) `platypus-agent look-only on` and `off` restart the running agent, and say so if nothing was restarted. An installation that asks for look only stops if it cannot be set, or if the agent is too old to know it. The agent of such a Linux host writes its job for the start after a reboot itself.

### Changed (v2.13.0)

- (web, server) **[The install command checks the server](docs/agent-link.md#when-the-certificate-is-not-checked)** (#709). It carries the CA of the server if it has one of its own, and always checks the name, so a host that reaches the wrong server downloads and runs nothing. A certificate that is renewed under the same CA keeps working. On most systems a certificate for the right name from a public authority is accepted too; Windows PowerShell 5.1 trusts only the CA in the command. The downloaded script runs only once it has arrived whole. *Skip TLS verification* starts off and is folded away: it is for a certificate that has expired or is for another name, and for a proxy whose CA the server cannot get.
- (server) **[Recordings of terminals are packed](docs/object-storage.md#packed-recordings)** (#702), on the disk and in S3, about 5 to 9 times smaller. Old ones are packed over time. Playing and both downloads give the same as before; the size on the *Recordings* page is that of the packed file.
- (web, server) Turning off or deleting a channel that tells of accounts and rights, taking one of these events away or changing its address asks who you are, and an access token cannot do it. A last message goes to where the channel sent until now. After five such changes of a channel in an hour, more are refused; deleting it always works.
- (server) Summaries of recordings use `gpt-6-luna` by default, as OpenAI turns `gpt-4o-mini` off on 14 January 2027. Requests with other models are the same as before. Thanks to @TimurRakhmatullin86 (#712).
- (web) Whoever has a passkey for this address is asked for it first, wherever the password was asked for again. The password is one click away.
- (web) *Change password* lists the access tokens that go with the old password, with their last use.
- (server) [The test message of a channel](docs/alerts.md#channels) (#704) names the channel and who sent it, says what the channel receives, and links to the list of channels. In a JSON webhook, `text` and `url` of a test change with it; the fields stay.
- (server) Tests of the server's mail channels have a limit of their own, 30 mails an hour, and mails about accounts and rights still go out when others have used up `--smtp-hourly-limit`.
- (server) A look-only host is not asked on a schedule for what it refuses. In a host report, and in the checks of backups, it says so in place of an error.
- (server, web) The result of a script lists the look-only hosts on which it did not run, and the activity counts them on their own. Data that such a host no longer provides stays, and the pages and reports that show it say that it is no longer updated.
- (server) The names of new access tokens and codes cannot have line breaks, control characters or characters that change the direction of the text.
- (cli) `logout` asks first if terminals end with it. `--yes` answers.

### Fixed (v2.13.0)

- (server) The server checks more of what it sends to plugins itself, whatever the age of the plugin on a host. Upgrade soon if roles or tokens of your own hold `rpc:invoke` without `hosts:exec`.
- (server) The check of all updates on hosts with dnf shows the packages that are replaced (#700).
- (server) The time a Linux host started is kept up to date. It stayed the one of the enrollment, so an alert never said that such a host was restarted.
- (server) A server that stops waits for the recording of a desktop that is just closing.
- (web) The dialog of a channel fits a narrow screen again.

### API and SDK (v2.13.0)

- (api) `POST /account/confirm` takes `account_password` and `code`, or `passkey`, and answers with `confirmation`. `for` says what it is for, for the activity log. In a session, the calls that make or widen a token or give somebody access take it in the header `X-Platypus-Confirmation`. Signing in answers with `confirmation` too.
- (api) A 403 `confirmation_required` has `confirm_at` when this header is wanted; without it the password goes in the body, as before.
- (api) `GET`, `POST /account/passkeys` and the routes below it, `POST /auth/passkey/options`, `POST /auth/passkey` and `POST /users/{id}/passkeys/remove`. The own ones need a sign-in, not an access token.
- (api) `passkey` in place of `account_password` and `code`; `passkeys` of a user and of `/auth/info?address=`; `passkey_hosts` when signing in with the password needs a passkey.
- (api) `look_only` of a host, and of `GET …/script_hosts`: how many hosts a script leaves out for this. In the results of tasks, plugin installs and log searches, `host_look_only` is the code of a host that was left out for this or whose agent refused.
- (api) `GET /activities?id=` finds one entry. `POST /admin/alert_channels/account_events` turns the messages about accounts and rights on or off in all channels of the server. JSON messages have `account`, and their channels take the setting `addresses`.
- (api) `GET /account/access` without a project says whether you may read the activity log of the server.
- (api) `POST …/package_updates/check` takes `vulnerability` and `packages`; the hosts of the task have `packages.fix`. The hosts of a vulnerability have `waits` (`host` or `services`) and `services`, the vulnerability `waiting`. The filter `state` of the hosts of a task takes several codes: `failed:held|blocked`, `failed:!held`.
- (api) `POST /account/terminal-codes` and `POST /auth/terminal-codes/exchange` make the sign-in of `platypus-cli` for terminals, which opens terminals and nothing else. `GET /terminals` has the name of the host, the title of the window, and whether this sign-in had it last.
- (api) `download_url` of a recording answers 404 to a client whose `Accept-Encoding` has no `zstd`, once the recording is packed. `cast_with_input` works for all.
- (sdk) Go: `Keep` and `AttachTerminal`.

## v2.11.0 (2026-12-29)

### Upgrading (v2.11.0)

- Migration 000162 adds five columns to a small table and takes no time. Several replicas can be upgraded one after another.
- Terminals that are open end with the upgrade, as before. Those opened afterwards go on without the browser.
- Closing the browser no longer ends a shell, only the x, `exit`, signing out and 24 hours without a device do. A user can have 16 terminals open, before 8 on each page.
- Upgrade the agents too: only new ones send how full a disk is as `df` counts it, and start the login shell for `ssh` when cron started them.

### Added (v2.11.0)

- (web, server) **[A terminal goes on when the browser goes away](docs/terminal.md#how-long-a-terminal-stays-open)** (#695). After a lost connection, a reload or a closed page it comes back with the screen as it is then, also on another device.
- (web) **[Keys for terminals on a phone](docs/terminal.md#on-a-phone)** (#696): Esc, Tab, Ctrl, Shift, Alt, the arrows and *Paste* under the terminal.
- (web) **Text is not lost without a question** (#697): files, forms, notes, comments and dialogs ask before they close with something typed.
- (web) *Select text* over a terminal, to copy from it by touch (#698).
- (web) On a phone an open file fills the screen, with *Save* always in view (#697).
- (web) [A remote desktop](docs/remote-desktop.md) connects again by itself after a lost connection (#698). A desktop with a password asks for it again.
- (api) `GET /terminals`, `GET /projects/{pid}/terminals/{id}/ws` and `DELETE /projects/{pid}/terminals/{id}` for the terminals that go on. They need a sign-in, not an access token.
- (api) `used_percent` of each file system in the disk space of a host.

### Changed (v2.11.0)

- (web) The text of a log search is no longer in the address of the page. A reload keeps it, but a copied link no longer has it.
- (server) A program that prints without end while no browser has its terminal is slowed down to 1 MB/s after 256 MB, and to 64 KB/s after 4 GB.
- (web) Two or more terminals on a phone have a row of their own for their tabs.

### Fixed (v2.11.0)

- (web) **A text file that was opened a second time was shown empty, and saving it overwrote the file on the host** with only what had been typed since. Older versions have this: before you edit a file again there, reload the page.
- (web) A saved file that was opened again within 30 seconds showed the text from before, and saving that undid the change. What was typed while a save ran counted as saved.
- (web) On an iPhone, *Delete* in the menu of a long press deleted the file that was ticked, not the one that was pressed.
- (web) On a phone the details of an alert closed on a tap into the field for a comment.
- (web, agent) The pages of a host show how full a disk is as `df` does. They left out the space kept for root, so the number can be higher now.
- (agent) `ssh` to a host opens the login shell of the user also when cron started the agent.
- (agent) Two installs of the same plugin at the same time could leave it without its files. With `sys-process`, every terminal of the host then closed at once.
- (web) A log search that breaks off says so, and can be repeated.
- (web) On a phone the keyboard no longer changes the first letter of a command, nor capitalises or corrects what one types in a field of one line, and pulling down over a terminal does not reload the page.
- (cli) The install script says how to install `platypus-cli` without root.
- (web) What has just happened no longer reads *in 40s* when the clock of the browser is behind.
- (web) The permissions of a plugin explain the patterns in paths.
- (web) An invitation compares the two passwords only when a field is left.
- (server) An event in the first moment of a new browser connection was lost.
- (server) An entry of the plugin index without tags or capabilities was stored as null.

## v2.10.0 (2026-12-29)

### Upgrading (v2.10.0)

- The plugin directory is off after the upgrade, and a server that leaves it off sends the website no request. An index set with `PLATYPUS_PLUGIN_INDEX` stays in use.
- Migration 000160 adds a column and takes no time. Migration 000161 adds a column and an index, about a second for a million login events. After it the server [sums old failed logins](docs/inventory/access.md#sums-of-old-failed-logins)
  in small steps, up to 20 million rows an hour. The rows of single failed logins older than a month are gone then: export them first if you need them.
- **Numbers of failed logins may be lower than before.** sshd and PAM write several lines for one attempt, and the timeline and *Logins* counted them all. Now they count attempts, as the alerts do. Alerts
  no longer count a name without an account twice when a password follows.
- They may also be higher on hosts that take only keys: a name without an account counts as a failed login, also where the host has no `btmp`, and so does a connection that ends before the login. An alert for many failed logins can rise there for the first time.

### Added (v2.10.0)

- (plugins, ui) **The official plugin directory is open** (#552): plugins by other people, each version looked at by a person and the list signed by Platypus. A server admin
  turns it on with **Use the official directory** on the *Marketplace* page (`plugins.official_index`). The server then asks platypus.overflow.host for the list once a day and downloads the
  plugins that are installed; the website sees the server's address, the time and the plugin. See [the guide](docs/plugins/USERS.md#the-official-directory).
- (plugins, ui) A plugin by other people can bring its name and description in Chinese: the *Marketplace* page and the website show them. New field `translations` of the
  plugins in `GET /api/v1/marketplace/plugins` and in the plugin index.
- (plugins) Anyone can submit a plugin, by pull request: [how](docs/plugins/PUBLISHING.md). `scripts/task plugins:check -- <number>` checks one on the maintainer's computer.
- (cli) **[Install a plugin by its name](docs/command-line.md#install-a-plugin)** on one host or many: `platypus-cli plugin install NAME --host HOST` or `--tag KEY=VALUE`. It lists every command, path and
  address that the plugin asks for, and installs it only after `y`; `--yes` is for scripts. It takes the plugins of the marketplace, and those that come with the server but are not on every host.
  `platypus-cli plugin search [WORD]` lists them. A plugin that you built is installed from its files as before, now also with `--host NAME` instead of `--agent ID`.
  A host that runs a version which the index has withdrawn keeps it: the command says so, gives the command to replace it, and ends with exit code 5.
- (api) `POST …/agents/bulk/install_plugin` takes the source `system` for a plugin that comes with the server, and `dry_run`, which says what would become of each host and sends nothing.
  `GET /marketplace/plugins/{id}/versions/{version}` also reads a plugin that comes with the server, and has `os_targets` and `arch_targets`. `GET /marketplace/status` is in the SDKs.

### Changed (v2.10.0)

- (plugins) Only the plugins that come with Platypus can serve the streams of a host, such as terminals and files. Other plugins serve `STREAM_TYPE_PLUGIN_STREAM`; one that names
  another type is refused, and one that is installed already is not loaded.
- (plugins, ui) When the official directory cannot be reached or has no list yet, the *Marketplace* page says so without an error, and the server tries again every hour. New value `not_published`
  of `status.last_status` in `GET /api/v1/marketplace/status`.
- (cli) `--version` is only for `platypus-cli` itself. After a command it is an error, except after `plugin install`, where it chooses the version of the plugin.
- (server) A security scan also reads the SSH settings, what starts by itself and the network settings again, if problems on the Security page come from them. It takes under a second longer.
- (server, web) **Failed logins older than a month are kept as sums**: one row per hour, address, user and kind, with the number of attempts and the times of the first and the last (#684). Before, a public host added a row for each, for ever. Logins that worked stay one by one. The page, `sum_from_us` in the API and `sum_from` in
  exports say when a row is a sum.

### Fixed (v2.10.0)

- (cli) `platypus-cli plugin new` makes a plugin with a method `report`, which has a page in the web UI, and its hints show how to call each host function. They named functions that do not exist.
- (web) A member whose tags match no host is told so, and no longer to install an agent.
- (server) With several servers, a host whose agent has just gone is offline in a task, no longer a technical error.
- (web) *Run all again* on the Security page left a problem that had been solved until the next collection.
- (server) The task of a scan named fewer problems than the page of the host.
- (web) In Chinese, titles of changes, descriptions of roles, the evidence of the SSH audit and reasons of transfers were in English.
- (server) Two servers can start at once on an empty PostgreSQL database.
- (server) What a client no longer waits for is not logged as an error.
- (web) Search boxes have room for their placeholder. The retry of a deletion says how many items are left. The topology no longer calls a slow connection a change.
- (web) In Chinese, the plugins that come with the server have their name and a short description in Chinese also when a host is added.

## v2.9.0 (2026-12-28)

### Upgrading (v2.9.0)

- **Not a rolling upgrade from v2.8.0**: migration 000157 is a contract migration. With several replicas, stop those of v2.8.0 first. To go back, restore the
  backup. See [the guide](docs/upgrading.md#from-v280-to-v290).
- Migrations 000156 to 000159. With a year of data 000158 takes up to about a minute: see [how long it takes](docs/upgrading.md#migrations-that-take-long). 000157 drops the table of the
  agent upgrades from before v2.2.0, which nothing has written since.
- **A security scan that was started on the page of a host is broken off by the upgrade**, and hosts on which a command runs at that moment end as unknown. See
  [what becomes of running work](docs/upgrading.md#work-that-runs-during-the-upgrade).
- PostgreSQL gets the extension `pg_trgm`, which comes with it. If the user of the server may not create it, all works, but the search in the
  command history stays slow, and the log says at each start what to run: `database.search_index_missing`.
- Upgrade the agents after the server, in one task: it begins with the hosts farthest from the server.

### Removed or changed in the API (v2.9.0)

These calls no longer wait for their end, or answer in another way. [The guide](docs/api.md#programs-from-before-v290) has them in one table, and what to ask afterwards. The [SDKs](docs/sdk.md#from-v280-to-v290) have the new types.

- **`POST …/hosts/{hid}/security-scan` and `…/config-audit`** answer 202 with a resumable job, no longer 200 with the result: read that with `GET` when the job is `done`. While one runs on the host
  the answer is 409 `already_running` with `active_job_id`. Both need an agent with the feature `plugin_continuation`. The activity is written at the start, with `job_id`.
- **`POST …/hosts/{hid}/reports`** answers 202 with a task of kind `host_report`, no longer 201 with the report. The report has the id of the task, which the caller may choose with `id`.
- **`POST …/refresh` of each inventory and `…/package-audit/check-files`** answer 200 with the result as before, or 202 with `reading` when it takes longer than two seconds. `POST …/inventory/compare/read`
  answers with `reading` for a host that is not done. Over MCP the tools wait for the result.
- **A second action on the same container or service** is refused with 409 while the first one runs.
- **An installation of a plugin whose end is not known** answers 200 with `status` `in_progress`, no longer 202.
- New `POST …/agents/{agent_id}/fs/delete` and `…/fs/trash` take up to 1,000 `paths` and answer 202 with a task of kind `file_delete` or `file_trash`, whose host has `removed`.
- `POST …/agents/{id}/plugins`, `…/install_marketplace`, `…/install_system` and `…/plugins/{plugin}/upgrade` take `async`: what the host or the approval does not allow is refused, else the answer is 202 with the task.
- `GET …/inventory/status` has `reading_since_unix` for each kind, `reads` for what only a person starts, and `actions` for what is being done to containers and services.
- Tasks have the new kinds `security_scan`, `config_audit`, `inventory_read`, `service_action` and `container_action`, and `can_cancel`, `can_retry` and, for a single host, `hostname` and `percent`, with `items` for a deletion. The host of a scan has
  `job`, with what was `found` by severity, and the task of a scan has the id of its job. `GET …/bulk_tasks` takes `host_id`.
- `GET /topology/history` has `better`: the latency before and after a change for a better way, or the connections that the hosts carry.

### Added (v2.9.0)

- (web, server) **What takes long is a [task](docs/hosts.md#tasks) of the server**, no longer only work on many hosts. It goes on when you leave the page or close the browser. The status bar shows it, and
  *Activity → Tasks* lists it with the name of the host and how far it is. So one that fails after you left the page is found again. These are tasks now:
  - **Security scans and config audits**, from their start. They also go on when the host was offline and after a restart of the server.
  - **[Deleting many files](docs/transfers.md#deleting-many-files)**, or moving them to the trash. The page sent one request for each item: whoever left it, or met one that could not be deleted, left the rest where it was. Now the
    server goes through all of them and says which stayed and why.
  - **A [host report](docs/host-report.md#while-it-is-made).** *Reports* shows it as being made, then the report, or why there is none and a button to try again. Before, the button waited: up to 17 s, measured on a slow server with many
    failed logins, and for ever if a bad connection lost the answer. Several reports wait for each other and no longer fail with `503`. The activity log has the new `host.report.request`.
  - **Upgrading the agent of one host, and installing, updating or rolling back a plugin on it.** You approve the permissions of a plugin first, as before. A host that already gets the same version gets no second task.
  - **Readings and actions**: *Collect now*, the check of installed files, and start, stop and restart of containers and services, once they take longer than two seconds or nobody waits for them.
- (web, server) **Stop and retry tasks.** A scan or a deletion can be stopped: it ends at its next step and says how far it got. The retry of a deletion goes on exactly where it stopped, also after a restart of the server.
  After a crash of the server there is no retry: the task says how many files were deleted at least, and has a link to the folder. A deletion is retried only once, and goes on from the newer task: `retried_as`. After a restart of the server an audit goes on, a security scan begins again, and the end of an action is unknown.
- (web) **Select many files in *Files***: all of the page, also with Ctrl+A, and a range with Shift. See the [keys](docs/keyboard.md#in-the-files-of-a-host).
- (web) The task of a finished scan or audit says how many problems it found, by severity.
- (deploy) **PostgreSQL beside the server with Docker Compose**: one line in `.env` and one secret file. Its settings follow from its memory, 2 GB unless you
  say otherwise. The guide has the move from SQLite, backups and new major versions: [PostgreSQL](docs/deploy-compose.md#postgresql). The guide to the
  [database](docs/database.md#settings-of-postgresql) has the same settings for a PostgreSQL of your own.
- (web) **The topology shows why it changes.** The connection that failed is red with a cross before any host moves; then the hosts go one after another to
  their new places, and the others stay where they are. A line below the picture says what happened last, why, and where the hosts went, and the
  details of a host say why it is connected as it is. On a phone all of that line can be read, and the hosts that carry others are always there while they are in trouble.
- (web, server, agent) **The topology has a latency at its lines**: at the slow line itself, no longer at all behind it. Its colour goes from green over yellow and orange
  to red at 400 ms, and glides when the latency changes. The width of a line, now in four steps, is what goes over it, also for the hosts behind it. There is a legend, and
  the way of the host below the pointer is shown with the others dim. A host that leaves a slow way
  first shows how slow it was, and the reason of a change for a better way has the latency before and after, or the connections that the hosts carry. Agents
  send this from this version on. Migration 000159 adds four columns.

### Changed (v2.9.0)

- (web) **What was a bulk task or a background job is a task everywhere**, also in alert messages. *Activity → Tasks* is now open to everybody with `hosts:read`, for the reports. Who may see only the hosts with
  certain tags sees only the tasks of those.
- (web) **A dialog no longer holds the page while the server works.** After about 2 seconds it offers *Continue in the background*: the dialog closes, the
  page can be used, and a message says how it ended. Dialogs whose answer is shown only once, such as a new token, still wait.
- (web, server) **Removing a host, deleting a project and syncing the plugin directory go on when you leave the page.** What is still on a removed
  host, and the command that deletes it, then come as a message that stays until you close it. Who syncs the directory while it is being synced gets the end of that sync.
- (web, server) **Start, stop and restart of a container or service**: the dialog closes at once, and the row says what is being done and since when, also to others. An end that failed stays on the screen until you close it.
- (web) **Messages of an action in the background name what it is done to**, such as “Restart nginx.service”. On a phone they are above the status bar, and the title of a task has two
  lines. The bar of a running task shows how much is done, and no longer looks finished.
- (web, server) *Collect now*, the check of installed files and *Read now* in the comparison of hosts say after 2 seconds since when the host is being read. Who asks for the same meanwhile sees the one that runs.
- (server) A scan, an audit or a deletion stops when who started it loses the permission or may no longer reach the host, a scan also when the access token that started it is revoked. At most 500 readings and actions go on at a time;
  a server that stops waits for them as for other work.
- (web) A scan or an audit on an agent that is too old to run it in the background says so, with the button to upgrade the agent.
- (server) The latency of a host is the median of the last three measurements, not the lowest of five: a line that got slower shows after 20 to 40 s, before 100. The topology is
  read again every 20 s, with more than 200 hosts every minute as before.
- (server) Scheduled collections no longer all start in the same second of a minute, but one after another over half of it. Many VMs on one machine worked at the same moment, and
  could lose their connection for some seconds.
- (server) A sign-in answers when its session is stored. The time of the last sign-in and, with `--cluster`, the end of the count of wrong passwords are stored
  right after the answer, so it waits less while another server writes. A server that stops stores them first. A wrong password is still counted before the answer.
- (server) `platypus_inventory_stored_rows` and `_bytes` of large tables are estimates with PostgreSQL. New metric `platypus_db_writers_waiting`, and the metrics `go_sql_*` count the connection for writing as
  `db_name="platypus_writer"`.
- (ui, docs) The Chinese texts of the web UI, the messages, the reports and the guides are in one formal style, with one word for each thing: an alert that ended is
  已结束, no longer 已恢复. Some headings of the Chinese guides changed, and the links to them with them.
- The new logo is also the icon of the desktop app, and in the PDF reports and the mails. The drawings are in [docs/brand](docs/brand/README.md).

### Faster (v2.9.0)

- (server) **Thousands of new hosts are ready about three times sooner.** With PostgreSQL, hosts that got their plugins and hosts that reported their inventories
  waited for each other. When 5,000 hosts enrol within 5 minutes, each has a terminal, commands and files within 4 seconds, all have
  all plugins after 5 and a half minutes, and all inventories are there within an hour. An inventory is no longer thrown away because the database was busy.
- (server) **After a restart with thousands of hosts, people wait much less.** The hosts that connect no longer take all connections to the database. With 5,000 hosts
  on PostgreSQL all are online after 12 s in place of 29 s, and the host list opens within 3 s in place of 17 s. Every read of a host
  read the open links of all hosts as well; migration 000156 adds an index for it.
- (server) **Signing in, commands and tags no longer wait behind the inventories** of thousands of hosts. While 5,000 hosts enrolled within 5 minutes on
  PostgreSQL a tag took up to 7 s, now under 0.5 s, and a command on 500 hosts up to 17 s, now 3 s.
- (server) **With PostgreSQL, pages stay fast while writes wait for each other.** Waiting writes took all connections to the database, for example when many hosts
  connected while another server was writing, and pages had to wait too. One of the 30 connections is now for transactions that write; the
  limit, `--database-max-connections`, is still the sum. The
  log has `database.write_waited` when a server waited 2 seconds or longer for another. The guide to the [database](docs/database.md#postgresql) says what to set for PgBouncer and
  for a database that allows few connections.
- (server) **Faster with much data.** With PostgreSQL the search in the command history finds a rare text in milliseconds, in the history of 5,000 hosts
  after 3.6 s before; the index for it makes the first inventories of new hosts 3% slower. Two other indexes of the history are 21 MB, not 325, with 1,000 hosts. A search until a time, and the activities of one
  target, no longer read all that is newer. The hourly clean-up no longer holds up writes while it looks for unused file contents.
- (server) `platypus-server db migrate-to-postgres` takes less than half the time: 28 s for 1 GB, before 68.
- (server, agent) **A new host needs about a third of the traffic for its plugins.** The server sends them compressed, once an agent has this version or a later one.
- (agents) An upgrade of all hosts takes less of the server's CPU: it compresses the new agent once, not for every host.
- (web) The topology of 5,000 hosts opens with a longest pause of 0.24 to 0.28 s, in v2.8.0 of 0.69 to 0.74 s. Tables with thousands of rows also sort faster.
- (server) The topology and the list of agents to upgrade are sent compressed: 0.9 MB in place of 4.8 with 5,000 hosts, which an open page asks for
  again while hosts change.
- (docs) [SQLite or PostgreSQL](docs/performance.md#sqlite-or-postgresql): SQLite up to 500 hosts, measured up to 1,000.

### Fixed (v2.9.0)

- (web) **A service action that failed was shown as done.** *Start*, *stop*, *restart*, *enable* and *disable* of a service say now that they failed, with what the
  system answered, on Linux, macOS and Windows. A service that takes longer than 10 seconds to start or stop is no longer called refused on
  Linux: the server looks at it for up to a minute, until systemd is done. If it is still not, the result is unknown, with the code `still_working`.
- (web) A host that was never scanned for security problems no longer shows zeros, as if nothing had been found.
- (agent, server) A scan or an audit with a result over 1 MiB fails at once and says why, not after five tries. This needs an agent of this version.
- (server) **Upgrading many agents starts with the hosts farthest from the server.** A host that carries others was restarted while they downloaded through it, and they failed with
  `manifest_fetch_failed` or an unknown result. It now waits until those of the same task are done. See [upgrade agents](docs/hosts.md#upgrade-agents).
- (agent) **A host that carried others and came back is used again within minutes**, in networks with hundreds of hosts and after an absence of less than an hour. Before it mostly took 30 to 50: the others did not ask it until
  all had their turn.
- (agent) Hosts behind other hosts settle sooner. Those several hosts away from a gateway knew only minutes later how many it carried, so too many left it
  for another one, and some came back. Now a host asks for the present numbers before it changes to a way that carries fewer. Agents older than this answer as before.
- (web) **The web UI no longer waits for ever.** When the line goes silent, a page says so after 30 seconds, or later where a host has longer for the work, and that a
  change may still have happened. Nothing is sent a second time by itself. The status bar shows after about 10 seconds that the server does not answer. Uploads and downloads have no limit.
- (web, server) A security scan or config audit whose page was closed was thrown away, *Collect now* was broken off, and two clicks ran two at once.
- (server) A job on a host checks before each step whether who started it may still do that.
- (web) A click on "Load more" no longer jumps to the end of the list, past the new rows.
- (server) A download whose browser or client went away says so in the list of transfers, and no longer "i/o deadline reached".
- (server) With PostgreSQL, one NUL character in a host's shell history kept all of that history from being stored, and `db migrate-to-postgres` failed on one in
  SQLite. In any text NUL and broken UTF-8 now become `�`, with both databases. An error of the move names the table and the row.

## v2.8.0 (2026-12-27)

This release follows v2.2.0. The versions 2.3 to 2.7 were not released: what was made for them is here.

### Upgrading (v2.8.0)

- **Not a rolling upgrade**: migrations 000142 and 000144 are contract migrations. With several replicas, stop those of v2.2.0 first. To go back, restore the
  backup. See [the guide](docs/upgrading.md#from-v220-to-v280).
- Migrations 000141 to 000155.

### Added (v2.8.0)

- (hosts) **Several hosts open in tabs, and two of them side by side** (#681). There are no tabs until somebody asks for them: select hosts in
  the list and click *Open*, choose *Open in a tab* in `Ctrl+K`, or *Keep … in a tab* in the menu beside the name of the host. From then on every host
  that is opened gets a tab. A tab keeps its page, its filters and its remote desktop, and shows whether the host is offline and its open alerts.
  *Show side by side* needs a window of 1280 pixels; both hosts show the same page, and charts have the same scale and mark the same moment.
  `Alt+PageUp`, `Alt+PageDown` and `Alt+W` go to other tabs and close one. The tabs belong to one browser window. Only the web UI changed. See [the guide](docs/hosts.md#several-hosts-at-once).
- (hosts) **New hosts join by themselves with a join key** (#680): `platypus-agent join <key>`, or `--join-key-file` in an image. No server address and no
  approval: the new host finds a host of the project in its network and enrolls through it, or uses the server's address if the key has one. A key has an end and
  a number of hosts (30 days and 100 if nothing else is chosen; either can be without limit), and optionally networks and tags; it is made, listed and revoked under *Hosts → Enrollment → Join keys*, and shown once. Off by default, a switch for each
  project. Routes `/projects/{pid}/join_policy` and `/projects/{pid}/join-keys`. See [the guide](docs/join-key.md). Migration 000151.
- (hosts) **The public address of a host without asking websites first** (#679): it is the address that the agent
  connects from if nothing is between, else what the server tells the agent over STUN, else what `api.ipify.org` or `ident.me`
  say, for IPv4 and IPv6 separately. *Info* shows how each address was found, and all of them when they differ.
  An admin can turn the websites off and add STUN servers (*Admin → Server settings → Public address of hosts*). Open the port
  of the server, 9443, **for UDP too**: add `"9443:9443/udp"` to `ports` of your Compose file, or set `service.stun` in the
  Helm chart. Without it hosts keep working as before. `--stun-listen` (`PLATYPUS_STUN_LISTEN`) chooses another
  address or `off`. API: `public_addresses` of a host. See [the guide](docs/hosts.md#the-public-address). Migration 000148.
- (hosts) **How the network changed** (#678): under *Hosts → Topology* a bar shows when hosts went offline, came
  back or took another way. Drag it to see the network at that time, play it, or read the changes in words, with their
  reason. In the topology of now, a host that takes another way moves there and is lit for a moment, and an offline host stays
  behind the one it was last connected through. The past is kept as long as closed sessions (`sessions.retention_days`). Through whom hosts were connected is
  known from the upgrade of the server on, and why they changed from that of their agents on. After a stop of the
  server the topology, the host list and the overview say *Reconnecting* and not offline, until a minute after the first host is back. See
  [the guide](docs/hosts.md#the-network-in-the-past). API: `GET /projects/{pid}/topology/history`; hosts have `waiting`, and `hosts/summary` counts them there and no longer in `offline`. Migration 000147.
- (hosts, alerts) **When a disk will be full** (#670): *Usage* and *Disk space* of a host say it for a disk that has grown
  steadily for 17 days and will be full within 14. The new built-in rule *Disk filling up* (`disk_filling`) is **on** in all projects: it
  looks once a day and alerts 7 days before (`within_days`, 1 to 14). After the upgrade such disks can alert at once; no channel gets it until you choose one in the rule.
  The weekly summary, its mail and its PDF have the disks and the dates. API: `disk_forecasts` in the usage of a host, `forecast` of a file system in its
  disk space, `disks_filling` and `full_on` in the webhook of the summary. No migration. See [the guide](docs/hosts.md#when-a-disk-will-be-full).
- (hosts) **See how a new host is prepared** (#677): while the server installs the plugins of a
  new host, its page has a bar with the parts that are ready, the current step and the time
  left, the list of hosts says *Preparing*, and the add-host dialog stays open and goes on to
  the host. Terminals and pages that need a missing plugin wait and go on by themselves. A
  plugin that fails is tried twice; then the page says why and has *Retry*. The timeline has
  one entry for each round and one for each failure. The rounds that upgrade plugins after an
  upgrade of the server are shown too. Routes `GET .../hosts/{id}/preparation` and
  `GET .../preparations`; the last 5 rounds of a host are kept. See
  [the guide](docs/hosts.md#a-new-host). Migration 000146.
- (hosts) **The log of a host is in the panel at the bottom** (#677), next to the terminals: how
  its plugins were installed, and what the agent and each plugin wrote. It replaces *Agent and
  plugins* on the page *Logs* and the drawer of a plugin. `GET .../hosts/{id}/logs` also has
  `counts` and `since`.
- (ssh) **Your own SSH tools** (#669): after `platypus-cli ssh setup`, `ssh web-01`, `scp`, `sftp`, `rsync`, `git` and
  VS Code Remote-SSH work with every host of the project, also Windows hosts, as the user that the role names. The host needs no SSH
  server and no open port, and nobody a key: the agent answers the connection. `ssh -L` and `-D` reach the ports of the host itself only,
  also where port forwarding is off for the project; an agent with `--no-forwarding` refuses them, and VS Code does not work there. Needs `hosts:exec`, a new `platypus-cli` and a new agent.
  A shell and a command with a terminal are recorded where terminals are, by the same rules; VS Code, `scp` and
  commands without a terminal are not recorded. The activity log has `ssh.open`, `ssh.close`, `ssh.shell`, `ssh.command`, `ssh.files`
  and `ssh.connect`. **It is on in every project**; *Settings → SSH tools* turns it off and ends open connections. API: `serves_ssh` of a
  host, `GET` and `PUT /api/v1/projects/{pid}/ssh_policy`, and the WebSocket `/api/v1/projects/{pid}/agents/{agent_id}/ssh/ws`.
  See [the guide](docs/ssh-tools.md). Migration 000149.
- (terminal, desktop, files) **Drag files and folders onto a terminal, a remote desktop or *Files*** (#674), or use *Upload files*
  above the first two. They go to the folder of the shell, or to the downloads folder of who is signed in at the desktop, and
  belong to that user; the page shows both before you let go. Where the place is not sure, it asks: another program than a shell, a container, a
  terminal on Windows, macOS. Up to 1,000 files at once. Needs `files:write`; guests of a shared terminal or desktop cannot drop.
  `upload.file` in the activity log has `host_user` and `origin`. API: `POST /api/v1/projects/{pid}/shared/{id}/drop`, and `folder`, `name`,
  `drop_ticket` and `again` in `POST …/fs/uploads`. Upgrade the server, then the agents: with an older agent the page asks for
  the folder. If a typed folder does not exist, the page says so before the upload creates it. Migration 000150. See [the guide](docs/transfers.md#drag-files-in).
- (files) **Copy large files directly between your computer and a host** (#646): `platypus-cli cp` of a single file, both
  ways, connects the two without the server between if that is at least a quarter faster, and goes back to the server when it
  breaks or gets slow. Off by default: turn it on under *Admin → Server settings → Direct copies* and in the settings of the
  project. The server still checks rights and logs each copy. It needs a new `platypus-cli`, a new agent, and
  the server's UDP port, or STUN servers in the settings. `cp --no-direct`, and
  `--no-direct` (`PLATYPUS_AGENT_NO_DIRECT`) of an agent, refuse it. See [the guide](docs/command-line.md#large-files-directly).
  API: `GET`/`PUT .../projects/{pid}/direct_policy`, `POST .../fs/read/direct`, `POST .../fs/uploads/{id}/direct`. Migration 000153.
- (alerts) **A message about a host says what is known of it** (#673): when one or two hosts go offline or come back, the
  message has what is bad (a full disk, lack of memory, failed services, open alerts), what changed, what was done through Platypus
  before, the usage, tags, containers, system and hardware. It names facts, not a cause, and does not wait longer than two seconds for them.
  IP addresses, names of people and the note of a host have a switch each in the channel, off at first. In a webhook the `details` have the same.
  To switch on *Tell when a host goes online or offline* now also needs `hosts:read` and `inventory:read`.
- (alerts) **A time zone for each channel** (#673), for the times in its messages and for the weekly summary, whose own time zone is gone: in the API
  `time_zone` of the channel takes the place of `weekly_summary.time_zone`, which is refused. New channels start with the setting
  `alerts.time_zone`. Migration 000141.
- (alerts) **Channels for all projects** (#673): with `admin:settings`, *Admin → Server channels* adds channels of every kind that are
  told of the hosts and events of all projects, and of alerts from a chosen severity on. A message about several projects names the project
  in each line; in a webhook each alert, host and event has its `project`, in place of the one at the top. Whoever manages the alerts of a project sees
  which of these channels there are, not where they send to. Saving a channel warns when another one of the server sends to the same address.
  Migration 000142.
- (alerts) **A template of one's own in a channel** (#673), for the title and text of messages about one or two hosts that go offline or come back, with a
  preview about an example or a real host. It has fields, `if` and the usual conditions, nothing that loops or calls. Fields on addresses
  and the note need their switch. In the API `host_template`, and `POST .../alert_channels/preview`. Migration 000143.
- (ui) The status bar offers to load the page again when the server was updated since. It asks first if that would close a terminal, stop a transfer or
  lose changes. Until now a page stayed as it was until it needed code that is gone.
- (ui) The status bar shows the version of the server at its right end. For administrators it leads to Admin → Server status. Phones do not show it.
- (ui) **Big screen** (#676): a project in large numbers, which takes turns between the map, the open alerts and the usage. *Big screen* on
  the overview opens it. A display on a wall opens it without a sign-in, with a link from *Settings → Displays* that reads only this. It has no
  addresses, no people and no texts of alerts, and names of hosts only if the link says so. The link ends for good when it is removed, when its maker may no
  longer change the project, or after 90 days without use. The display says when the server does not answer any more. API:
  `/projects/{pid}/display`, `/projects/{pid}/displays` and `/display`, the error `display_ended`. See [the guide](docs/big-screen.md). Migration 000145.
- (ui) **The hosts on the project overview** (#675): the map is of the area where the hosts are, and beside it is each place with its hosts,
  how many are offline and their open alerts, those with a problem first. A click on a place moves the map there and lists its hosts. The first view is
  the flat map, or the topology if all hosts are in one place or more than half of them are connected through others; what is chosen instead stays. With up to
  6 hosts the card is lower. The markers show open alerts and near places apart, and the flat map has names of large cities, on *Hosts → Map* too. API:
  `hosts/places` has `alerts` and `worst_alert` of each place, of the alerts the caller may read, and `through_others`. See
  [the guide](docs/hosts.md#the-project-overview).
- (plugins) **Settings for plugins on a host, with secrets of the project** (#602). *Settings…* in the menu of a plugin, on the page *Plugins* of a host, asks for what its schema describes;
  a setting that the plugin calls secret takes a secret of the project by its name, and never a typed value. The server sends the value to that plugin
  on that host, and the agent keeps it in memory only. Saving needs `plugins:manage`, and `projects:secrets` if a secret is named. A revoked secret is
  taken from the plugins at once, and one created with the same name goes to them. A plugin that gets another publisher or may do more than before
  gets no secrets until somebody saves the settings again. **A plugin with a secret can send it to every address it may reach, and whoever controls the host can read it.**
  Needs a new agent. The activity log has `plugin.settings`. API: `GET` and `PUT /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id}/settings`,
  and `takes_settings` and `settings_need` of a plugin. Migration 000152. See [the guide](docs/plugins/USERS.md#settings-and-secrets) and,
  for authors, [configuration](docs/plugins/CONFIG_AUTHORING.md).
- (server) **Admin → Server status says at a glance whether the server is well** (#682): one sentence, and a row each for the database, the file storage, the
  disks, the backup, the alert channels, the TLS certificate, security updates and, with `--cluster`, the replicas, whose own disks are included. A row that is not well says since when,
  why, and what to do. What the server cannot know, such as whether PostgreSQL is backed up, is *not known*, never good. The status bar of every page has
  one notice, *2 server problems*, in place of the one for the backup; one cause counts once. The reasons why a message to a channel failed are now
  in Chinese too. API: `GET /api/v1/admin/checks`, with `admin:settings`. Migration 000155. See [the guide](docs/observability.md#server-status-in-the-web-ui).
- (server) **The server can get a new address**, for example behind a tunnel whose name changes. The web UI, opened at an address the server does
  not know, asks an administrator whether to use it from now on, and *Hosts* says when all hosts are offline because they know only the old one.
  The install command, run on a host that has an agent of this server, gives it the new address; the host keeps its record and the token is not used.
  The server tells its agents every address in the new setting `server.addresses`, and an agent that cannot reach one tries the next. A host that
  connects through another learns the address from it. An install command for an unknown address adds it, with `admin:settings`. The agents
  need v2.8.0 for this; an older one in the background is replaced by the install command. API: `last_address` of `hosts/filters`. See
  [the guide](docs/agent-link.md#the-server-gets-a-new-address).
- (server) **The server warns before its own disk is full**: below a tenth free (1 to 10 GB), and again below 200 MB. Administrators see it in the
  status bar, and server-wide channels are told with the new event `server.disk_low`, which is on in a new channel. *Server status* and
  `GET /api/v1/admin/storage` show the free space and what takes the space in the data directory: database, recordings, backups and more.
  A recording can be deleted while the disk is full. See [the guide](docs/database.md#when-the-disk-of-the-server-is-full).
- (agent) `platypus-agent join` on a host that already has an agent of the server adds no second host, also when it runs as root or administrator and that agent
  has another data directory, as the Windows service does: the agent takes the address in the key. If its certificate has expired, or its own key has ended, it takes
  the key and joins. The same goes for an install command that names no data directory; an agent of another server is left alone, and the command refused (#680).

### Changed (v2.8.0)

- (hosts) Behind a proxy in `--trusted-proxy`, `egress_ip` of a host is the address of the host as the proxy names it, no longer that of the proxy (#679).
- (hosts) The server installs the plugins in groups: terminal and commands, files, system,
  services, security.
- (hosts) **Install commands check the server's certificate where hosts trust it** (#685). *Skip TLS verification* was on for every server. Now the
  server looks at the certificate at the address in the command when you make one: the switch is on only if the certificate is self-signed, expired or for
  another name, and the page says why. You can still change it. The wizard no longer asks for it in a step of its own, and a preset no longer has it. API:
  `certificate` and `skip_tls_verify` are new in the answer of `POST /projects/{pid}/install-artifacts`, and its `install_command` follows them;
  `skip_tls_verification` of the enrollment presets is gone. See [the guide](docs/agent-link.md#when-the-certificate-is-not-checked).
- (terminal) The line above a terminal or a desktop that says what a colleague does to the host now says how it ended, and
  goes after ten seconds. It stayed before, as if a restart never ended. A new event of `/notify`, `host.act_ended`, tells it.
- (alerts) **Hosts that go offline together are one message**, such as a site that loses its connection; it was one every 30 seconds
  while the server noticed them. The message waits while more hosts are silent, for up to 90 seconds. A host that goes alone is told as
  soon as before. The rule *Host offline* opens the alerts of such hosts in one round too, one or two minutes later.
- (alerts) The built-in rule *High usage*, a disk at 90 % for 15 minutes, is **on in new projects** (#670). Existing projects keep what they have.
- (ui) Platypus has a new logo, in the web UI and on the website.
- (plugins) `plugin_specs` that name a secret are refused in presets and install links (#602): whoever has the link would get the secret. Until now
  such a reference was sent to the agent as text and never replaced.
- (plugins) The log of a plugin, `GET .../plugins/{plugin_id}/logs` and the operation
  `plugin_logs`, needs `hosts:logs` as the log of the host does; `plugins:read` no longer
  gives it. Of the built-in roles, those that had one have the other.
- (activity) While the database is busy or away, the server tries to write a row of the activity log again until it
  succeeds, in order, together with the messages to channels about it. It writes what is waiting before it ends. Up to
  4096 rows wait; then each action waits up to 3 seconds more. A row that is not written after all is named in the
  server's log as `activity.lost`, with the action, the host and the user, and counted in the metric
  `platypus_activity_lost_total`.
- (agent) An agent looks for its public address once it is connected, no longer while it enrolls (#679).
- (api) `GET /api/v1/info` has the numbers of hosts and sessions over all projects (`session_count`, `live_session_count`, `total_session_count`,
  `host_count`, `live_host_count`) only for global administrators. For others the fields are absent, as they were for a token for chosen projects.
  The CLI and the clients do not read them. *Admin → Server status* has no cards for them then.

### Removed (v2.8.0)

Only the Feishu bot of the server and a few old tokens (below) need a step of yours. Hosts stay enrolled and agents of v2.1.0 or later come back by themselves.

- (alerts) **The Feishu bot of the whole server** (#673): `--feishu-webhook` and its file and secret, `--notify-language`, `--notify-title-template` and
  `--notify-body-template` do nothing any more. **If you use it, add a Feishu channel under *Admin → Server channels* after the update; until then nothing is sent to that group.**
  The log and that page name the old settings that are still there. [The guide](docs/notifications.md) has the steps. `--web-url` stays. In the API
  `server_bot` is gone from the list of channels. Migration 000144.
- (plugins) **Plugins whose signature does not cover `plugin.yaml`** do not run any more on an agent of v2.8.0. They could not be installed since
  v2.0.0; only what an agent of v2.0.0-rc.1 had installed went on running. The server sends the plugins that belong to it again by itself, within the
  first minutes after the upgrade of the agent. A plugin of somebody else has to be signed again by its author, and installed again;
  the log of the agent names it.
- (tokens) **Tokens that can do more than they say.** The permissions of a few tokens made before v2.0.0 counted only over MCP: in the REST API they
  could do all that their owner can, and one without permissions could do so everywhere. Now a token can do what it says, on every
  surface; one without permissions reads only what every signed-in user may, and gets no new end. **If you still use such a token, add the
  permissions it needs under *Account → Tokens*; if not, revoke it.** v2.2.0 calls it an older token there. In the API the field `scopes_enforced` of a token and the warning `scopes_bind` are gone.
- (auth) **Signing in with the secret of the first start**, `POST /api/v1/auth/token` (operation `exchange_token`). It worked
  only while the server had no user. The secret still makes the first administrator: `POST /api/v1/auth/bootstrap`, or the page that
  the server names when it starts. A program signs in with an [access token](docs/api.md). Whoever calls the API is now always a user.
- (settings) **The settings *Access token TTL* and *Refresh token TTL*** (`auth.access_token_ttl`, `auth.refresh_token_ttl`) had no
  effect since v2.0.0: a sign-in ends after 24 hours without use, and after 30 days at the latest. A stored value is deleted at the first start, with one
  line in the log of the server.
- (api) **The promise about the API is shorter.** As long as version 2 is young, a minor version may remove parts of it; this
  changelog names each under *Removed*. See [What stays stable](docs/api.md#what-stays-stable).
- (docs) **The guides for v2.0.0 and its release candidates**: the ways from them, backing up v2.0.0 by hand, and agents of v2.0.0-rc.1, with
  the note about these in the upgrade dialogs. From such a version, upgrade to v2.2.0 first, with
  [the guide of that version](https://github.com/WangYihang/Platypus/blob/v2.2.0/docs/upgrading.md).

### Fixed (v2.8.0)

- (hosts) A terminal or transfer ends at once when its user loses the right, no longer within 15 seconds.
- (hosts) *Hardware ID* no longer says that a newer agent is needed when the firmware only gives a value that counts for nothing, such as
  `Default string` or the serial number of a virtual machine. It says that there is none, once the agent has connected again.
- (hosts) An enrolment that the server cannot check at the moment, as its database is too busy, is refused with 503 *the server could not read its key*. It
  said 421 *the install command pins another server's key*, which was wrong.
- (hosts) The timeline of a host says in words what was done with Platypus, such as *Open terminal* or *Approve host* instead of
  `shell.open` and `host.approve`, and *system* for what the server did itself. The names of the actions are in the details.
- (hosts) The list of pages of a new host says *Preparing* beside those whose plugin is being installed, not *Needs plugin*.
- (hosts) The dialog of *Upgrade* on the page of a host stays open when the answer of the agent arrives. It closed by itself.
- (server, terminal) **An open terminal no longer holds up a restart of the server.** It took all of `PLATYPUS_SHUTDOWN_GRACE` (20 s), as
  a terminal never ends by itself. Terminals, remote desktops, SSH connections and tunnels now end at once, also on the other replicas;
  only requests, commands and transfers use the time. The tab of the terminal **stays and says why it ended**, and opens a new one once
  the server and the host are back. It closed without a word before.
- (terminal) When somebody stops the agent, restarts or removes the host of an open terminal, the message about its end says who it was.
- (files) **A download in the browser goes on after a restart of the server** or a broken connection, from the byte it had, and an archive of
  a folder starts again, as does a file that changed meanwhile. A direct copy of `platypus-cli` goes on as well. It failed before, with an English message about an "agent link", also in Chinese pages.
- (files, sdk) **An upload of `platypus-cli cp` and of the Go, Python and TypeScript clients goes on after a restart of the server**, also when a part
  was on its way as the server stopped: that ended it with `502 upstream`, or with a `canceled` or `400`
  that blamed the client, and the transfer stayed *running*. Clients try again after `upstream`, at most
  six times in a row. The server answers `503 unavailable` for such a part now, as it is not the host that failed.
- (files) **While the server or the host is away, a download says what it waits for**, as an upload does, with *Try now*. It showed *stalled*, and *failed* for a moment.
- (files) A large text file that is open in the viewer no longer adds an entry of 64 KB to the transfers for each page that is read: it looked like
  a second download of the file. Nor does a request of `fs/read` with `offset` or `length`. The activity log still has them, as it has ranges. So it was since v2.0.0.
- (files) On a host with drives, *Files* returns to the folder that was open in this tab of the browser, also after the page was
  loaded again. It went back to the list of drives.
- (files) **After an upload that the host refused, or a client that was silent for a minute, the next request could fail** with 500
  "context canceled", if it came on the same HTTP/1.1 connection. A proxy could pass that connection on to other users. The server
  closes it now after the answer.
- (ui) Screen readers read the name of the downloader in the dialog that adds a host, and the terminals in the panel as a list of tabs only.
- (users) **Everybody can be deleted**, also who has made a project, sent a file or changed a setting: that was refused before.
  All access ends at once and for good, with terminals, remote desktops, tunnels, SSH and transfers that are open. The user name is free for somebody
  else, who gets nothing of the one before. **The name stays in the history**, as *ada (deleted)*, and in the API as
  `ada (deleted 1f3a9c2b)`; new users cannot take a name of this form. Tokens and join keys that they made keep their
  name. See [the guide](docs/permissions.md#delete-a-user). Migration 000154.
- (server) **The server no longer stops answering when many hosts connect at once.** Storing a check of file integrity could need a second connection
  to the database while all others (30 by default) waited for it to end; nothing went on until it was given up, after up to two minutes.
  The same could happen when a user who is not an administrator changed their password, or used some other permission of the server. Both now need one connection.
  PostgreSQL and SQLite were affected: file integrity since v2.0.0, the permissions since v2.2.0.
- (server) With several replicas, a connection between two of them that ends **takes no processor time while it closes**, nor
  does the link of an agent.
- (server) **A stop always ends in time**: within `PLATYPUS_SHUTDOWN_GRACE` and 17 seconds, before Docker Compose and Kubernetes kill the
  server, even if the database or a connection hangs. On a very busy machine it could take over 100 s, and all sessions stayed open.
  The reads and writes on a link that ended ran in circles until its connection had closed, and took all processor time.
  Each step has its share of the time now. What a server that was killed left open, the next start closes, and it writes the ends
  of these sessions to the activity log, where they were missing.
- (server) **The activity log keeps up with hundreds of new hosts.** It fell behind by hundreds of rows, for which a stop had no time.
  Rows that wait are written together now, as are the plugins of a host, which held up all other writes to PostgreSQL. A host that
  connects during the stop is sent away at once.
- (server) **With PostgreSQL, new hosts no longer slow the server down for everybody.** Storing the login events of a host read those of all hosts while
  nothing else could be written. When 1,000 hosts enrolled within 3 minutes, a sign-in took up to 15 s; now 2 s. SQLite was not affected.
- (server) **A full disk of the server no longer shows every host as offline**: a host whose agent is connected is online
  whether the database takes writes or not, and nobody is told that hosts went offline because the server could not write. The web UI
  says on every page that the disk is full, to administrators with how much is free and what to do. The log has one line for it,
  `database.cannot_save`; `/readyz` has the new check `database_writes` and stays 200 with the status `degraded`, also when
  the disk of the data directory is full, so that nothing takes the server away or restarts it; calls that cannot be saved, such as a sign-in, answer 507 with the new code
  `cannot_save` instead of 500; `GET /api/v1/info` has `cannot_save`. The same holds for a PostgreSQL that is full or read-only. See
  [the guide](docs/database.md#when-the-disk-of-the-server-is-full).
- (server) **A server with hundreds of hosts stops within its grace period.** With 272 hosts it took up to 107 s, longer than
  Docker Compose (40 s) and Kubernetes (45 s) wait before they kill it, and sessions stayed open in the database. The end of
  each link kept a processor busy for nothing; the server went on collecting from its hosts and telling them of relays; and
  each link closed its own session. Now a server that stops leaves this work to the next one, and closes all
  sessions together, with their rows in the activity log. A collection that it gives up is no failure of the host. See
  [the guide](docs/upgrading.md#what-the-server-does-on-sigterm).
- (activity) Reads of parts of a file, which share an entry for 5 minutes, get a second one when those after the first add up to more than 1 MiB or half of the file. An `offset` or `length` of `fs/read` that is no number, or too large, is refused with 400; it counted as 0 or as another number. Reads as different users of the host no longer share an entry. See [the guide](docs/transfers.md).
- (agent) On Windows, the install command without administrator rights no longer says that the agent runs in the window when it refuses
  to start. If a new address does not work, the command says that the service was started again and which address it uses.

## v2.2.0 (2026-12-27)

### Added (v2.2.0)

- (projects) **Access to some hosts of a project, by tag** (#612): a member can be limited to the hosts that have all of some
  tags, in *New user*, in an invitation, in *Add member* and with *Change hosts*. The other hosts do not exist for them, in no list, number, alert or
  tool, and the permissions about the whole project do not count. Setting a tag that such a limit uses needs `projects:settings`, and the page says before
  who gets or loses the host. API: `host_tags` and `all_hosts` of a member; `GET /account/access` tells the caller their own. Set no limit until all
  servers are upgraded. See [the guide](docs/permissions.md#only-some-hosts-of-a-project). Migration 000139.
- (terminal) **Share a running terminal** (#619): *Share* in the bar of the terminals makes a
  link. Who signs in and has `hosts:read` and `recordings:read` looks on, up to 10 people. They
  type only after the owner allows it, one at a time, with `hosts:exec` of their own; the owner
  can take it back at any time. A role with a user of the hosts types only into a terminal that
  runs as that user. With `projects:settings` one can look on at a terminal that is not shared,
  and end it; its owner sees the name. The recording has who typed, and the activity log
  `shell.share`, `shell.unshare`, `shell.join`, `shell.leave`, `shell.typing_begin`,
  `shell.typing_end` and `shell.end_by_other`. Routes `/api/v1/projects/{pid}/shared/{id}` and
  `/ws` below it, and `/api/v1/shared/{id}/owner/ws`. Upgrade all servers before you share.
- (desktop) **Share an open desktop** (#619), with VNC and Windows, as a terminal: who opens the link
  sees the whole screen. They use the keyboard and mouse only after the owner allows it, with
  `desktops:open` of their own; the owner's keys and clicks come first. What is copied on the host
  goes only to the owner. The recording has who acted, and the activity log has `desktop.share`,
  `desktop.unshare`, `desktop.join`, `desktop.leave`, `desktop.typing_begin`,
  `desktop.typing_end` and `desktop.end_by_other`.
- (terminal, desktop) Who has a terminal or a desktop open is told above it when somebody else restarts or stops a
  service, a container or the host, installs updates, or upgrades, stops or removes the agent
  (#619).
- (roles) **Run as a chosen user of the host** (#618): a role for projects can name a user of the
  hosts in its JSON, such as `"host_user": "deploy"`. Terminals, commands, scripts, container actions, package updates and files of
  its people then work as that user, or not at all: a host without the user, or with an
  older agent, refuses (`host_user_unavailable`, `needs_agent_upgrade`). Files on macOS and BSD, starting and stopping services, disk space, SSH keys and files to many
  hosts, the search in logs and generic calls of plugins that do such things, or are no system plugins, are refused with such a role, and *manage plugins* does not count. Port
  forwarding, desktops and reports work as before. Nothing changes for roles without a user, and global admins are not affected.
  Upgrade all servers before a role names a user. For Linux; macOS and BSD are built, not tried; Windows refuses. Migration 000137.
- (users) **Invite somebody with a link** (#657): *New user* makes a link, and
  whoever opens it chooses their user name and password. *Reset password* makes one
  for a forgotten password. A link works once, for 7 days or 24 hours, and gives only
  what its maker may still give when it is used. *Admin → Users* lists the open ones.
  Routes `/api/v1/account-links`, `/api/v1/users/{id}/password-link` and
  `/api/v1/auth/link`. Migrations 000132 and 000134.
- (users) A new user name cannot have characters that nobody sees, such as a
  zero-width space, or differ from another one only in upper and lower case: it
  would look like the name of somebody else. Names that exist stay as they are.
- (projects) **Access that ends by itself** (#653): a member of a project can have an
  end, set in *New user*, in an invitation, in *Add member* and with *Change end*. From
  then on they and their tokens are refused in this project, and what they have
  open there closes. Whoever has an end gives nobody more time than that, and a
  project keeps an admin without one. In the API `ends_at` and `no_end`. During a
  rolling update no end can be set until every server is upgraded. Migration 000133.
- (inventory, hosts) **SSH keys on many hosts** (#650): *Inventory → SSH keys → Remove keys…* removes
  keys from every account of every host, *Hosts → Add SSH keys…* adds them for one user. A host
  where nobody who can become root could sign in by SSH afterwards waits for an approval. The old files stay on the
  hosts, and *Restore…* puts them back. For Linux hosts; needs `hosts:exec`. API: `POST ssh_keys/add`,
  `ssh_keys/remove` and `bulk_tasks/{id}/restore` of a project. See
  [the guide](docs/inventory/access.md#adding-and-removing-keys).
- (hosts, files) **One file to many hosts** (#651): *Hosts → Send file…* writes a file of up to 64 MiB
  to the same path on many Linux hosts, five at a time and none after a failure. The old file stays beside it, in
  `.platypus`, and *Restore old file…* puts it back. **The server now keeps such a file**, encrypted, until
  7 days after the task ended (`bulk-files/` in the object store; not in a backup). Needs `files:write` and an
  updated agent (`file_upload_exact`). API: `POST files/held` and `files/send` of a project; hosts have `takes_files`. See
  [the guide](docs/transfers.md#one-file-to-many-hosts).
- (hosts, files) **Search the logs of many hosts** (#652): *Activity → Logs* looks for a text in the journal, a file with
  its rotated ones, or a container, on up to 100 Linux hosts at once, and shows what is found in one list by time.
  The server stores no logs. Needs `files:read`. API: `POST logs/search` of a project. See
  [the guide](docs/hosts.md#search-logs).
- (inventory) **Secrets in JSON and private keys over several lines are masked** in logs too, and a pattern
  of the policy without `_` also matches names with `_` or `-`.
- (plugins) `sys-ssh-audit-linux` 1.0.4 reads key lines as sshd does.
- (hosts) **Who works on a host now** (#656): the page of a host shows open terminals, desktops and
  tunnels, running transfers, tasks and commands, and who began them. The question before a restart,
  a stop, updates or the removal of a host names the others. Needs `activity:read`. API:
  `GET /api/v1/projects/{pid}/host_work`; MCP: `list_host_work`. See
  [the guide](docs/hosts.md#who-works-on-a-host). Migration 000135.
- (alerts) **Who works on an alert, and comments** (#655): *Take* shows the others your name in place of the state,
  *Take over* and *Give back* are in the details. Comments say what was wrong and what was done, and are shown again
  when the same happens on that host. A channel that told of the alert also tells when it is taken, silently, and
  when it is given back. **The JSON of a webhook has two new values of an alert's `event`, `taken` and `released`**, and
  `taken_by`. In Chinese the open state is now 未确认. API: `POST alerts/take`, `alerts/release` and
  `alerts/{id}/comments`; command line: `alert take`. During a rolling update a server that is not upgraded yet can send such a
  message without its proper text. See [the guide](docs/alerts.md#who-works-on-an-alert). Migration 000136.
- (alerts) **A weekly summary to a channel** (#654): disks that are nearly full, security updates that are not installed,
  the alerts of the week and hosts that are gone, at a weekday and time of your choice and in the language of the channel.
  Off at first. A webhook gets the `event` `weekly_summary`. API: `weekly_summary` of a channel. See
  [the guide](docs/alerts.md#weekly-summary). Migration 000138.
  **A mail has the whole lists as a PDF**, in the style of the host report, with what to do first. API: the setting
  `weekly_report` of a mail channel.
- (alerts) **Mails have a designed page** (#654), also in dark mode. Nothing is fetched when a mail is opened, and the plain text
  stays for programs without HTML.
- (ui) **A browser no longer offers to add a second server**, which its page may not
  connect to. It says to open the address of the other server instead; the desktop app
  still connects to several, and `Alt+1` to `Alt+9` belong to it.
- (ui) **The keyboard is led back** after the command palette, the preview of a recording,
  a remote desktop and *Show more*. The preview of a recording is a dialog now.
- (inventory) **A slow Docker no longer hides Podman and containerd**: the collection of
  containers takes them in turn, and names each one that the time did not reach.
  A runtime that takes too long is named, and what it had said before is kept. Needs
  `sys-containers-linux` 1.0.2.
- (inventory) **Check files has 4 minutes** instead of 80 seconds, which a desktop with many packages needs, and goes on
  when the browser or a proxy gives up. Needs `sys-pkg-linux` 1.4.1.
- (ui) **More reasons in Chinese**: what a collection could not read, why a desktop or a
  message of an alert channel failed, and what the two optional plugins do.
- (alerts) **Alert channels in English or Chinese**: each channel has a language
  for its messages, mails and tests. Existing channels stay English, and so does
  *Webhook (JSON)*. The server's Feishu bot stays Chinese; `--notify-language`
  (`PLATYPUS_NOTIFY_LANGUAGE`) set to `en-US` makes it English. Migration 000127
  (#644).
- (scripts) **Ready-made scripts** (#647): *Activity → Scripts → Ready-made scripts* has
  ten for common work, such as cleaning logs, installing Docker or adding a user, with what each
  changes and where it was tried. One click makes a copy in the project. What deletes only
  shows at first what it would delete. API: `GET /ready_scripts`. See
  [the guide](docs/scripts.md#ready-made-scripts).
- (scripts) **A script can run once on each new host** (#649), all or by tag, when the host
  is approved, with the right of whoever saved the script last. The result is on the page of
  the host, and a failure opens an alert. API: `new_hosts` of a script,
  `GET /hosts/{host_id}/new_host_runs`. See [the guide](docs/scripts.md#new-hosts).
- (server, ui) **Remote desktop in the browser** (#645): the page of a host has
  *Remote desktop*, for a VNC desktop that already runs there. The agent connects to
  it on the host itself, so its port needs no opening. Off by default: an
  administrator turns it on under *Admin → Settings → Remote desktop*, and a project
  turns it on and lists the ports under *Settings → Remote desktop*. The new
  permission `desktops:open` belongs to administrators only. The clipboard has a
  switch of its own, off. The activity log has who opened which desktop and for how
  long. See [remote desktop](docs/remote-desktop.md). Migration 000129.
- (server, ui) **Windows desktops over RDP** (#645): list `rdp:3389` in the project to open
  them. The password goes to Windows encrypted, so the server cannot read it, and a desktop
  without Network Level Authentication is refused for that reason. The certificate of the
  desktop is shown the first time and remembered for the host. No clipboard and no sound
  yet. Migration 000131.
- (server, ui) **Every desktop is recorded** (#645), with all keys, clicks and pasted
  texts, and the page says so before it opens. *Activity → Recordings* plays it, with the
  pointer, a ring at each click and the keys at the lower edge. What was typed takes
  `recordings:read-input`. A desktop whose recording cannot begin does not open. While
  recording is turned off for the server it does, and the page says that it is not
  recorded. A recording has no limit of size or time. New API paths under a recording: `desktop`,
  `desktop_pointer` and `desktop_input`; recordings have a `kind`. Migration 000130.
- (server) **An open terminal or desktop keeps you signed in** (#645): it counts as use of
  the web UI, also in a tab in the background. 30 days after you signed in the sign-in
  still ends.
- (server, ui) **A terminal says truly whether it is recorded** (#645). If the recording
  cannot begin, the terminal opens, says so, and the activity log has a row
  `shell.unrecorded`. If the server cannot write for a while, it tries again; what is
  lost then has a mark in the player and a note in the details of the recording.
- (ui) **The player of terminal recordings shows the keys** (#645) at the lower edge, for
  who has `recordings:read-input`: words, shortcuts and pasted texts. They can be hidden.
  They are there in full screen too.
  Playing a recording with that permission is now in the activity log as
  `recording.input_read`, as the download is.
- (containers) **A terminal in a container** of Docker or Podman, beside its log:
  `bash`, or else `sh`, with the permission, recording and activity log of a
  terminal on the host, and a clear message when the container has no shell.
  Closing it leaves nothing running in the container but what was started
  with `nohup`. Also
  `platypus-cli terminal HOST --container NAME`, `?container=` in the API, and in
  the Go, Python and TypeScript clients. Agents and plugins need no update. See
  [the guide](docs/inventory/software.md#container-terminal) (#648).
- (web) **Help shows the user guides of the version that runs**, in English and
  Chinese, also without internet access: under *Help* in the user menu, with a
  search and a list of the sections. The links of the web UI to guides open there.
  Every guide links to its newest text on the website. The server binary is
  2.9 MB larger (#661).
- (web) **The web UI works without a mouse.** `?` shows the shortcuts of the page.
  Tables and the files of a host have arrow keys, `Home`, `End`, `Enter` and `Space`,
  `/` leads to the search field, and `Ctrl+K` also finds sections of the guides. A new
  folder in the files is `Alt+N`, as browsers keep `Ctrl+N`; the desktop app takes both.
  In a browser only `Alt` and a number switch servers, no longer `Ctrl`. **Add** in the
  files has *Upload*, *New folder* and *New file*. `/` and `?` can be switched off in the
  preferences. See the
  [guide](docs/keyboard.md) (#664).
- (docs) An [API reference](https://platypus.overflow.host/docs/api-reference/) on the
  website: every route with its parameters, answers, errors, the permission it
  needs, whether a token may call it, and an example with curl, the SDKs and
  `platypus-cli`. The same is in [swagger.yaml](docs/swagger.yaml). Help in the web
  UI has it too, for the version of the server (#663).

### Changed (v2.2.0)

- (api, cli, sdk, mcp) A command that the host could not run is an error in every case, never a result with
  `exit_code` 0: `POST …/exec` answers `not_run` (409), or `plugin_not_installed`, in place of a 200 with
  `error`, and that field is gone. The SDKs still have `NotRun`, now with the code and the status. A session
  dispatch says it too, where it gave an empty output.
- (agent, plugins) What collectors read on their own in a user's directory is a file of that user, or one that everybody
  may read. The same holds for a directory where several users can put files, except `/var/log`. Any other file gets the note
  *not read: belongs to another user*, and the collection goes on. Files that you open
  in *Files* are not affected. On Linux, macOS and BSD. See [the rules](docs/plugins/SECURITY.md).
- (ui) The plugins that come with the server have short names, in English and in Chinese.
  In Chinese, a host report also says why a collection is incomplete in Chinese, for the
  reasons that the server and its plugins write themselves. AlmaLinux, CentOS, openSUSE and
  others are written as their makers do, in notifications too. A change of a plugin's
  permissions says that they are saved.
- (server) What a call does on an agent, and the approval, rejection, archiving, restoring and
  replacement of a host, ask for the sign-in and the right again right before they happen, as
  writes to the database do since v2.1.0. A stopping server waits up to 2 seconds for the work
  of the agent links.
- (inventory) A search in the shell history takes a third of the time on SQLite when most
  commands are in one project: 0.4 to 1 s with 1 million commands instead of 1.5 to 2.6 s.
  See [performance](docs/performance.md#known-limits) (#665).
- (web) Less code before the first page: 261 kB instead of 279 kB. A page of a host needs
  about 60 kB less on top of that; the plugins and the list of transfers come when they are
  opened, the file browser and the terminal once the page of a host is there (#664).

### Fixed (v2.2.0)

- (server) **The server no longer stops answering when many hosts connect at once.** Storing a check of file integrity could need a second connection
  to the database while all others (30 by default) waited for it to end; nothing went on until it was given up, after up to two minutes. It needs one
  connection now. PostgreSQL and SQLite were affected, since v2.0.0.
- (terminal, api, scripts) In the first seconds of a new host, while its plugins are being installed, a terminal said that
  the agent is too old. The server now installs the plugins for terminals, commands and files first, and these wait up to
  8 seconds for them, also in bulk tasks and scheduled scripts. If they are not there by then, the error is
  `host_preparing` (503) and nothing was done; a bulk task has `not_sent`. Without the plugin on another host a terminal
  says `plugin_not_installed`.
- (ui) `Ctrl+K` finds hosts outside of a project too, a host keeps the desktop that was chosen, and *Containers* no
  longer says that all could be read when Docker refused the agent.
- (notifications) **The bot for the whole server (`--feishu-webhook`) said "host online" after a restart or an update**, of
  hosts that nobody had called offline, and never told of a host that died meanwhile. It now stores what it told last, and
  waits 5 minutes before it calls a host offline, as the channels of projects do. See
  [the guide](docs/notifications.md). Migration 000140.
- (server) A browser or proxy that refuses compression as `gzip;Q=0` or `gzip;q=0.` gets an answer without
  it. Thanks to @basil-k-aji-dev (#671).
- (files) An upload of several parts could fail when the agent confirmed a part very early.
  The old file stayed as it was.
- (agents) **In a network with many hosts, [hosts behind other hosts](docs/hosts-behind-hosts.md)
  kept long ways, or stayed offline although there was a short one**: with more than 16 neighbours a
  gateway was seldom asked, and on fast lines a way with 3 or more hosts between was never taken for a longer one.
  Needs updated agents.
- (inventory) A host that only connects again, such as by another way, is no longer collected from anew. It is
  when the data is older than its interval, after a restart of the host, a failure, or an update of the plugin.
- (alerts) A new address of an alert channel asks for the rights to all that the channel tells. A new name, language or
  *off* does not. Servers with roles or tokens of their own that manage alert channels should upgrade soon.

### Removed (v2.2.0)

- (api) **The Swagger UI of the server.** `/swagger/index.html` leads to the API
  reference under *Help*, which needs a sign-in; it has a `curl` command for each
  route in place of *Try it out*. `/swagger/doc.json` stays, without a sign-in. The
  server binary is 12.4 MB smaller ([upgrading](docs/upgrading.md#from-v210-to-v220), #663).

## v2.1.0 (2026-12-25)

### Added (v2.1.0)

- (release) **The Compose files and the Helm chart are files of the release**:
  `compose.yaml`, `platypus-compose.tar.gz` and `platypus-<version>.tgz`, each
  for this version and under the signature of `checksums.txt`. The
  [guides](docs/install.md#docker-compose) download them from there instead of
  from `main` (#658).
- (release) The agents in the server image are, byte for byte, those of the
  GitHub Release, and a repair of an older version is no longer marked as the
  latest release or tagged `latest` (#658).
- (inventory) **Known vulnerabilities of installed packages** (#603):
  *Inventory → Vulnerabilities* and *Vulnerabilities* on a host's page show which
  packages have one according to the distribution, how serious it is and which
  version repairs it, for Debian, Ubuntu, Alpine, Rocky Linux, AlmaLinux and Red
  Hat. The server compares; the lists of packages never leave it. Off by default:
  *Admin → Settings → Known vulnerabilities*. It downloads up to 230 MB from
  osv.dev and Canonical, or takes copied files; turning it off deletes the results
  and the downloads. New alert rule `vulnerability_new`,
  MCP tools `list_vulnerabilities`, `list_vulnerability_hosts` and
  `refresh_host_vulnerabilities`. Migration 000123.
- (docs) A [guide to the SDKs](docs/sdk.md) for Python, Go and TypeScript, with the
  same examples in each. On the website they have tabs (#662).
- (sdk) **A Go client**, `github.com/WangYihang/Platypus/sdk/go/v2`: short calls
  for hosts, commands, files, terminals and alerts, and every other operation
  of the API behind `client.API()`. See its
  [README](sdk/go/README.md) (#627).
- (sdk) A [TypeScript client](sdk/typescript/README.md) for Node.js, with the
  same 21 calls and every operation of the API. It takes the certificate
  authority of a server. It comes to npm as `platypus-client` with v2.1.0 (#627).
- (sdk) **A terminal for programs** in Python and TypeScript too:
  `host.terminal(80, 24)` with write, read, resize, close and the exit code.
  TypeScript has an example with xterm.js (#627).
- (files) **A download goes on after a broken connection** as the same
  transfer, when a request has the `X-Transfer-Id` of its first answer and
  `Range: bytes=N-`. If the file changed or the transfer was canceled, it is a
  409. The Go client does this by itself. See
  [downloads that go on](docs/transfers.md#downloads-that-go-on) (#627).
- (cli) **`platypus-cli login`** signs in once, with a code from *Account →
  Command line*, and keeps the access token in the key store of the computer.
  After that there are commands for hosts, alerts, problems and projects, with
  `--json` for scripts and exit codes that say what went wrong, several
  profiles, and completion for bash, zsh, fish and PowerShell. `forward` and
  `plugin install` use the sign-in too and take a project by name (#628).
- (cli) **`platypus-cli exec`** runs a command on one host, on several, on those
  with a tag or on all, and `task` lists, follows, cancels and repeats what runs
  on many (#629).
- (api, agents, cli) **The output of a command byte by byte**, with `raw` in the
  `exec` call and `platypus-cli exec --raw`. Before, a byte that is no text was
  lost. It needs an agent of this version; an older one is refused before the
  command runs (#629).
- (cli) **`platypus-cli terminal`** opens a shell on a host in your terminal, and
  ends with its exit code (#629).
- (cli) **`platypus-cli cp`** copies files and directories to a host, and from
  hosts to your computer. It replaces a file only with `--force` (#629).
- (cli, web, security) **A one-time code names the server it is for**, and
  `platypus-cli login` and `forward` send it to no other: a server that only
  looks like yours cannot get your access with it. The command and the code
  have the address of the page that you opened. `forward` of an older
  `platypus-cli` does not take the new codes, so use the version of your
  server (#628).
- (cli) `install.sh --cli` installs `platypus-cli` on Linux and macOS, and there
  is a [guide](docs/command-line.md) (#627).
- (tokens) **An access token can be limited to chosen projects.** It sees nothing
  of the others and has no permission for the whole server. A token can also be
  changed now, without a new secret. Both are under *Account → Tokens*, and in the
  API: `POST /api/v1/account/pat` takes a JSON document with `projects`, and `PUT
  /api/v1/account/pat/{id}` changes a token. Tokens you have keep working
  everywhere, as before. A limited token also gets no list of your sessions and
  no counts over all projects from `GET /api/v1/info`. During a rolling update, a
  server of the version before refuses limited tokens. See
  [tokens for chosen projects](docs/api.md#tokens-for-chosen-projects).
- (roles, tokens, web) **Roles and tokens have pages of their own**, in place of
  the dialogs. For each kind of thing you choose *None*, *View*, *Change* or single
  permissions, and beside it stands what the token can do, or what your change
  adds and removes. *JSON* shows the same as text to copy, paste and edit, with
  each mistake in its line.
- (tokens) **An access token can be limited to addresses**, such as
  `203.0.113.0/24`, in the form and as `addresses` in its document. From anywhere
  else it is refused with 403. Behind a proxy, set `--trusted-proxy` first, or the
  server sees only the address of the proxy. The list of tokens now shows
  the address of the last use. During a rolling update, a server of the version
  before refuses tokens with addresses. New addresses end what the token has open
  from elsewhere, and a try from elsewhere is in the activity log as
  `pat.wrong_address`.
- (tokens) **The page of a token says when it last used each permission** and
  which ones it lacked, and takes off those it never used. In the API it is
  `permission_use` in `GET /api/v1/account/pat/{id}` (#626).
- (tokens) **A token can get a new secret.** The old one works for another 24
  hours, for up to 7 days or not at all, and can be ended at any time. The
  token can get a new end with it. During a rolling update, a server of the
  version before refuses the old one. Tokens that end within two weeks are
  marked (#626).
- (web) The pages of a role and a token ask before you leave them with changes,
  or with a new secret on the screen.
- (tokens, web) **Templates for a new token, and a link that fills in the form.**
  *Read only*, *Monitoring* and *Deploy files* choose the permissions. A guide can
  link to the form with the permissions ticked; the link never chooses
  projects or permissions for the whole server and creates nothing, and the page says that a link filled it in. See
  [a link that fills in the form](docs/api.md#a-link-that-fills-in-the-form).
- (roles) **A role as a JSON document**, for `POST /api/v1/admin/roles` and `PUT
  /api/v1/admin/roles/{slug}`. `POST /api/v1/access/check` says what is wrong with
  a document and what it would change, and `GET /api/v1/access/schema.json` helps an
  editor. The activity log now names the permissions that a change adds and
  removes.
- (sign-in) **A second factor** (#610): signing in can take a code of an
  authenticator app besides the password. Ten recovery codes help when the
  phone is gone, then an administrator. The setting `auth.require_second_factor`
  asks nobody (the default), administrators or everybody for it. Access tokens
  work as before, but cannot remove a second factor or change that setting
  (403, `session_required`). For a user who has one, `POST /auth/login` without `code`
  answers the new `second_factor_required`; an older desktop app then says that
  the password is wrong, so upgrade it first. See
  [hardening](docs/hardening.md#a-second-factor).
- (agents, inventory, alerts) **Hosts on one machine are recognised by its hardware**
  (#634): agents report the UUID in the firmware and the serial number when they
  enroll and connect. A host whose system was installed again can replace the old one,
  also while it waits for approval. A clone on other hardware is not taken
  for it any more. It is only a hint: approval stays as it is, and a person decides.
  A host that moves to another machine gets an entry in the timeline, and there is an
  alert rule for it, off by default. Seeing and searching the values takes
  `inventory:secrets`. See
  [how a machine is recognised](docs/agent-link.md#how-a-machine-is-recognised).
- (server) **Back up and restore the server with one command** (#620):
  `platypus-server backup` writes the database, the files and the keys into one
  file while the server runs, and `platypus-server restore` checks it and puts it back.
  The file is encrypted with a password; **without the password the backup is
  worthless**. Administrators see a warning when the last backup is more than 7 days
  old (`backup.warn_days`, 0 = never), and there is the metric
  `platypus_last_backup_timestamp_seconds`. PostgreSQL stays with `pg_dump`. See
  [backing up and restoring](docs/backup.md).
- (server, web) **Back up the server in the web UI** (#642), under *Admin →
  Server status*: the server makes the encrypted file in the background, and a global
  admin downloads it within 24 hours. It asks for the password of the account and a code of the second
  factor, and no access token can do it. SQLite only. It does not replace a backup every night. See
  [the guide](docs/backup.md#in-the-web-ui).
- (server, web) **Restore a backup when you set up a new server** (#643): choose
  *Restore a backup instead* in place of creating the first admin. It needs the secret from
  `bootstrap.secret`, checks the whole file, and shows what is in it before it changes anything.
  Then the server starts again with the data. SQLite only. See
  [the guide](docs/backup.md#restore-in-the-web-ui).
- (server) **Upgrade the server with one command** (#640), with Docker Compose or
  systemd: `scripts/upgrade.sh` checks the signature of the new release, backs up,
  starts it, and goes back by itself when it does not start. `--dry-run` says
  what would happen. It needs v2.1.0 or later as the version that runs. See
  [upgrading](docs/upgrading.md#with-one-command). Releases have a signed
  `release.json` for it, with the digests of the images.
- (server, web) **Administrators hear of new versions** (#639), and whether the
  version that runs has a known security problem. **The server now asks GitHub once
  a day** for the list of releases; it sends nothing about itself. The setting
  `updates.notice` or `--release-url off` switches it off. See
  [hearing of new versions](docs/upgrading.md#hearing-of-new-versions).
- (cli) **`platypus-cli forward --vpn 10.0.5.0/24`** opens a network of a host under
  its own addresses, as with a VPN (#596). TCP only, without the names of that
  network. It needs root or administrator rights to start. The server and the
  agents need no upgrade; permission, switches, targets and limits are those of
  port forwarding. Tried on Linux; on macOS and Windows not yet. See
  [a whole network, as with a VPN](docs/port-forwarding.md#a-whole-network-as-with-a-vpn).

- (agents) **Hosts behind other hosts** (#595): a host that does not reach the
  server connects through another host of its project that does, and changes to the
  next one if that fails. New hosts can be installed that way too. Off by default: an
  administrator switches it on for the server, and then for a project. A host that is
  started with `--no-relay` never connects others. A new alert rule, off by default,
  tells of hosts that are connected through another. See
  [Hosts behind other hosts](docs/hosts-behind-hosts.md).
- (hosts) **Reachability** (#606): *Reachability* on a host, or *Check a connection…* for
  selected hosts, says whether they reach one address and port: what the name leads
  to, open, refused or no answer, the time, and with TLS the certificate and when it ends.
  Needs `hosts:exec` and is recorded. New in the API: `POST
  /projects/{pid}/agents/bulk/connect` and the task kind `connect_check`. Agents have to be
  upgraded. See [Check a connection](docs/hosts.md#check-a-connection).
- (plugins) **Plugins can ask for fixed commands** (#605): whole command lines that the
  plugin cannot change, each shown before it is installed, instead of a program with any
  arguments. For Linux hosts, and agents of this release.
- (plugins) A plugin that has a method `report` can show what it
  found: *Plugins*, **Show report**, and an entry in the side list of the host for everybody
  with `rpc:invoke`. `GET …/agents/{id}/plugins` has `methods`, and `GET …/plugin_reports`
  lists the plugins with a report. Agents have to be upgraded.
- (plugins) [Web servers](docs/plugins/WEB_SERVERS.md) (#604), a new plugin: sites and
  addresses of Nginx and Caddy, whether the configuration is valid, when certificates end,
  and the share of 5xx answers of the last day. It changes nothing on the host.
- (plugins) [Databases](docs/plugins/DATABASES.md) (#605), a new plugin: connections
  against the limit, replication delay and size of PostgreSQL, MySQL, MariaDB and Redis.
  It stores no password and changes nothing.
- (plugins) **These two come with the server, and you choose the hosts**: *Plugins*,
  **Install**, or the marketplace page, also without a marketplace. The commands are shown
  first, and what may be unticked; *Permissions…* changes it later. A new server brings new versions; one that asks for more waits for an approval.
  `GET /system-plugins` has `optional` and `scopes`. An uninstalled plugin that was chosen
  at the enrolment no longer comes back.
- (reports) **A host report is a PDF** (#641): *Download PDF* is the first
  button of a report and is in the list too. It is a technical report with a
  cover, contents, numbered chapters and tables, references with their pages,
  and appendices. HTML and JSON stay. In the API it is `format=pdf`; without
  `format` the answer is still HTML. The server program grows by 4.3 MB, most
  of it fonts.
- (reports) **A report names the versions** of the server, the agent and the
  plugins that collect its data: `server_version` and `collectors` in the JSON,
  which also has the `id` of the report.
- (reports) **What needs attention comes first**: long lists, such as packages,
  are in an appendix in small type, and a secret found in many places is there
  once. This is in the HTML too.
- (reports) **Reports are in the language of the reader**, English or Chinese:
  the page, the PDF and the HTML, and the sections in the list. In the API it
  is `lang=zh-CN`. Notes and most findings of older reports stay English.
- (ui, server) **Logs, start, stop and restart of containers** (#617), for Docker and
  Podman, in the list *Containers* of a host. Logs need `files:read` and show the last lines, or new
  ones live; the rest needs `hosts:exec`. Stopping a container made with `--rm` asks again, as
  that deletes it; the API answers `would_delete`. The agent needs the plugin `sys-process`.
  See [containers](docs/inventory/software.md#container-logs).
- (ui, server) **Mute alerts for a while** (#614), such as during maintenance: of a host, of
  hosts with a tag or of the project, for one rule or all, now or planned. Alerts are
  recorded as always, but nobody gets a message. The mute ends by itself, and what is still
  open is sent then. Whoever may acknowledge alerts may mute them. The bot for the whole server
  (`--feishu-webhook`) is quiet about muted hosts too. In the API: `alert_mutes`. See
  [mutes](docs/alerts.md#mutes).
- (ui, server) **Saved scripts** (#615), under *Activity → Scripts*. A script has a text, an
  interpreter, a time limit and hosts, all or by tag. Run it by hand, also on hosts ticked in the
  list, or every day or week at a time you choose. A scheduled run has the right of who saved the
  script last; when they lose it, the schedule stops. Runs are bulk tasks, and the
  activity log has the full text of each. It takes `hosts:exec`. See [scripts](docs/scripts.md).
- (ui, server) **Install package updates** (#616) on Linux hosts with apt or dnf: **Install
  updates…** on *Updates & trust* of a host, or for ticked hosts. A check shows first what would change. The
  install goes to 5 hosts at a time, starts no further one after a failure, and restarts a host only if you say so and it needs that. A lost
  connection does not stop it. It takes `hosts:exec`. See
  [installing updates](docs/inventory/software.md#installing-updates).
- (alerts) A new rule, *Scheduled script failed* (`script_failed`), is on in every project. It
  opens one alert for each script. In messages of a webhook its `host` is empty.

### Changed (v2.1.0)

- (security, breaking for scripts) **An access token cannot change administrators any
  more**: not make one, take the role away, delete one, set the password of one, or add or
  remove an `admin:` permission of a global role that somebody has. The answer is 403, `session_required`. Ordinary users are managed with a
  token as before. To make one or set the password in a script, use the new commands on the server,
  `platypus-server user make-admin NAME` and `platypus-server user set-password NAME`, with
  `--password-file`. See
  [administrators from a script](docs/hardening.md#administrators-from-a-script).
- (security) **A change to who is an administrator, or to the account of one, asks who you are again**: the
  password of your account and, if you have one, a code of the second factor. So does a
  backup in the web UI. A client that calls the API with a session gets 403,
  `confirmation_required`, and sends `account_password` and `code`. See
  [permissions](docs/permissions.md).
- (users) A new user name cannot have line breaks or other control characters.
- (files, agents, plugins) **Downloads are some eight times faster** where the network allows
  it, with a tenth of the agent's CPU time: 140 MiB/s through a server and an agent on
  one computer, 17 before. On 32-bit x86 it is 17, and 1.3 before. It needs a new agent and
  `sys-files-read` 1.3.0; with either alone, downloads work as before. Archives are
  as fast as they were. Plugins can use it too, see
  [the guide](docs/plugins/AUTHORS.md#sending-a-file-to-the-stream).
- (install) **`install.sh` and the download page take the highest final release.** A
  pre-release is taken only while there is no final one or, by `install.sh`, when
  `PLATYPUS_VERSION` names it. They took the newest release of either kind.
- (sdk) The Python client has 21 calls of its own, the same as the Go client:
  `client.host("web-1").exec("uname", "-r")`. It finds hosts by name, gives
  the results of a task as they come, and copies files of any size, which go on
  after a broken connection. Every operation of the API is now a method of
  `client.api`, no longer of `client`, and `wait_for_task` is gone: use
  `task.results()`. Uploads take bytes. It comes to PyPI with v2.1.0, not with
  v2.0.0 (#627).
- (roles) **The slug of a new role has lowercase letters, digits and hyphens
  only**, so that none looks like another one. Roles you have keep their slugs.
- (api) **A request for a new token with a field the server does not know is
  refused** with 400 and the names of the fields; they were ignored. Send only
  those of the [API guide](docs/api.md). Without `scopes` a token still gets every
  permission you have.
- (ui) Opening *Containers* of a host collects them again when the last time is over
  a minute ago, for those with `inventory:refresh`. The state says since when.
- (server) **The same alert on three or more hosts is one line** in the messages of channels, such as
  "12 hosts offline: web-01, web-02, web-03 and 9 more". JSON messages list each as before. The bot for the
  whole server sends one message instead of one per host, and at most every 30 seconds; with a
  template of your own it is still one per host.
- (recordings, roles) **Typed input in recordings has a permission of its own**,
  `recordings:read-input`. Admins of a project have it, and you can give it to other
  roles and tokens; roles you made do not get it by themselves. Everybody with
  `recordings:read` plays and downloads what the terminal showed. *Download with input*
  gives the complete file and leaves `recording.input_read` in the activity log. In the
  API, `.../cast` is the screen, always as a whole file without ranges, and
  `.../cast_with_input` the complete file; `.../download_url` links to the complete
  file and needs the new permission. This covers all recordings, and none is
  changed. A terminal says that input is recorded. See
  [what was typed](docs/terminal.md#what-was-typed). Migration 000126.
- (web, website) **The web UI links to the guides of the version that the server
  runs**, on the website and in the language of the UI, instead of the newest
  text on GitHub. A development build links to the guides of `main`. The website
  has the guides of a release in Chinese too, and one address for v2.1.0 and its
  repairs.

### Fixed (v2.1.0)

- (install, agents) **The install command works with every server key.** The key of about
  one server in 64 starts with `-`. There the agent stopped with `expected string value`:
  on Windows, and with a command that runs an installed `platypus-agent`. The key stays
  as it is. With v2.0.0, write `--server-key=` with an equals sign in place of the blank;
  the Windows script has it in the line that starts with `& $Bin`.
- (enrollment) The step *Plugins* offers two choices that are true, the required plugins
  only or all, instead of six sets that every host got anyway. It fits on a phone.
- (access) **What gives access or goes on after a request** asks again, with the write
  itself, whether the session or token still works: access tokens, users, roles, members,
  second factors, passwords, projects, secrets, enrollment, settings, alert channels and
  rules, inspections, scripts, schedules and bulk tasks. Otherwise the answer is `401`.
- (access) A change of members, users and roles, and the rest of that list, also reads the
  caller's own right again with the write.
- (access) A sign-in, and a change of one's own password, count only while the password they
  were checked with is still the present one.
- (plugins) **On RHEL 7 and 8 and their relatives, such as CentOS 7 and Rocky Linux 8, the
  newest SSH logins were missing** once the journal had more than 1000 entries of sshd,
  sudo and su: their journalctl (systemd 219 and 239) leaves them out. `sys-logins-linux` 1.1.2 reads them. The same
  for `reverse` in `sys-journald-linux` 1.1.1; the web UI does not use it.
- (ui) On a host's page, the tabs Groups, Sudoers, fstab and Upgradable no longer show the
  rows of another tab.
- (files) Reading a file through an AI agent or the API reports an error in the middle. It
  returned the first part as if it were all.
- (files, agents) Opening a file that makes a reader wait, such as `/proc/kmsg`, ends after
  10 seconds on Linux. It blocked one of the plugin's instances.
- (files, agents) Very long error texts from a host are cut at 4 KiB, also in the list of
  transfers.
- (plugins, agents) `host_net_accept` waits 10 seconds for a connection, or `timeout_ms`,
  and then returns `accept_timeout`. It waited without end. No built-in plugin uses it.
- (api) The limit of 10 requests a second (30 at once) for each user or token now also counts
  refreshes, exports and reports of a host and runs of inspections, as the API's description
  says.
- (agents, api) **A command with much output** no longer ends in an error of the
  plugin. The host sends the first 900 KiB of the output and 100 KiB of the
  errors, and `stdout_truncated` or `stderr_truncated` says that there was more
  (#629).
- (roles) The description and other permissions of the built-in role *Admin* can be
  changed. Every change was refused, as if it lost `admin:*`.
- (reports) **Many readers of a large report no longer end a small server**: it
  opened all of them at the same time, which took more than 512 MB. Now it makes
  or opens one report at a time; others wait up to 10 seconds, then get `503`.
- (ui) On a phone, the page of a bulk task shows the result of each host.
- (ui) On a phone each security check can be run again, and long titles are whole in the
  timeline and in dialogs. The menu of servers shows whole names and addresses.
- (ui) In Chinese: the built-in roles, the facts in a comparison of hosts, the reasons for
  a restart, and the checks named on the overview. The backup page says that a backup counts
  once it is downloaded.

## v2.0.0 (2026-12-24)

### Added

- (ui) The menu behind your initials links to the documentation, the website, GitHub
  and the form to report a problem. **Admin** is there as well, for those who may open it.
- (ui, server) The projects page names the server and has **New project**, and each project
  shows how many hosts it has and how many are online. The list of projects of the API has
  them as `host_count` and `online_count`, where you have `hosts:read`.

### Changed

- (ui) **Servers** is no longer a tab beside the projects of one server. Open it with
  *Manage all…* in the server switcher, on a phone from the menu behind your initials.
  A click on a server there opens its projects.
- (ui) **AI agents** is a button in the top bar. On a phone it stays in the menu behind
  your initials.
- (security) **The activity log keeps complete commands**, up to 64 KiB each,
  and shows them to those with `inventory:history`: operators and admins. It
  kept the first 256 bytes, 16 arguments and 64 bytes of each, which is what everyone
  else still sees, now with a sign when arguments are left out. The new field is
  `full_command`, also the last column of a CSV export. The search finds what is only in a
  complete command for the same people. Commands from before the upgrade stay
  short. See [commands in the activity log](docs/permissions.md#commands-in-the-activity-log).
- (security) Resumable jobs and schedules that run a command show it to those
  without `inventory:history` as the activity log does, and without the values of its
  environment variables. They showed all of it to everyone with `hosts:read`.
- (server) The entry of an export of the activity log no longer has what was
  searched for if the search went through complete commands, only that there was a
  search.

### Fixed

- (server) **A server restored from an older copy takes its hosts back.** It refused
  every host whose agent had renewed its certificate since the copy was made (about every
  60 days), so the agent had to be installed again. Hosts that were added after the
  copy still need that.
- (server) New names of users, projects, roles and access tokens have 255 characters at
  most, with a clear message. Very long ones were an internal error on PostgreSQL.
- (server) An install link whose download failed no longer leaves an enrollment
  token that nobody has.
- (server) On PostgreSQL, a sign-in from a program with a name that is not UTF-8
  and a NUL character in a request no longer end in an internal error.
- (agents) **Windows**: junctions and folders with a volume open in *Files*, and
  the loopback interface no longer has an MTU of 18446744073709551615.
- (inventory) **Windows**: *File integrity* is no longer collected there. It gave
  a warning for each of the paths of Linux.
- (web) The notice of an offline host goes on counting how long ago it was seen.
- (server) The activity log keeps at most 1,024 bytes of the browser or program name
  and of the request id that a client sends.
- (server) Refused sign-ins no longer fill the activity log. The same goes for refused
  first setups and install links, and for long names in the log of the server.
- (web) Public addresses have the flag of their country again. With the current ip2region
  file almost only those in China had one.
- (web) The badge "Weak identity" is now "No machine ID", and says what that means.

## v2.0.0-rc.3 (2026-12-24)

### Added

- (agents, web) **Stop an agent, or remove a host with its agent** (#608), in
  the menu of the host's page, or with `POST …/hosts/:hid/stop` and
  `…/remove`. It takes `hosts:manage`. A stopped agent stays stopped after a
  reboot, and the page shows the command that starts it on the host. To
  remove a host, the agent deletes what it and its installer made, and
  nothing else; the page names what is left. If the host is offline or its
  agent too old, only its certificate is revoked, and the page shows the
  command that deletes the files. A new install command works over them: it
  enrolls the host anew when the server refuses the certificate that is there.
  *Archive* is now for offline hosts only in the web UI. See
  [stopping an agent](docs/agent-link.md#stopping-an-agent-or-removing-a-host).
- (agents, web) **A host whose agent was installed again can replace the old
  one** (#624). The page of the new host offers it while a host with the same
  machine id is offline or archived, and you choose: replace that one, which
  keeps its id, name, tags and history, or keep both. Copies of a machine that
  are online together are left alone. Before, the new host stayed beside the
  old one, marked *Weak identity*. That mark now says whose machine id it is.
- (alerts) **A webhook can send the details of a host**, so another system
  can take in a host by itself when it comes online: IP addresses, MAC address,
  tags, operating system, hardware and agent version, in `details` of a host
  that goes online or offline, waits for approval or is approved. The switch
  *Include details of the host* is off at first and needs `hosts:read`; in the
  API it is the setting `host_details`. The kind *JSON* is now called *Webhook
  (JSON)* in the web UI, still `json` in the API, and its dialog shows an example
  of the messages. See [webhooks](docs/alert-webhook.md).

### Changed

- (security) **An access token no longer changes the account of its owner**,
  whatever its scopes and its age: it cannot change the password, end sessions,
  or revoke other tokens, and with `admin:users` it cannot change or delete
  its owner. Such a call answers 403 with the new code `session_required`. Tokens
  could never make other tokens; that answers the same code now, no longer
  `forbidden`. Reading the lists of sessions and tokens still works, and a
  token can still end itself: `POST /api/v1/auth/logout`, or `DELETE
  /api/v1/account/pat/{id}` with its own id.
- (server) **A new password has at least 8 characters**, also when it is set
  through the API: for a new user, a reset, a change of one's own, and the
  first admin. A shorter one is a 400 `invalid_argument`. Passwords set before
  go on working. A first start with a shorter
  `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD` stops and says so; a server that has a
  user starts as before.
- (api) 28 operations that only serve pages of the web UI, such as
  `host_summary` and `preview_alert_rule`, have the mark `x-web-ui` in the API
  description. They are not among
  [what stays stable](docs/api.md#what-stays-stable) and may change in any
  version (#627).
- (sdk) The Python client comes to PyPI with v2.1.0, not with v2.0.0. Its calls
  will become fewer and shorter until then (#627).

### Fixed

- (users) The last global admin can no longer be deleted or get another role,
  and a role can no longer lose `projects:settings` while a project has its
  admins through that role alone. Both answer 409 and change nothing.
- (inventory) When a plugin was installed without a permission that it asks
  for, for example through the API without `granted_capabilities`, the pages
  with its data and the host report name the missing permission. The data
  counted as complete, although the plugin could read nothing.
  `inventory/status` has it as `missing_permissions`.
- (hosts) A host page does not call an agent outdated when the release was
  published without the leading "v" (it said "v0.0.2, outdated, latest
  0.0.2"), or when the agent is newer than the release.
- (hosts) An open host page shows the new version of the agent within seconds
  after an upgrade. It kept the old one, with "outdated", until it was loaded
  again.
- (hosts) The notice on the page of an offline host goes on counting since when
  it is offline. It stayed at, for example, "30s ago" beside a header that said
  "1m 46s ago".
- (terminal) What you type or paste right after opening a terminal arrives. The
  first characters were lost until the connection was there, more of them the
  farther away the server is, and the rest of the command ran.
- (activity) With PostgreSQL, the activity log keeps every row. A row whose text
  the database refuses, for example a byte that is not UTF-8, was missing.
- (security) Behind a trusted proxy, `X-Real-IP` no longer counts when
  `X-Forwarded-For` is there. The hardening guide says what the proxy must set.
- (processes) The *Processes* page says what went wrong when a host cannot list
  its processes, for example because the plugin failed or lacks a permission.
  It said "No processes".
- (enrollment) An enrollment token with *Restrict to machine* works: the agent
  now sends its machine ID when it enrolls. Such a token refused every host.
  An older agent, or one on another machine, is still refused, and its log
  says why.
- (hosts) A new Linux host shows its machine ID as soon as its system plugins
  are installed, not only after its agent connected a second time (#621).
- (files) The activity log has reads of one range of a file too, as
  `download.file` with the range, for example of a video in the browser. Further
  ranges of the same file share the entry for 5 minutes. They are still not in
  the list of transfers. See [transfers](docs/transfers.md).
- (files) Every change of a file is in the activity log: files written with
  `PUT …/fs/write` too, as `upload.file`. A read that the host refused has an
  entry with the reason, and entries of transfers name the address and the
  token, as other entries do.
- (files) A video that is read by a link (`fs/preview-token`) is in the activity
  log and the list of transfers with the user who made the link. A link made
  before the upgrade ends with it: open the file again. Programs use `url` of
  the answer as it is, which has a new parameter `user`.

## v2.0.0-rc.2 (2026-12-24)

What to do before you upgrade, and what is new, in short:
[docs/whats-new.md](docs/whats-new.md). Here is every change.

### Breaking changes

- (plugins) A version in your own plugin index needs `wasm_sha256_hex`. The
  documentation always asked for it, but the server installed versions without
  it. If the index has `manifest_sha256_hex`, `plugin.yaml` has to match.
- (agents) **There is no agent for MIPS and for 32-bit FreeBSD any more**
  (`linux/mips`, `mipsle`, `mips64`, `mips64le` and `freebsd/386`); v2.0.0-rc.1
  had them. One that is installed keeps running and stays connected, but gets
  no new version: the server offers no upgrade for it, and the page of its host
  says "no agent v2.0.0 for linux/mips". The install script says the same and
  installs nothing.
- (security, server) **Passwords in stored audit results are masked at the
  upgrade.** When the new server first starts, it masks the passwords in
  command lines in the stored results of the configuration audit; this cannot
  be undone. The findings, their places and times stay. Backups made before
  the upgrade still contain the passwords.
- (cli) `platypus-cli plugin install --server` takes only `https://`, because the
  access token goes along; `http://` still works for this machine itself. A
  redirect away from https is not followed.
- (plugins) `platypus-cli plugin sign` and `plugin verify` need `--manifest
  plugin.yaml`, and `--comment` is gone (#568). The server verifies the
  signature of a plugin before it sends it to an agent, and leaves out
  system plugins that fail. `task plugins:stage` stops when the system key
  is missing; `-- --new-key` makes one.
- (plugins) Plugins signed before that, over the wasm only, are not installed
  any more (`manifest_not_signed`), also not as an upgrade or to go back to an
  earlier version. Those already on a host keep running. Sign your own plugins,
  and those in `<data-dir>/system-plugins/`, again before you upgrade the
  server (#568).
- (server) **Reading files on hosts now needs the role operator** (#570). The
  upgrade takes `files:read` from the built-in viewer role, so a viewer no
  longer lists, previews or downloads files, or sees transfers: not in the
  web UI, the API or MCP, and not with a token. Host details, alerts and
  reports stay. Roles you made and tokens are not changed: a custom role
  that names `files:read` still gives it, and a token that names it works
  only as far as its owner's role allows. To undo it, give `files:read`
  back to viewer under *Admin → Access control*. See
  [reading files](docs/permissions.md#reading-files).
- (server, agents) **The mesh is gone** (#595), with its settings, its port
  option and its search of the local network. No host used it: every agent has
  its own link to the server. For one more release the agent takes `--peers`
  and the `--mesh-*` options and ignores them.
- (server) `--mesh-project` (`PLATYPUS_MESH_PROJECT`) is now called
  `--server-cert-project` (`PLATYPUS_SERVER_CERT_PROJECT`): it chooses the
  project whose CA signs the server's own certificate. The old name works for
  one more release (#595).
- (api) `GET /projects/{pid}/topology/links/{a}/{b}/stats` is gone, and
  `GET /projects/{pid}/topology` has no `mesh_enabled` and no counters of its
  links any more; they were always empty. `topology/traffic` has the traffic
  (#595).
- (plugins) **A plugin index whose builds are on another internal host needs
  that address in `--allow-internal-address`.** Builds on the index's own host
  and at public addresses need nothing. An index that is a file may list
  files in its directory. An index is at most 16 MiB. See
  [publishing an index](docs/plugins/USERS.md).

- (agents) **An agent whose host is not recorded waits for approval.** It
  appears as a pending host under its agent ID: approve or reject it. An
  enrollment whose host cannot be recorded fails.

- (plugins) What a plugin with limited capabilities may do is narrower
  ([plugin security](docs/plugins/SECURITY.md)); the plugins that come with
  Platypus work as before:
  - A glob in `exec.commands` or `process.commands` has to match the
    program that a link leads to as well. List a command that is a link
    to elsewhere by its own path.
  - A command it runs gets no variables of the dynamic loader or of shell
    startup (`LD_*`, `DYLD_*`, `BASH_ENV`, ...), and in `PATH` only the
    system's directories.
  - `fs.read` opens no FIFOs, sockets or devices (`not_regular_file`), and
    a link that leads nowhere is a missing file.
  - Its key-value store holds 1024 keys and 64 MiB (`store_full`).
  - One instance has at most 128 processes, and 128 connections and
    listeners, open at a time (`too_many_open_handles`).

- (server) A request body has a limit: 1 MiB, or what `--max-request-size`
  says, 16 KiB for the sign-in routes
  (`auth/login`, `auth/bootstrap`, `auth/token`), 96 MiB for a plugin sent
  to one or many hosts, none for a file written to a host. A larger one is
  a 413 `too_large`. A client has 30 seconds to send a body, except a plugin
  or a file; after that the answer is a 408 with the new code
  `request_timeout`. The time an answer takes is not limited, except for the
  download of the agent (`/v1/artifacts/...`): it ends when the client takes
  nothing for a minute, or is slower than 16 KiB a second on the whole.

- (plugins) **Calling a plugin by id and method** (`bulk/plugin_call`,
  resumable jobs, their schedules) needs, for a system plugin, the
  permission of the matching operation beside `rpc:invoke`: `hosts:exec`
  for `exec` and `unit_action`, `files:*` for the file methods,
  `hosts:scan` for scans and audits, `inventory:read` for the pending
  updates of `sys-pkg-linux`. The inventory collectors,
  `show_unit` and `changed_files` are refused; use the inventory operations. So is a method the
  server does not know. Cron commands, scheduled tasks and sudo rules are
  masked without `inventory:secrets` and by a `masked` policy, which now
  also covers the system log and the arguments of the processes behind
  listening ports. A method whose answer is masked cannot run as a job.
  The builtin roles keep every view; a custom role with `rpc:invoke` needs
  `hosts:exec` to start and stop services and `hosts:scan` to run the audit
  in the background, and so does a token. A schedule whose creator lacks
  the permission is disabled when it next fires. The activity row names the
  plugin and method, and calls that run a command, control a service or
  touch files are recorded as that (`command.exec.bulk`,
  `service.control.bulk`, `file.delete.bulk`). See
  [permissions](docs/permissions.md#calling-a-plugin-by-id-and-method).

- (agent) One agent per data directory. Two agents with one identity cut
  each other's link for ever, so terminals closed a few seconds after
  opening. **A second agent started with the same data directory now exits
  with code 1** and names the running one, also when that is an older agent
  (Linux). Running the install command on a host with a running agent
  therefore changes nothing: stop the agent first to replace it by hand or
  to move it to another server. An agent whose certificate expired can
  still be recovered with an install command alone. See
  [one agent per data directory](docs/agent-link.md#one-agent-per-data-directory).

- (api) Every error of the REST API is now JSON of one shape,
  `{"error": "text for people", "code": "stable_code"}` (#547); some
  codes add fields. Read `code`: the text may change. The [guide](docs/api.md)
  lists the codes and says what stays stable. What changes for a script:
  - The file, transfer, command and bulk routes answered errors as plain
    text, and a few 404s had no body.
  - A feature that this server is not set up for is always 503 with the
    code `not_configured`; some routes said 501. Do not retry it, though
    many HTTP libraries retry every 503.
  - An error that the plugin manager of an agent reports is 502, not
    500. 424 is gone: a marketplace entry without a publisher key is 502,
    a system bundle without one 503. A manifest that is too large to
    inspect is 413, not 400.
  - The text of a 500 no longer says what failed inside the server; its
    log does.
  - Changing a user that does not exist is 404 also when the request
    changes nothing (was 500).
  - A 429 says in `Retry-After` how many seconds to wait.
  - A browser tab opened before the upgrade may show the JSON of a failed
    upload, download or cancel until it is reloaded.
  - The `events` of one enrollment token and of one install link (#546)
    have names like all other answers: `client_ip`, not `ClientIP`. Those of
    a token are activity entries as in the activity list.

- (server) After a restart, a server with many hosts no longer loses what
  it collects from them on connect (#561). It now does that for 8 hosts at
  a time and the others wait for their turn, so with 1,000 hosts the
  inventory can take some minutes to be complete.

- (server) With SQLite, writes wait in line instead of giving up after 5
  seconds under load, and the log file beside the database
  (`platypus.db-wal`) stays small (#561). With 1,000 new hosts it grew to
  7.7 GB before the server was stopped; now to 25 MB.

- (agent) An agent whose server is away tries again at least every 20 seconds
  instead of every minute (#561), so hosts are back sooner after an upgrade
  that takes long. Agents of older versions stay as they are.
- (server) Searching the environment variables of many hosts for something
  that few have takes half the time (#561).
- (server) With SQLite, a server opens at most 30 database connections, as
  with PostgreSQL (#561). With 1,000 hosts it needs about 350 MB of memory
  after a restart instead of 890 MB.
- (server) With many hosts on SQLite, every request took about 2 s once every
  20 s after a restart of the server (#561): all hosts reported at the same
  moment. Their reports are now spread.
- (server) A server opens at most 30 connections to PostgreSQL (#561); set
  `--database-max-connections` to change it. Before, there was no limit, and
  many hosts connecting at once could use up all that the database allows.

- (ui) The host list is one table (#530); the card view and its
  preference are gone. It searches, filters (status, tags, OS, agent
  version, machine type) and sorts on the server, keeps all of that in
  the URL, lets you choose the columns (egress IP and machine ID are
  hidden until chosen) and stacks its rows on phones. Hosts waiting for
  approval are in a band above it, and a filtered list no longer hides
  them. Ticked hosts get the bulk actions; "Select all N hosts" covers
  every page. Install commands still waiting for an agent are listed
  under *Enrollment* only.

- (ui) Every other list uses the same table (#530): rows sort by their
  column headers, search, filters and order are in the URL, a list that
  is not loaded whole says so in its count, and phones get stacked rows.
  What changes: *Sessions* shows every session, newest first, not only
  the live ones (choose **Status: Live**); *Events* shows all time, not
  the last 7 days, with the details beneath the row instead of in a side
  sheet; *Recordings* is a table with its preview under **Details**;
  security findings load more instead of paging; the plugin views of a
  host read the whole answer (up to 5000 rows, and say so beyond that)
  and search it in the browser; *Logs* are newest first; a role opens by
  its name.

- (ui) Bulk tasks have a list, *Activity → Tasks*, and a page each
  (#533). Running a command, upgrading agents and installing or upgrading
  a plugin on many hosts now leads to that page at once instead of
  waiting in a dialog; it shows every host's outcome and output, cancels
  what has not started, retries failed and offline hosts (unknown ones
  only when ticked) and approves scope changes; hosts that wait for one
  read **Needs approval**, not failed. The status bar shows what
  runs. **A bulk plugin upgrade is confirmed in a normal dialog**, no
  longer by typing the number of hosts; a command still is. Bulk actions
  a role may not use are no longer shown. For the API:
  `GET .../bulk_tasks` takes several kinds (`kind=exec,agent_upgrade`),
  and `GET .../bulk_tasks/:id/hosts` has each command's `exit_code` and
  the first 200 bytes of its `output`. A host state in `state` and in
  the `states` of a retry may be narrowed by a code:
  `failed:needs_approval`, or `failed:!needs_approval` for the others.

- (hosts) `GET /api/v1/projects/:pid/hosts` takes `q`, `status`, `os`,
  `machine_type`, `agent` (`outdated`), `sort` (`hostname`, `os`,
  `last_seen`, `cpu`, `memory`) and `desc` (#530). An unknown `status`,
  `agent` or `sort` is a 400. **Cursors of the host list taken before the
  upgrade are refused with 400**: start the walk again. New:
  `GET /api/v1/projects/:pid/hosts/filters` (`hosts:read`), the filter
  values in use with their counts, and
  `POST /api/v1/projects/:pid/hosts/bulk/tags` (`hosts:annotate`), which
  adds or removes one tag on up to 500 hosts, all or none (audit
  `host.tag.bulk`). See [hosts](docs/hosts.md).

- (plugins) Plugin upgrades and rollbacks (#475). New routes:
  `GET /api/v1/projects/:pid/plugins/updates` (`plugins:read`, paged:
  installed versions per plugin and key, the newest marketplace
  version signed by the same key, semver-compared, and hosts behind),
  `POST .../agents/:agent_id/plugins/:plugin_id/upgrade_preview`
  (`plugins:read`), `POST .../plugins/:plugin_id/upgrade` (audit
  `plugin.upgrade`) and `POST /api/v1/projects/:pid/agents/bulk/upgrade_plugin`
  (audit `plugin.upgrade.bulk`). An upgrade keeps the host's grants the
  new version still requests. **An install over an installed plugin
  that widens its scope** (a new granted family, new paths, commands or
  hosts, another publisher key, or an agent that does not report the
  installed scope) **is now refused with 409
  `scope_change_needs_approval`** carrying the change, unless the
  request sets `confirm_scope_change` (bulk calls also `scope_digest`,
  the digest of the reviewed change). This applies to the existing
  install routes too. System plugins are exempt; a reconcile that widens
  one records `plugin.system.scope_widened`. Bulk install rows can now
  be `needs_approval` and gain `from_version` / `scope_change`. The
  server snapshots each host's installed plugins (`host_plugins`,
  migration 000069) whenever it lists them.

- (plugins) The server now vets the publisher key of every plugin
  install before it reaches an agent (#475). **Fresh deployments
  refuse plugins signed by an unknown publisher**: only the system
  key, the keys the marketplace index lists for a plugin, and keys a
  server admin trusted (`admin:settings`, new routes
  `GET/PUT/DELETE /api/v1/plugins/publishers[/:key_id]`, audit actions
  `plugin.publisher.trust` / `.untrust`) are accepted; anything else
  answers 409 `publisher_not_trusted` with the `key_id`. A deployment
  that already has projects or hosts keeps allowing unknown publishers
  (migration 000068 seeds the new setting
  `plugins.allow_unknown_publishers` to true); turn it off once the
  keys in use are trusted. Keys of plugins already on agents are
  recorded, untrusted, and those plugins keep running. Installs whose
  manifest `signature.key_id` does not name the key sent with them are
  now a 400, and a key id the server already knows with another key is
  a 409 `publisher_key_conflict` instead of an agent-side failure.
  Install activity rows gain `publisher_key_id` and
  `publisher_status`. `GET .../agents/:agent_id/plugins` rows gain
  `declared_scopes`, the installed manifest's requested capabilities
  with their scope (absent from older agents).

- (api) Every REST list that grows with the data is now paged and
  capped (#518), like sessions, recordings, scans and the activity
  log: `?limit=` (default 50, at most 200; a larger value is lowered,
  a negative or non-numeric one is a 400) and `?cursor=` (the
  `next_cursor` of the previous page, absent on the last; a cursor
  that does not decode is a 400). Paging is keyset in SQL, so a walk
  returns every row once even while rows are added. This covers
  `GET /api/v1/projects/:pid/hosts` (hostname order; the response
  gains `next_cursor` and `total`, and each page has its own ETag),
  `hosts/archived`, the transfer lists (`/transfers`,
  `hosts/:hid/transfers`, global `/api/v1/transfers`; their default
  drops from 200 to 50 and a bad `limit` is now a 400 instead of
  ignored), issued certificates (`certs`; `active=false` lists revoked
  and expired ones too), enrollment tokens (`pat-tokens`) and install
  links (`install-artifacts`; `include_inactive=true` lists expired
  ones too).
  These used to return every row; a client that needs them all
  follows `next_cursor`. Topology link and machine history are thinned
  server-side to 500 points by default and at most 2000 (`max`),
  for REST as for MCP. The web UI walks the host pages it needs and
  shows lists in steps with "Show more" / "Load more".
- (api) `POST /api/v1/projects/:pid/agents/bulk/exec` is now bounded
  for every caller (#502): at most 500 `agent_ids` (more is a 400, as
  for `bulk/sys_info`, `bulk/plugin_call` and an upgrade batch of
  `POST .../agent_upgrades`, counted after removing duplicates);
  `timeout_ms` defaults to 30000 and is lowered to at most 300000
  (5 min); and each host's `stdout` and `stderr` are clipped to 16 KiB,
  with new row fields `stdout_truncated`, `stderr_truncated`,
  `stdout_bytes` and `stderr_bytes` (full sizes). REST callers used to
  get no timeout and the full output. The `command.exec.bulk` activity
  row now also records `timeout_ms` and the outcome counts `ok`
  (exit 0), `nonzero`, `failed` and `offline`.
- (agents) Agent certificates now last 90 days instead of 30, set by
  the new server option `--agent-cert-ttl` / `PLATYPUS_AGENT_CERT_TTL`
  (default `2160h`, at least `1h`; enrollment and renewal both use
  it), and agents renew them on their own (see Changes). Agents
  enrolled with v2.0.0-rc.1 hold 30-day certificates and cannot
  renew: upgrade them (self-upgrade or reinstall) before their
  certificates expire, about 30 days after enrollment, or re-run the
  install command once they have.
- (security) Revoking an agent certificate revokes every unrevoked
  certificate of the same agent and key in the project (its renewals)
  and closes the links proved by any of them, on whichever replica
  holds them. The audit row lists the extra serials (`serials`).

- (security) A host is never moved to another agent because that agent
  reports its machine id or fingerprint. An agent enrolling with the
  identifiers of a host bound to another agent (approved, pending,
  rejected or archived) gets a new host of its own, always pending,
  even with an auto-approving token, marked as conflicting with that
  host (`conflict_host_id`, `conflict_field` on host responses; logged
  as `hosts.identity_conflict`). It used to take the existing host's
  row over, approval included. A machine that reinstalls its agent
  therefore no longer slips back into its old host: an admin approves
  the newcomer as a new host, or replaces the old host
  (`POST /api/v1/projects/:pid/hosts/:hid/replace` with
  `{"replace_host_id"}`, operation `replace_host`, `hosts:manage`,
  audited as `host.replace`), which moves the new agent onto the old
  host's row (id, name, tags and history stay), removes the pending
  row, revokes the old agent's certificates and closes its link. The
  web UI shows the conflict on the pending host and asks which when
  Approve is clicked. An archived host is no longer un-archived by
  another agent; its own agent still un-archives it. A link let in
  before its agent had a host row closes when its first refresh
  records the agent on an unapproved row. Migration 000062 adds the two
  columns. See docs/agent-link.md, "Host records and approval".

- (security) Agents only self-upgrade to a strictly newer version
  (semver, pre-release aware: `v2.0.0-rc.2` > `rc.1`, `v2.0.0` >
  `rc.N`); an older or equal manifest fails with `version_not_newer`,
  an unparseable version with `version_invalid`. Dev builds
  (`-dev`) may reinstall the same version. There is no downgrade
  path: reinstall the agent to go back.
- (security) The `@reboot` command an install-script agent persists
  (`~/.platypus/agent/reboot-command`, installed into
  `/etc/cron.d/platypus-agent` by the cron-reboot plugin) now runs a
  local binary instead of downloading the latest one with curl (with
  `-k` after an insecure install). The agent copies its binary to
  `~/.platypus/agent/bin/platypus-agent` (0700) before removing the
  temporary download; self-upgrade replaces that copy and a detached
  agent re-executes it in place. The first start of an agent with this
  release rewrites an old reboot command and removes
  `reboot-ca.crt`; the next connect refreshes the cron file. The
  local copy cannot run at boot where the home directory is mounted
  `noexec`.
- (security) Install scripts (POSIX and PowerShell) check the
  downloaded agent against the sha256 the live manifest lists and
  refuse to run it on a mismatch or when none is listed (the POSIX
  script needs `sha256sum`, `shasum`, `sha256` or `openssl`). The
  insecure-download option still only affects the bootstrap download
  and is no longer passed to the agent.
- (security) Agents pin plugin publisher keys: the system publisher
  key is compiled in, other key ids are trusted on first use, and an
  install presenting a different key for a known key id fails with
  `publisher_key_conflict`. The server refuses to start with a
  `<data-dir>/system-plugins` override signed by a key other than the
  built-in system key unless `--system-plugins-custom-key`
  (`PLATYPUS_SYSTEM_PLUGINS_CUSTOM_KEY`) is set. See
  docs/plugins/SECURITY.md and docs/agent-link.md.
- (security) The REST server trusts no proxy by default:
  `c.ClientIP()` is the TCP peer, and `X-Forwarded-For` / `X-Real-IP`
  are honoured only from proxies named by `--trusted-proxy`
  (`PLATYPUS_TRUSTED_PROXIES`); a range that trusts every address is
  refused at startup. That client address feeds the login throttle,
  audit rows, enrollment-redeem context and agent-link logs, so a
  deployment behind a proxy needs this set for correct IPs. The Helm
  chart sets `server.trustedProxies: auto` (the private ranges when an
  Ingress/HTTPRoute is enabled, nothing otherwise); Compose passes
  `PLATYPUS_TRUSTED_PROXIES` through. Login also gets a per-username
  backoff independent of the client address: after 10 consecutive
  failures the username locks for 30s, doubling per further failure to
  15 minutes; a success clears it and a streak is forgotten a day
  after its last failure.
- (security) The legacy secret exchange `POST /api/v1/auth/token`
  answers 410 Gone once any user exists, and the tokens it issued stop
  working at that point. While still available (first run only) its
  tokens now expire after an hour instead of living until restart, and
  the secret is compared in constant time. The server deletes
  `<data-dir>/bootstrap.secret` as soon as the first admin is created
  rather than on the next start. Clients still on this endpoint must
  move to `/api/v1/auth/login` or a personal access token.
- (security) An admin password reset now revokes the user's personal
  access tokens as well as their sessions. A self-service password
  change keeps tokens by default and takes `revoke_tokens` to revoke
  them too (a checkbox on the account page). Audit rows for both carry
  `sessions_revoked` and `tokens_revoked` counts.
- (security) The first admin is created atomically: bootstrap inserts
  it with a single `INSERT ... WHERE NOT EXISTS` in a write
  transaction (`Users().CreateFirst`), which holds the write lock on
  SQLite and PostgreSQL, so concurrent bootstraps can no longer each
  create an admin — a loser answers 409 like a late one.
- (security) Changing a project's members now also requires the caller
  to hold every permission of the target member's current role (a new
  `GrantRef.MemberRole`, resolved in the call's project), so a member
  manager cannot demote or remove someone who holds more than it does.
  Removing or demoting a project's last admin (a member whose role
  holds `projects:settings`) is refused with 409; the check and the
  write share one write transaction, so concurrent changes cannot
  strip every admin. Builtin project admins hold every permission and
  keep managing any member while another admin remains.
- (security) Deleting a user is refused with 409 when that user is a
  project's last admin (holds `projects:settings` through their role
  where no other member does). `project_members.user_id` is
  `ON DELETE CASCADE`, so without this a user delete could strip a
  project's last admin even though changing that member directly is
  refused; the check and the delete now share one write transaction.
  Reassign the project's admin (or delete the project) first.
- (security) Revoking an issued certificate, or rejecting or archiving
  a host, now closes the matching live agent links instead of leaving
  them up until the agent next reconnects. The link handler records
  each live link's credential (agent, project, certificate serial);
  `revoke_issued_cert`, `reject_host` and `archive_host` close the
  affected links locally and tell other replicas over a new
  `agent.revoked` cluster-bus event (beside `agent.registered`). As a
  backstop every replica re-checks its live links every 2 minutes and
  drops any whose certificate is revoked or no longer on record, or
  whose host is rejected or archived. Natural certificate expiry is
  still left to the next connect.
- (security) Every response carries a `Content-Security-Policy` that
  allows only the server's own scripts and forbids framing, plus
  `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: same-origin` (the swagger UI keeps the one inline
  script it needs). Host file reads (`fs/read`, ranged or not) and
  recording downloads are always sent with
  `Content-Disposition: attachment`, so they no longer render inline
  in the browser.
- (security) Mesh peers are chained to the mesh project's CA only (not
  every project's CA) and run the agent link's issued/not-revoked
  check (`authn.AgentVerifier`, shared through `VerifyMeshPeer`) on
  every peer, inbound and outbound, via a new `mesh.Config.VerifyPeer`
  hook. A mesh handler without a trusted CA now refuses every peer
  instead of falling back to the system roots.
- (security) A replica node refuses a cluster secret shorter than 32
  bytes (`cluster.MinSecret`), matching the `--cluster` config check,
  so the replica channel cannot be started with a weak secret. The
  Helm chart binds the channel to the pod IP (off the main Service,
  with a NetworkPolicy that admits only the other replicas); the
  configuration reference and the multi-replica, Kubernetes and
  Compose guides say to bind `--replica-listen` to a private
  interface.
- (security, plugins) The keys that a plugin index lists are trusted only
  while that index is the configured one, and *Stop trusting* a publisher also
  holds for the plugins the index lists. After you turn an index off or change
  it, or stop trusting an author, new installs and upgrades of that author's
  plugins need an admin to trust the key; installed ones run on. The first
  start with this version fetches the index anew if another one was
  configured before.
- (security, plugins) Plugin ids under `com.platypus.` are reserved for the
  plugins that come with Platypus. A build with such an id and another key is
  not installed, an index entry like it is ignored, and on a host that has
  one the built-in plugin takes its place. Give your own plugins an id of
  their own. An override with `--system-plugins-custom-key` works as before.

### Added

- (plugins) The server can use the official plugin directory (#552), a signed
  list of reviewed plugins by other people. The directory is not open yet, so
  nothing is offered in this version. Your own plugin index may be signed as
  well, and the Marketplace page says whether it is. The addresses in it may
  be relative.
- (plugins) An index can withdraw a version of a plugin (#552). The overview,
  the list of hosts and the host's Plugins tab show who runs it and why it was
  withdrawn, with a button to remove it. Nothing is removed by itself.
- (cli, server, agent, ui) **Port forwarding** (#491): reach a service in a
  host's network from your own computer, for example a database, with
  `platypus-cli forward`: `-L` for one target, `-D` for a SOCKS proxy. You sign
  in with a one-time code from *Port forwarding* on the page of the host, or
  with an access token that names the scope `tunnels:open`. See
  [port forwarding](docs/port-forwarding.md).
  - Nothing can be reached until an administrator turns it on under *Admin →
    Settings → Port forwarding*, and a project turns it on and lists the
    targets under *Settings → Port forwarding*. Then everyone with the new
    permission `tunnels:open` can open tunnels to all of them: the roles
    operator and admin, and custom roles with all other permissions of admin.
  - A wide address range in that list can include the cloud's metadata address,
    and with it the credentials of cloud machines.
  - The agents have to be upgraded. One that is started with
    `--no-forwarding` never forwards; the Windows service keeps the option.
  - The activity log has each tunnel and its targets, not what was sent.
  - A tunnel takes at most 96 MiB of the server's memory; one whose client
    does not close its connections ends. The other limits are settings
    (`tunnels.*`).
- (inventory) **Problems of all hosts in one list** (#581): *Inventory →
  Problems* has a row for each thing that is broken, such as a RAID without a
  disk, and says on how many hosts nothing is known. A known problem can be
  marked as expected, on one host or on all; it then opens no alert. *Needs
  attention* of the Overview names the worst one, and *Info* of a host shows its
  own. The API
  has it under `/api/v1/projects/{pid}/problems`, MCP as `list_problems`. See
  [problems](docs/host-inventory.md#problems).
- (agent, server, ui) What uses the space of a file system (#582): *Disk
  space* of a host, also through the API and MCP. The agent reads the names and
  sizes of all files when somebody asks for it: largest directories and files, deleted files
  that are still open and by which service, places known to grow, and
  directories with the most entries. It runs at the lowest priority, can be
  cancelled, and the last result per file system is kept. Needs `files:read`,
  Linux and an updated agent. See [disk space](docs/hosts.md#disk-space).
- (inventory) The *Hardware* view shows the health of disks (SMART): the
  disk's own judgement, temperature, wear and error counters, or why they are
  not known (#584). Six new checks, such as `disk_failing` and
  `disk_unreadable_sectors`; the rule *Host health* opens alerts for the
  critical and high ones. It needs `smartctl` 7.0 or newer and an agent that
  runs as root. **The hardware plugin asks for a new permission**, to run
  `smartctl`; it has one fixed command, which leaves sleeping disks asleep.
  Not verified on a physical disk. See
  [disk health](docs/host-inventory.md#disk-health).
- (inventory) The *Hardware* view shows arrays: RAIDs of the kernel (md),
  Btrfs with several devices and ZFS pools, with missing disks and the progress
  of a rebuild, and the temperature of NVMe disks (#584). Three new checks:
  a pool without a device, a rebuild, a disk above its limit. Hardware is now
  collected every hour with the logins (`inventory.access_interval_hours`), no
  longer once a day. Needs `sys-hardware-linux` 1.1.0; with an older one the
  view says what is not collected. Tested with emulated disks only.
- (inventory, alerts) **Failed and restarting services** (#583): the server
  looks at the services and timers of connected Linux hosts every 5 minutes.
  *Services* of a host shows those that failed or keep restarting on top, with
  since when, why, and their last log lines, and *Inventory → Problems* lists
  those of all hosts. The new alert rule *Failed service* is on; what has failed
  when a host is first collected opens no alert. A service that failed and ran again between two
  collections is not seen. The setting `inventory.services_interval_minutes`
  changes the interval, `0` turns it off. The API has
  `/hosts/{hid}/services`, MCP `get_host_services`, `list_host_services` and
  `refresh_host_services`. Needs `sys-systemd-linux` 1.1.0. See
  [services](docs/host-inventory.md#services).
- (inventory, alerts) **Backup checks** (#585): say where the backups of your
  hosts are, and Platypus looks every hour whether the newest is there, how old it
  is and how large. *Inventory → Backups* has the checks of a project and how
  they went on all hosts, *Backups* of a host its own. Paths with `*`,
  directories, restic, Borg and systemd units can be checked; no file is opened and no
  password is asked for. It says that a file is there, not that it can be
  restored. The new alert rule *Backup problem* is on, and also alerts
  at the first look of a new check. The setting
  `inventory.backup_history_retention_days` limits how long sizes and times
  are kept (default: for ever). The API has `/hosts/{hid}/backups` and
  `/inventory/backup-checks`, MCP five tools such as `get_host_backups` and `list_backup_checks`.
  Needs `sys-files-read` 1.2.0. See [backups](docs/host-inventory.md#backups).
- (plugins) `sys-systemd-linux` 1.1.0 reports the state of every service and
  timer: failed and why, how often it was restarted, and how and when its last
  run ended (#583). Commands and environments of services are not read, as they
  may hold passwords. On hosts with OpenRC it runs one more program,
  `rc-status`.
- (plugins) `sys-files-read` 1.2.0 finds the newest files that match a path
  like `/backup/db/*.sql.gz`, with size and time, for checks of backups (#585).
  It opens none of them and needs no new permission. A directory with more than
  100,000 entries is reported as not checked.
- (enrollment) The install dialog also offers `fetch` for FreeBSD and `ftp` for
  OpenBSD and NetBSD, which have none of the other tools at first (#489).
- (web) The web UI is in Chinese as well as English. It starts in the language
  of the browser, or of the system in the desktop app. It can be changed on the
  login page and under *Preferences*, and the choice is remembered. Security
  findings are explained in Chinese as well, with what to do about them, and so
  are alerts and the reasons of inspections from this version on. Errors that
  only say what went wrong, without a code for it, stay in English, and so do
  messages to channels.
- (website) The Platforms page is now called Compatibility, at the same
  address, and also exists in Chinese. New tables say which systems and
  processors there are programs for and how far they were tested, and which
  versions of the agent and the server work together (#489).
- (inventory) Machines on the networks of your hosts, and which of them have
  no agent (#490). Linux hosts report whom their kernel knows on their own
  networks; nothing is sent into the network. Off by default, because the list
  holds devices of people too: switch it on under *Settings → Data collection*.
  *Inventory → Network machines* shows the project's list, where a machine can
  be marked as expected, with a note; each host has a *Neighbours* view. A host
  of another project is shown only as known to this server.
  `inventory.neighbours_retention_days` deletes machines not seen for that
  long (default 0: never). Hosts need an updated agent.
- (agent) Agents report the MACs and addresses of all network cards, not only
  of the main one, and the server uses them to recognise its own hosts (#490).
- (website) A browser set to Chinese gets the Chinese page of an address that
  exists in both languages. The language button is remembered in the browser
  and decides from then on (#493).
- (website) The language button opens the other language at the section that
  was being read, not at the top of the page.
- (website) The plugin directory and the pages of the plugins in Chinese, and a
  search on Chinese pages that lists Chinese pages first and marks English
  ones (#493).
- (docs) Twelve guides in Chinese: Docker Compose, Kubernetes, upgrading,
  hardening, permissions, hosts, alerts, notifications, MCP, the terminal, file
  transfers and the host report. A page whose English is newer says so (#493).
- (website) "Just have a look", in English and Chinese: the server and three
  demo hosts in containers, from one file (`deploy/compose/demo/compose.yaml`),
  removed with one command. The hosts hold invented mistakes to find (#493).
- (website) A quick start page in English and Chinese, with its own item in
  the navigation: three steps for Linux, macOS, Windows, Docker, Docker
  Compose and Helm. The system that the browser reports is chosen first. A
  throwaway container can be the first host (#493).
- (website) The first page shows the project's figures on GitHub in the
  first screen, read during the build, and further down comments of users
  about version 1. Its button leads to the quick start (#493).
- (website) The first page shows the contributors and the sponsors with their
  pictures, fetched during the build. The sponsor page has three levels, for 5,
  25 and 100 USD a month, and the past sponsors (#493).
- (website) A features page in English and Chinese, with its own item in the
  navigation. The first page is shorter: six screens of the web UI, comments
  as cards with pictures, contributors and sponsors (#493).
- (docs) [Install](docs/install.md): one page, in English and Chinese, with
  the shortest commands for one file, Docker, Docker Compose and Helm. For
  Compose one downloaded file is enough
  (`deploy/compose/quick/compose.yaml`) (#493).
- (website) A download page in English and Chinese lists every program of
  the newest release with size and sha256, and says how to check a
  download. A sponsor page links to Open Collective and lists other ways to
  help (#493).
- (website) A changelog page in English and Chinese: a summary of each
  version, what to do when upgrading, the full list and an Atom feed (#493).
- (website) Each mark of the platform table says since which version the
  feature is there, what the last test saw, or why there is none (#551).
- (sdk) A Python client for the REST API, in [`sdk/python`](sdk/python/README.md):
  every operation, paging, errors by code, retries that respect
  `Retry-After`, and waiting for bulk tasks. It is under the Apache License
  2.0. Build it with `scripts/task build -- python`; it comes to PyPI as
  `platypus-client` with v2.1.0 (#548).
- (hosts) The [timeline of a host](docs/host-timeline.md) in the API and for
  AI agents (`list_host_timeline`): changes, logins, commands, connections,
  alerts and what people did through Platypus, by time, each with its own
  permission and masking (#468). On the page of the host, **Timeline** has
  taken the places of *Changes* and *Sessions*; old links still work. The upgrade
  builds four indexes, a few seconds per million rows. A *load more* of the
  activity log that was open during the upgrade fails once.
- (inventory) **After a suspicious login the server collects that host
  sooner. This is on by default** (#469). While an alert *Login after failed
  attempts* is open, autostart, containers and command history of its host are
  collected at once and then every hour, until 24 hours after the last such
  login or until someone acknowledges the alert. The alert says so. It only
  reads what is read daily anyway; turn it off with the rule or with the
  collection policy of a project or host.
- (docs) [Collect more after an alert](docs/alert-webhook.md#collect-more-after-an-alert): a complete
  program that receives alerts and uses the API (#469).
- (files) An upload can be continued after the page was reloaded: choose the
  file again, and only what is missing is sent (#565). Uploads can be paused,
  and the transfers list says what each one waits for. See
  [transfers](docs/transfers.md).
- (inventory) The **Environment** and **Command history** views for macOS and
  Windows hosts (#462). Their collectors are installed from the view and have
  not been tried on real hosts yet.
- (inventory) **Updates & trust** on the page of a Linux host shows how many
  updates and security updates it misses, how old that answer is, whether it
  updates by itself or needs a restart, its package repositories, and the keys
  it trusts with their fingerprints (#451). For apt, dnf, yum, zypper, pacman
  and apk. Nothing is refreshed or installed, and what is not known is not
  shown as none. Findings: security updates pending, old lists, repositories
  that are not signed, use plain HTTP or can be changed by others, and a
  needed restart. New: three routes under `hosts/{hid}/package-audit`, the MCP
  tools `get_`, `list_` and `refresh_host_package_audit`, and the switch
  `package_audit` in the collection policy, on by default. Migration 000096.
  See [updates and package trust](docs/host-inventory.md#updates-and-package-trust).
- (inventory) **Check files** in *Updates & trust* finds programs and libraries
  that differ from what their package installed (#476). It reads every installed
  file, so it runs only when someone asks. What it finds is a medium finding,
  `package_audit.files_changed`, which stays until a check finds nothing. New
  route: `POST hosts/{hid}/package-audit/check-files`. Inspections can judge
  the last check (`changed_files`). See
  [changed programs and libraries](docs/host-inventory.md#changed-programs-and-libraries).
- (docs) [What is new since 2.0.0-rc.1](docs/whats-new.md): what to know
  before an upgrade, and the new features with links to their guides. The
  pictures in the docs show the current web UI (#493).
- (plugins) The signature of a plugin covers `plugin.yaml` too, so nobody can
  change its permissions, id or version after signing: the CLI, the server
  and the agent refuse such a plugin (`manifest_changed`) (#568).
- (server) Inspections: a named set of checks for the hosts of a project,
  over the REST API and, read-only, MCP (#470). Each run stores the result
  per host and check and compares it with the run before. It judges data the
  server has already, so it also covers offline hosts; what the data does not
  say is `unknown`, not passed. Runs are kept forever unless
  `inspections.retention_days` is set. **Security → Inspections** sets them
  up, runs them and shows for each run which hosts failed which check and what
  changed since the run before, with all results as CSV. They can run every
  day or once a week, at a time in the time zone you choose; runs missed while
  the server was down are made up by one. Notification channels can be told
  when one ends, or only when something newly fails. Starting runs is rate
  limited per user, as collecting an inventory is (429). The checks include
  hardware, pending security updates and where packages come from. Migrations
  000095 and 000098. See [inspections](docs/inspections.md).
- (alerts) Alert channels can also be told of other events (#549): a host
  waits for approval or is approved, a bulk task ends, a terminal is opened,
  a plugin is installed or upgraded, an enrollment token is created. Each is
  chosen per channel and off at first. The JSON of a webhook has a `version`
  now. Migration 000091. See [alerts](docs/alerts.md#other-events).
- (terminal) `sz` and `rz` (package `lrzsz` on the host) move files between
  a host and the browser from the web terminal (#488). `sz` needs the
  permission `files:read`, `rz` needs `files:write`. Each file shows in
  *Transfers* and in the activity log; a recording keeps its name and size,
  not its content. Files must be smaller than 4 GiB. It does not work on
  Windows hosts, nor inside `tmux` or `screen`. See
  [sending files with rz and sz](docs/terminal.md#sending-files-with-rz-and-sz).
- (inventory, ui) **Windows hosts show their missing updates** (#590), under
  *Updates & trust* as on Linux: title, KB number and severity of each, when
  Windows last searched and last installed something, automatic updates, the
  WSUS server, and whether the host waits for a restart, with the same findings
  and alerts. It shows what Windows found by itself and never makes it search.
  The new plugin `sys-pkg-audit-windows` is installed on every Windows host. See
  [updates of Windows](docs/inventory/software.md#updates-of-windows).
- (security, agent, ui) **Security checks for Windows hosts** (#591), under
  *Findings*: Defender, the firewall, remote desktop, SMBv1, the members of
  Administrators, the guest account, automatic logon, User Account Control, and
  BitLocker on portable devices, each finding with what it means and what to do.
  They only read. The new plugin `sys-security-windows` is installed on every
  Windows host. An older agent there cannot run the checks, and the page says
  so. See
  [security checks on Windows](docs/hosts.md#security-checks-on-windows).

### Changed

- (server, web) **Installing a plugin shows every command, path and address it
  asks for**, from the marketplace or from files, on one host and on many. Only
  the files that were shown are installed: if the marketplace gives others by
  then, the server refuses with `build_changed`.
- (web) The form for a plugin's settings in the enrollment wizard no longer
  offers project secrets, because a plugin never received their value; the API
  for project secrets stays as it is.
- (alerts) The rule *Host health* is on, unless somebody edited it, and opens
  an alert for each thing: a second RAID that loses a disk is a second alert.
  Open alerts of the rule end at the next collection; what they were about is
  under *Inventory → Problems* and opens no new alert (#581).
- (agents) **Agents are no longer packed with `upx`.** Those on the release
  page of v2.0.0-rc.1 were, for Linux and Windows on most processors; those in
  the server image were not. Such an agent now starts in a few milliseconds
  instead of half a second, and uses about 20 MB less memory
  that cannot be paged out (measured on amd64). The file has about 25 MB instead
  of 7. The server compresses it on the way to 11 MB for an upgrade and for an
  installation with `curl`; `wget`, PowerShell and the tools of the BSDs
  download all of it. An upgrade may now download for 30 minutes instead of 10.
- (web) Bookmarks and links with a filter for the kind or the state of
  scheduled tasks, the exposure of ports, the status of users or mounted file
  systems no longer match: the address now has a code in place of the English
  word. Set the filter again.
- (api) Alerts and inspection results have their texts by code as well
  (`texts`, `reason_text`), for clients in other languages. Title, detail and
  reason stay as they were.
- (ui, agent) **The files of a Windows host open on its drives**: letter, name
  of the volume, and how full each is. A click opens the drive, *Up* leads back
  to them, and a link to a path still opens that path. The names of the volumes
  need the new agent. See [Windows hosts](docs/hosts.md#windows-hosts).
- (ui) The pages of a Windows host leave out what Windows does not have:
  permissions such as `rwxr-xr-x`, UID, GID and sudoers, the load, the fstab,
  pseudo file systems, and columns that were always empty. *Mounts* is gone
  there, as *Disks* lists the same drives, and also the volumes that have a
  folder instead of a letter.
- (ui) On a slow line, a first visit shows its page before the fonts are
  there, and the host list is asked for earlier: it is there after 4.7 s in
  place of 5.5 (#562).
- (ui) Tables with more than 200 rows draw only the ones in view, so a list of
  1,000 hosts answers a click at once. Ctrl+F, Ctrl+A and printing still get
  every row (#562).
- (server) **The first start after this upgrade takes longer; do not stop the
  server meanwhile** (#560). It builds smaller indexes for the login events:
  3 to 8 minutes on SQLite and about 1 minute on PostgreSQL with 1,000 hosts
  and a year of data. It answers nothing until then, and starts from the
  beginning if it is stopped. The database is then about 2 GB
  smaller, of 13 to 16. A SQLite file keeps its size, but new data
  fills the free space. The Compose file and the Helm chart now wait
  30 minutes for a start; raise `start_period` in a Compose file of your own.
  Migration 000102. See
  [upgrading](docs/upgrading.md#migrations-that-take-long).
- (server) Exports of logins, shell history and environment variables need much
  less memory on the server, above all when several people export at once
  (#561).
- (ui) The web UI loads two to three times faster on a slow line: the terminal,
  forms and charts load when they are needed (#562).
- (ui) Large host lists react faster, and need much less work while many hosts
  reconnect (#562).
- (ui) The topology is new: the server, and below it a card for each host in
  even columns, always at the same place, with its state, latency, CPU and
  memory use, and a thicker line while much is copied to or from it. When not
  all fit, one card counts the rest; a large fleet no longer freezes the page
  (#562).
- (link) File transfers no longer slow down terminals on the same host, and a
  single transfer over a long distance is up to five times as fast. Both need
  the new version on the server and the agent.
- (plugins) The list of upgradable packages no longer makes dnf go online, and
  says how old the package lists are (#451).
- (server) The web UI is sent compressed, so the first visit takes about half
  the time on a slow line (#562). A proxy that did this can go on doing so.
- (agent) The agent needs far less memory (#562): it unloads a plugin that
  nobody used for 5 minutes and collects garbage earlier (`GOGC` 50, unless
  you set it). The first use after that takes about 0.1 s longer. A plugin
  with `max_instances: 1` stays loaded. It keeps 8 plugins loaded at most,
  and new agents need about 3 s of CPU less for their first connect.
- (server) Collected data travels compressed (#562), about a sixth of the size
  for logins, when server and agent are both up to date. A host that takes
  longer than a minute to collect from on connect is no longer collected
  from twice at once.
- (plugins) The process list of a host with 2,000 processes takes 0.8 s
  instead of 5 s, and the config audit a third of its memory (#562).
- (ui) A refresh button in the top bar, on every page: it loads all that
  the page shows again, says how old it is, and keeps filters, scroll
  position, selection, unsaved input and terminals. On *Inventory* it
  repeats the search, which is audited. It replaces the refresh buttons
  of the lists, the overview, the host's menu, its live views and its
  file browser (F5 still works there). The marketplace's button, which
  fetches the index from its source, is now called **Sync index**. See
  [refreshing a page](docs/hosts.md#refreshing-a-page).

- (auth) With `--cluster` the replicas count wrong passwords together, in
  the database, so the limits for sign-in and for changing the password
  hold for the whole deployment. A single server counts in memory as
  before (#505). See
  [wrong passwords](docs/design/multi-replica.md#wrong-passwords-505).

### Fixed

- (agents) The install command for Linux, macOS and BSD works when `TMPDIR`
  contains spaces, backslashes or line breaks. The download failed, or the
  script said that the checksum of the agent was wrong.
- (agent) **Cancelling one request no longer disconnects the host.** If a
  request was cancelled at the moment it was sent, for example by closing the
  page, the agent dropped its whole connection: open terminals and transfers of
  that host ended, and other requests failed until it was back. It happened
  mostly with several servers. Upgrade the agents for this.
- (server) During an upgrade with several servers, a request for a host that was
  just connecting to its new server could fail with "agent not connected".
- (server) **A project that ever had a connected host can be deleted** (it
  answered 500). Its hosts and recordings go, with their files, and its agents
  are disconnected; the activity log stays. The project whose CA signs the
  server's own certificate, usually *Default*, cannot be deleted (409).
- (web) A terminal that is open when its project is deleted says so. It said that
  the connection was lost, and to try again once the host is online.
- (web) A page that is open when its project or host is deleted, or when you lose
  access to the project, says so within seconds. It went on showing the last
  values, with the host online.
- (web, api) The settings of the project that cannot be deleted say so and why:
  its button is off. `GET /projects` marks it with `signs_server_certificate`.
- (server) The server starts when *Default* was deleted, which `--listen-plain`
  allows, and another project took its slug. *Default* comes back at every
  start, now with the next free slug, such as `default-2`.
- (plugins) *Packages*, reports and comparisons of Debian and Ubuntu hosts no
  longer list packages that were removed but left their configuration files
  ("rc" in `dpkg -l`) as installed.
- (cli) `platypus-cli forward` says where it listens only once the tunnel is
  ready. A program that connected at once could be refused with "there is no
  tunnel at the moment".
- (web, server) The web UI works in Safari's engine: the server asked every
  browser for a certificate, which none has, and the page could not reach
  it. In Firefox, a file that changed while it was uploaded arrived as a
  mix of the old and the new one, and was said to be done; the upload now stops
  and says so.
- (web) More works with the keyboard and by touch. Closing a dialog goes back
  to what opened it, and acknowledging an alert to the next one; the files of a
  host and the list of servers can be used without a mouse; a finger scrolls the
  terminal and opens a file, and a long press shows the file's menu. Every page
  has its own title.
- (web) Long names of roles no longer make the members page wider than a phone.
- (web) A terminal opened from a menu, such as *Open in terminal here* on a
  folder, has the keyboard at once.
- (agent) **A terminal no longer ends after one hour**, also while you type in
  it, and a folder download, or an upload that adds to a file, no longer after
  ten minutes. They last as long as you use them. Many open terminals or
  downloads no longer keep other work on the same host waiting, such as
  running a command or listing a folder, and up to 15 terminals can be open on
  a host at a time (it was 4). When the connection to the server is lost, the
  agent ends what still ran for it. Upgrade the agents for this.
- (server) **A terminal in which nothing happens stays open behind a proxy.**
  Many proxies close a connection that is quiet for a minute, and the shell
  ended with it. The server now sends something every 30 seconds. When your
  computer sleeps or is offline for more than five minutes, the terminal ends
  as if you had closed its tab. For what must go on meanwhile, use `tmux` on the
  host.
- (web) *Clear filters* clears all of them. While the page was busy, a filter
  could come back, or one set right after typing in the search could be lost.
- (web) *Load more* in a list always loads the next page. A live update at the
  same moment ended the loading before, without a word, and a click during an
  update ended that.
- (web) "1 entries" and other counts of one are singular, and the defaults
  under *Preferences* no longer say "columns: {}".
- (enrollment) The install commands with `curl` and `wget` work in zsh, the
  shell of macOS, for a server with a self-signed certificate. zsh stopped with
  "no matches found" because the address was not quoted. With the command of
  a server of v2.0.0-rc.1, put the address in single quotes yourself:
  `curl ... -k 'https://...?download_tls=insecure' | sh`.
- (agent) The install script refuses ARMv5 and older with a clear message. It
  installed the agent for ARMv6, which stops there with "Illegal instruction"
  (#489).
- (web) In Chinese, the search on the Security page finds the Chinese titles
  too. The API takes `finding_id` with `q` for it.
- (security) What to do about a finding now says first how not to lock
  yourself out or lose data: the default of a firewall, logins and keys of
  sshd, sudo, containers that are created again, a new disk in a RAID. For
  Arch it names `pacman -Syu`, as `pacman -Sy` alone can break the system.
- (install, agent) **On Windows the agent is a service** (#589): run as
  administrator, the install command makes it the service `platypus-agent`,
  which starts with Windows, is restarted when it fails, and upgrades itself.
  Without administrator rights it runs until its window closes, and the command
  says so. An agent that was started by hand becomes a service, as the same
  host, when you stop it and run a new install command as administrator. One
  command removes everything. See
  [as a Windows service](docs/agent-link.md#as-a-windows-service).
- (agent) Every line of the agent's own log has its `agent_id` once it is
  enrolled. It was missing.
- (security, plugins) Findings that were wrong are corrected: the names of
  the tokens of GitHub Apps and of old Slack tokens, X11 forwarding (it is the
  user's display that is at risk, not the host's), `kernel.kptr_restrict`, the
  age of kernel 5.10, and `mysql_config_editor`. App-level tokens of Slack
  (`xapp-`) are found. Needs `sys-security` 3.1.2 and `sys-config-audit`
  3.2.1.
- (deps, plugins) `sha2` 0.11 in `sys-files-read`, `sys-logins-linux` 1.1.1 and
  `sys-ssh-audit-linux` 1.0.3. Hashes and fingerprints stay the same.
- (install, agent, ui) **Windows works again.** The agent was tried on Windows
  Server 2022 for the first time in long, and this was broken there:
  - The install command failed against a server with a certificate of its own,
    and the download of the agent took minutes behind a progress bar.
  - The agent refused `sys-info`, `sys-files-read`, `sys-files-write`,
    `sys-security` and `sys-config-audit`, so there was no file browser and no
    machine ID. The last two are not installed on Windows any more and have no
    page there: they look at Linux paths only. The file browser also could not handle paths of a drive, and
    neither could its trash.
  - Host details such as the boot time and the user stayed those of the
    enrollment (on macOS too).
  - An upload with a wrong checksum was not deleted.
  - The scheduled tasks were empty when one of them had failed
    (`sys-tasks-windows` 1.0.3), the firewall rules took minutes
    (`sys-firewall-windows` 1.0.2), and files in a downloaded folder had the
    whole path as their name (`sys-files-read` 1.1.1).
- (plugins) The Windows plugins that ask PowerShell also work when the agent
  was started from PowerShell 7, which hands its module path on:
  `sys-env-windows` and `sys-log-windows` 1.1.1, `sys-tasks-windows` 1.0.4,
  `sys-firewall-windows` 1.0.3, and 1.0.2 of `sys-disk-windows`,
  `sys-mounts-windows`, `sys-net-windows`, `sys-pkg-windows`,
  `sys-procs-windows`, `sys-services-windows` and `sys-users-windows`.
- (plugins) On Windows, starting and stopping a service with a `$` in its name
  works, such as `MSSQL$SQLEXPRESS`, and so does a search of the log with a
  typographic quote.
- (plugins) On Windows, a service is started and stopped by its exact name, and
  an unknown name is an error (`sys-services-windows` 1.0.2). A search of the
  log with a date that cannot be read says so (`sys-log-windows` 1.1.1). The
  packages of a host without internet are listed (`sys-pkg-windows` 1.0.2).
- (agent) A command on Windows that ends with an exit code over 2147483647 has
  its output and the code, as a negative number, in place of an error.
- (server, install) The install commands and scripts quote unusual characters
  in an address.
- (plugins, ui) Commands in what to do about a finding or a failed service quote
  unusual characters in the name of a file or service. For a name with control
  characters the text says how to type the command. Needs `sys-config-audit`
  3.2.2 and `sys-security` 3.1.3.
- (api, server) An install link or an enrollment preset with a server address
  that has no port, or one that is no number from 1 to 65535, is refused.
- (ui) *Open terminal here* works in PowerShell and `cmd`, with the right quotes
  and the command run at once.
- (ui) *Open terminal here* writes the folder for the shell that started, also
  when that is `cmd` in place of PowerShell. A folder whose name has control
  characters, or that the shell has no quotes for, opens the terminal in the
  usual folder, and the page says so. Such names are not copied either.
- (ui) The form for an install link fills in the port, 443, when it takes the
  address you signed in at.
- (agent, install) On Windows the agent restricts its data directory to
  SYSTEM, the administrators and its own user, and the install script also
  checks the host name in the server's certificate.
- (api, ui) A command on many hosts runs through `cmd /c` on Windows hosts and
  `sh -c` on the others. In the API that is `"shell": true` with the line as
  `command`; `sh` with `-c` still works as before.
- (agent) A command that is stopped at its time limit says so, and the
  processes it started end with it.
- (api, ui) Folders are no longer offered as a zip archive, which no agent
  could make. `POST …/fs/archive` answers 400 for it instead of 502.
- (ui) A long-running job of a plugin that waits for its host to come back
  online is shown as waiting, is followed and can be cancelled; it looked as if
  it had ended.
- (ui) The marketplace, and the network security and package audits of a host,
  no longer break on a plugin without capabilities, a socket without a known
  program or a repository without addresses or keys.
- (api) The answer to creating a project has its `log_forward_level`, `warn`; it
  was empty.
- (sdk) Ten types of the Python client shared their name with another one,
  which replaced them. Now a list is called after what it holds:
  `AlertView` is one alert, `ReportListAlertView` the alerts of a report.
- (security, plugins, server) Passwords in command lines are masked before
  they leave the host. The server masks them again when it receives a result,
  for hosts with an earlier version of the plugin, and a `masked` inventory
  policy masks more of them. Needs `sys-config-audit` 3.2.0.
- (plugins) The configuration audit finds passwords, keys and tokens in more
  notations: `"PASSWORD": "..."`, `DB_PASSWORD=...`, names with a prefix and
  values without quotes. Placeholders, variables and example files are not
  reported. A long command line with characters of several bytes no longer
  ends the audit. Needs `sys-config-audit` 3.2.0.
- (plugins) The security scan reports a file once where `/sbin` or `/bin` is a
  link. Needs `sys-security` 3.1.1.
- (api, server) A security scan or configuration audit that could not run is
  an error (`plugin_not_installed` right after a host came online) and is not
  stored; it was a result without findings, so that the host looked clean.
- (agent, plugins) **Folders with more than 20,000 files in one directory were
  downloaded incompletely**, without an error, and counted wrong. Either a new
  agent or `sys-files-read` 1.1.0 fixes it. The new agent also fixes seven
  other plugins, which stopped after 2,000 entries of a directory: the list
  and the number of processes, the security scan, the configuration audit,
  users and cron. With an agent from before, process lists stop at about
  2,000 processes and the scans at 2,000 entries of a directory: upgrade the
  agents.
- (agent, server) A folder download says what is missing. Files and folders that
  cannot be read were left out or filled with zeros without a word. Now the
  transfer says "incomplete" with the first of them, and
  `PLATYPUS-INCOMPLETE.txt` in the archive lists them. The page says so after
  the download, until somebody closes the message. Names of 100 bytes and
  more are no longer cut, files of 8 GiB and more, or that become shorter
  meanwhile, no longer break the archive, and links to folders are kept as
  links. Needs `sys-files-read` 1.1.0.
- (agent) The agent compiles for 32-bit systems again: linux and windows on
  386, freebsd/386, linux on arm, mips and mipsle. `task build:targets`, run
  by CI, compiles every program for every platform in `.goreleaser.yaml`;
  `task check` does it for four of them (#489).
- (agent) Agents built by `scripts/release-publish.sh` run on ARMv6 machines
  too, such as the first Raspberry Pi; they ended there with "illegal
  instruction". They also report their version instead of `v0.0.0-dev` (#489).
- (agent) The install script works on a new OpenBSD or NetBSD, which have only
  `ftp` to download with, and OpenBSD no `base64`. On NetBSD the certificate of
  a server with an IP address instead of a name is not accepted;
  give the server a name, or install curl first (#489).
- (server) When the server has no agents to offer, the error says that it has to
  be restarted after agents were put into `<data-dir>/releases` (#489).
- (agent) `/dev/pts` on NetBSD, and other file systems of the BSDs that take no
  space, are no longer shown as full disks (#489).
- (api) The API description shows the output of bulk commands and the payload
  of bulk plugin calls as base64 text, and some stored JSON as JSON, not as
  lists of numbers. The answers are the same as before (#548).
- (docs) The README no longer links to the old Python SDK, which was made for
  version 1 (#548).
- (build) `scripts/task build VERSION=v2.0.0 -- go` uses the version; before,
  only the environment variable worked (#548).
- (inventory) Under a `masked` policy, a search of the command history does
  not look into what is masked: that of a host, of a project and of the
  timeline. The search of a project no longer says how many commands matched
  only there; `withheld` counts those of archived hosts.
- (ui, server) A terminal in a small pane tells the shell its real size.
  Below 10 rows or 40 columns full-screen programs were drawn for a larger
  one.
- (plugins, server) A collection takes successful logins and sudo first when
  sshd's log has more than fits (#562). Failed logins that are left out are
  read later, as before. Needs `sys-logins-linux` 1.1.0.
- (ui) After an update of the server, an open page whose code is gone loads
  again and says why. With open terminals, running transfers or unsaved
  changes it stays, and says what a reload would cost (#562).
- (ui) Taking back the last tick in the host list no longer jumps to its top
  (#562).
- (ui) The link panel of the topology no longer shows rates that were always
  0 B/s (#562).
- (server, agent) **An agent can upgrade itself.** It never could: it asked
  for its new binary by a path that the server did not have, and the server
  answered with the web UI, so every upgrade failed (`sha256_mismatch`).
  The server now also takes the path that agents of v2.0.0-rc.1 ask for, and
  a new agent asks in a way that older servers know. Unknown paths below
  `/v1/` are a 404 in JSON, and an agent that gets a web page or a wrong
  number of bytes says so (`artifact_not_a_binary`, `size_mismatch`). A
  download that takes more than 10 seconds is no longer cut when the
  binaries come from S3 or, the first time, from GitHub.
- (server) **After an upgrade with Docker Compose the server offered the old
  agent**: no upgrade for the hosts, and the old agent for new ones. The
  image had its agents in the data directory, which Docker copies into the
  volume once. They are outside of it now, and agents in the data directory
  or the bucket are passed over when they are of a release before the
  server's (`agent_releases_outdated` in the log). See
  [which agents the server offers](docs/upgrading.md#which-agents-the-server-offers).
- (server) A server in a container offered agents for six platforms only.
  The others come from the GitHub release of its version now.
- (agent, server) **A host kept showing the version it was enrolled with**
  after its agent was upgraded, and stayed in the list of outdated ones: the
  agent did not name its version when the server asked. It does now, also
  while its plugins are not running.
- (server) An agent of `v2.0.0-rc.1` counted as up to date when the server
  offered `v2.0.0-rc.2`. Server, agent and plugins compare versions in the
  same way now.
- (agent) **An upgrade could take a host offline**: an agent started by
  hand in a terminal, or as a container, ended after it had replaced its
  binary, and nothing started the new one. Every agent goes on as the new
  binary by itself now, and keeps the old one if the new one does not run on
  the host. On Windows only the service can do that; other agents refuse the upgrade. See
  [self-upgrade](docs/agent-link.md#reboot-persistence-and-self-upgrade).
- (agent) An enrolled agent started without `--server` tried to reach a
  server without a name for ever, although its help says that it needs none.
  It remembers the server it was connected to now, and says so if it knows
  none.
- (web, docs) **Agents of `v2.0.0-rc.1` need one command on their host**
  within 30 days of their enrolment; most cannot upgrade themselves. The
  upgrade dialogs and [upgrading](https://github.com/WangYihang/Platypus/blob/v2.2.0/docs/upgrading.md#agents-of-v200-rc1) name
  it.
- (server) An enrollment that failed on the server used up the install
  token, so that the host could not try again. The token stays valid now,
  for 20 failures an hour; the uses of further ones count.
- (server) Fetching the agent from the release goes on when the one who asked
  for it leaves, so the next one gets it. A download that failed is tried
  again after 5 seconds, then after twice as long each time, at most 5
  minutes.
- (agent) An agent whose server came back under another address gives the old
  one up after 20 seconds. It waited until the system did, for minutes, and
  without end for a server that took the connection and said nothing.
- (agent) The install command says when the agent will not come back after a
  reboot: without cron, not as root, or not on Linux. See
  [as a systemd service](docs/agent-link.md#as-a-systemd-service).
- (server) Without `--external-addr`, the setup link and the install commands
  named port 9443 also when `--listen` had another one. They take the address
  of `--listen` now.
- (web) **Reinstall** for an agent that has the newest version always failed:
  agents refuse their own version and older ones. The button is gone, and
  **Upgrade** is offered only for a newer version. `rc.10` counts as newer
  than `rc.9` there and in the list of plugin versions.
- (server) No warning and no activity entry `plugin.system.scope_widened` when
  nothing is known to have changed, and a failing mDNS search logs one error
  instead of one every 30 seconds.
- (inventory) A masked policy also masks secrets in PowerShell commands, and
  in `--env NAME=value`.
- (inventory) Letters beyond ASCII in zsh history were damaged. Stored
  commands are corrected at the next collection, with
  `sys-command-history-linux` 1.1.1 (#462).
- (inventory) The macOS environment collector asked `ps` the wrong way for the
  variables of processes. The Windows history has PowerShell commands over
  several lines as one entry and no longer lists profile scripts (#462).
- (api) `GET .../fs/stat` answers 404 for a path that does not exist, no
  longer 502.
- (terminal) Keys typed just before a file-transfer header appears in the
  output are no longer lost (#488).
- (ui) **Live updates stopped after a lost connection** until the page was
  loaded again: the state of hosts, alerts and transfers no longer changed by
  itself. The page now connects again.
- (inventory) **Command history stored old commands again** when a shell at
  its size limit dropped the first lines of its history file (#572). They
  got a new "first seen" and the table grew with each collection. Commands
  are now recognised by their order. Copies that are already stored are not
  collected any more and expire after `inventory.history_retention_days`
  (180); the first one goes on.
- (files) **Uploading a file over 256 KiB with the Upload button, or saving
  one in the editor, kept only its last piece** (#567). Files now arrive
  whole, and success is reported only when the host confirms every byte.
  Files over about 11 MiB were cut on upload; upgraded agents take them, and
  for older agents a file over 10 MiB is refused before the existing file is
  touched. `append` on `/fs/write` and `/fs/upload` overwrote the start of
  the file: it adds to the end now, and is refused with 501 on older agents.
  The button named the file on the host "1", "2", ... in place of its name.
- (files) The end of an upload could close the body of the request that came
  next, which then failed with "invalid Read on closed Body".
- (files) **Large downloads and archives could end early and still be shown
  as done** (#571). Downloads of any size work, also with older agents; one
  that is not complete fails in the browser and in the list of transfers.
  Archives of more than about 70 MiB need an upgraded agent. Aborted
  downloads no longer block file listings on that host for minutes.
- (files) A download that is cut off because its server restarts for an
  upgrade now says so in *Transfers*, as an upload does (#488).

- (server) A start no longer deletes `cert.pem` and `key.pem` that you put in
  the data directory. Before, they were removed and replaced by the server's
  own certificate unless they also named `localhost`, `127.0.0.1` and `::1`,
  which no public CA does. **If you installed your own certificate, check that
  the server still uses it (`ingress_tls_cert_fingerprint` in the log); if
  not, put both files back from your copy, or have the certificate issued
  again.** Renewed files are now used within a minute, without a restart
  (#558).

- (server) The server renews its own TLS certificate, which lasts 30 days, 10
  days before its end. Before, it expired, and agents could not reconnect.
  Browsers ask to accept the new one; agents notice nothing (#558).

- (release) `task release:snapshot` works when the geo databases cannot be
  downloaded (#558).

- (agent) The output of commands on Windows hosts whose code page is not
  UTF-8 is readable (#492).

- (recordings) Terminal recordings keep characters that arrive in two parts
  (#492).

- (api) A NUL or a byte that is not UTF-8 in the path or the query is a 400
  on every route, and so is an unknown `cursor` on the activity log. The
  server's log says why the server failed (`cause`).

- (storage) The SQLite files (`platypus.db`, `-wal`, `-shm`) are readable by
  the server's user only (`0600`): new ones, and at start existing ones that
  the server owns. It logs a warning when the data directory is open to
  every user. A backup job that read them through the group has to run as
  the server's user or root.

- (inventory) The warnings of one collection are kept up to 4 MiB, and why a
  collection failed or is incomplete up to 400 bytes, on one line.
- (activity log) The CSV export puts a quote before a cell that a
  spreadsheet would take for a formula, as the inventory exports do.

- (hosts) A host is offline as soon as its agent's last link closes, not
  up to a minute later, and everything says so at once: the host's page,
  whose badge read *Online* beside a banner saying *Offline*, the host
  list and its filters, the overview, the topology, REST and MCP.
  `online` has this meaning in every answer. Notifications, webhooks and
  the offline alert keep their timing. See
  [online or offline](docs/agent-link.md#online-or-offline).

- (ui) A click right after opening *Activity*, *Alerts*, *Settings* or
  another page that forwards to its first tab is no longer lost: when the
  forwarding came late, on a slow computer, it took you back to the page
  you had just left.
- (files) When an upload would replace a file through a symbolic link, the
  question says that it is a link and names the file that will change. It
  needs an updated agent. A file cannot be uploaded to a link that leads to
  no file: the upload fails and says why.
- (terminal) An open terminal, and a file transfer under way, end within
  15 seconds once the user signed out, their session or token ended, or
  they may no longer do it on that host. The terminal says so (close code
  4004, `access_ended`); an upload answers 408 `canceled` with the reason.
  An upload in parts then waits and can go on after signing in again.
  A transfer with `sz` or `rz` also ends when only `files:read` or
  `files:write` is gone, and the terminal stays open.
  See [when a terminal closes by itself](docs/terminal.md#when-a-terminal-closes-by-itself).

- (server) Failed sign-ins are also limited per address, over all user
  names: 60 a minute, except for users who signed in from there before.
  Wrong current passwords when changing the password are limited as failed
  sign-ins are. Both answer 429 with `Retry-After`.

- (server) `platypus-server install` writes the binary as root with mode
  0755, also when it already runs from there.

- (agent) A command that a plugin or a remote call runs ends its call at
  most 5 seconds after it exits or times out, also when a program it left
  in the background still holds its output.

- (plugins) `host_fs_chmod` and `host_fs_mkdir` set permission bits only
  (at most 0777), as the file API does.

- (agent) An agent runs one self-upgrade at a time; a second one fails
  with `upgrade_in_progress`.

- (install) `install.sh` checks the signature of a release with the key it
  carries, and warns when it cannot. `PLATYPUS_REQUIRE_SIGNATURE=1` makes
  it stop then.

- (helm) Grafana's sidecars read the ConfigMaps of the release's namespace
  only. For dashboards of other namespaces set `grafana.rbac.create: true`.

- (agents) A call to an agent that stays silent ends at its timeout, and
  so do its streams. An error while the server works on one host's answer
  fails that host only. A link on which the agent opens more than 8
  streams of its own is closed; agents open three. Control characters in the
  names a host reports are left out.

- (desktop) The desktop app gives only `http` and `https` links to the
  system's browser.

- (inventory) What a collector says about each log, how many accounts an SSH
  audit lists (50,000) and how much is read for one collection have a limit.
  A collection that reaches one is marked incomplete.

- (mcp) The description of every tool that returns text from hosts or
  users says that this text is data and no instructions.

- (terminal) A terminal that loses its host says why in a message, instead
  of its tab just vanishing: the connection was lost (close code 4003,
  `link_lost`), or the agent connected again and replaced it (4002,
  `agent_reconnected`). When two agents with one identity keep doing that (a
  copied machine, say), the host's page warns, `GET .../hosts/:hid` has
  `duplicate_agent`, and the server logs `link.duplicate_agent` with both
  addresses, at most every ten minutes. `link.displaced` and its metric now
  also count links replaced from another replica. See
  [when a terminal closes by itself](docs/terminal.md#when-a-terminal-closes-by-itself).

- (server) IP locations are right again. With newer ip2region databases
  every field was shown one place off: the city as the province, the ISP
  as the city and the country code as the ISP, in the web UI, the API and
  the host notifications. Databases in the older layouts still work, and
  the API has the ISO code as `country_code`. Builds now take the
  database from one pinned upstream commit and check its SHA-256, where
  they took whatever upstream had that day.

- (inventory) A masked policy now also masks a secret that is an argument of
  its own in a process command line, as in `--password x`; only
  `--password=x` was masked (#471). In recorded commands a secret after two
  flags, as in `--password --token x`, was shown.

- (users) Resetting a user's password or deleting a user now also checks
  the user's role in each of their projects, and editing a role checks
  each project where a member has it. Only a global admin makes or
  changes a global admin.
- (ui) A table's header now stays at the top of the page while its rows
  scroll. It hung below the top, with rows showing above it, on the views
  of a host and, by a few pixels, on every other page; in the file browser
  it scrolled away.
- (terminal) `clear`, `less` and editors work on hosts whose agent has no
  `TERM`, such as an agent started by systemd or in a container: a new
  terminal then gets `xterm-256color`. A `TERM` of the agent or of the
  request is kept. (#493)

- (hosts) *Processes* no longer shows its rows in the wrong order when a
  process exits while a Linux agent reads the list. The agent had counted
  it, so the page took the list for a cut one and did not sort, search or
  filter it, for one refresh. `total_count` of `GET .../processes` and
  `truncated` of the MCP tool `list_processes` are right too.
- (ui) The host's **Packages** view says when its list is cut: it shows
  the first 5 000 packages, and looked complete on a host with more. The
  search then asks the host.
- (ui) On a phone, the chosen tab of a page with many views is scrolled
  into view.
- (plugins) Plugins whose wasm is larger than about 1 MiB can now
  be installed and upgraded, on one host, in bulk and by the automatic
  system plugin sync; agents need no upgrade. The server sent the wasm in
  one frame, which holds 1 MiB, and hid the error. A transfer that breaks
  off now says so: the single routes answer 502, and in a bulk task the
  host is `failed` (`not_sent`) instead of `unknown`, since an agent
  installs only a complete build. A build above what an agent takes (wasm
  64 MiB, manifest 1 MiB, signature 8 KiB) is refused with 400 and the
  limit before anything is sent. (#534)

- (plugins) **Packages** shows the packages of an openSUSE or SLES host
  (`sys-pkg-linux` 1.1.1). The list was empty, or an error without a
  network. (#493)

- (terminal) A terminal whose agent link is cut while its server drains
  now always closes with code 1012 `connection_moved`. Sometimes the
  connection was dropped without a close frame instead, because the
  server cancelled its own read before it sent the reason (#532).

- (plugins) **Firewall** shows native nftables rules on a host that has
  iptables too (`sys-firewall-linux` 1.0.2). They were hidden, and a rule
  for some source addresses could look open to everybody. Rules that begin
  with a counter are listed, and rules below a set keep their table. Rules
  of iptables on top of nftables are now shown the way `nft` prints them.
  (#493)

- (projects) A new project now gets its certificate authority when it
  is created, in the same transaction, so agents can enroll into it
  straight away; enrolling used to fail with 500 "project CA not
  initialised". If the CA cannot be created (no CA key) the project is
  not created either and the request answers 503. A project that
  already exists without a CA gets one, owned by the `system` user,
  with its first enrollment. (#523)

- (ui) The permission `net.listen` has a name and an explanation in the
  plugin permission dialog, and full access includes it. (#493)

- (auth) A wrong current password on Account > Change password no longer
  signs you out: `PATCH /api/v1/auth/password` answers it with 403
  `current password is incorrect` (was 401 `invalid credentials`, which
  clients read as a lost session) and the form says so under the field.
  A wrong server secret when creating the first admin is reported under
  its field too, instead of "Session expired". (#531)

- (build) `scripts/task build` makes static binaries, like the releases,
  so an agent built from a checkout starts on Alpine too. (#493)

- (ui) Opening a host's page no longer opens a terminal by itself. A
  terminal is a real shell on the host, recorded and audited, so it now
  opens only from a button, a menu or the command palette. An open
  terminal still survives switching views and collapsing the drawer.
  (#524)

- (ui) Admin › Settings no longer squeezes its cards into unreadable
  strips: every setting is visible and the page scrolls. On a narrow
  screen each setting is stacked in one column. The plugin publishers
  page had the same fault. (#525)

- (ui) Several screens showed partial or wrong data as if it were
  complete. (#526)
  - Overview's session figures and charts are counted by the server:
    new `GET /api/v1/projects/:pid/sessions/stats` (`hosts:read`) with
    sessions per hour for the last 24 hours, the total, the top hosts
    and the number live now. They used to stop at the newest 200.
  - The session list loads further pages and searches on the server:
    `GET /api/v1/projects/:pid/sessions` takes `q` (session id, user,
    addresses, alias, and the host's hostname and alias).
  - Searching a host's processes asks the agent for everything it
    returns (500) instead of the shown rows, and says so when the host
    runs more.
  - Events no longer shows facet counts taken from the loaded rows; the
    Actor and Outcome filters already ask the server.
  - A host waiting for approval is marked "Pending approval", listed
    first and shown on Overview. It is no longer online: `online` in the
    host APIs, `list_hosts` filters, the online count of the server
    status and the host-online notice now need an approved host.
  - A wrong password says "Wrong username or password" next to the
    field instead of "Session expired".

- (inventory) One process whose command line alone did not fit a
  collection page (over ~400 KB) no longer stops environment
  collection: `sys-env-linux` returned an empty page at the same pid, so
  the server marked the snapshot truncated and every later process was
  missing. Such a process is now collected in full: the plugin sends it
  in chunks over several pages (a page that ends inside a process
  carries a `continuation`, sent back with the next request) and the
  server joins them before storing the snapshot. If the sequence breaks
  off (the process exited, its pid was reused or its command line
  changed between pages, or the page or 16 MiB limit was reached) the
  process is kept with what arrived and marked incomplete (new
  `cmdline_truncated`, and `environment_truncated`, shown in the
  Environment tab), the snapshot's `errors` say why, and collection
  carries on after it. The environment collection's page limit rises
  from 64 to 128 so that large processes do not crowd out the rest.
  `sys-env-linux` 1.1.0. (#511, #521)

- (inventory) Command history is now collected from every home in
  `/etc/passwd`, not only `/root` and `/home/*`: service accounts such
  as `postgres` (`/var/lib/postgresql`) or `www-data` (`/var/www`) and
  homes under `/srv` or `/opt` were skipped without a sign. What cannot
  be read (a home the agent is denied, a history file that is a symlink
  out of the scope, a file over the read limit) is listed as *Not
  collected* in the History tab, and as `warnings` in
  `GET .../inventory/status` (new column
  `host_inventory_status.last_warnings`) and in the *Collect now*
  response. `sys-command-history-linux` 1.1.0. (#512)

  **Permission change:** the plugin's `fs.read` scope changes from
  `/etc`, `/home`, `/root` to `/etc/passwd`, `/home`, `/root` plus one
  glob per standard history file name (`/**/.bash_history`,
  `/**/.psql_history`, …): in a home elsewhere it can read those files
  and nothing else. The grant (`fs.read`) is unchanged, so the server
  installs the new version on every agent after the upgrade without a
  new confirmation.

- (inventory) Under a `masked` policy, process command lines in an
  environment snapshot are now masked for callers without
  `inventory:secrets` too. They used to be masked only for callers who
  could see values, so a viewer saw `--password=…` arguments that an
  operator saw masked. (#472)

- (inventory) The `masked` policy's secret detector now masks the whole
  of a Platypus token (`pat_…`, `pst_…`, `plt_…`), its secret after the
  `.` included. It used to mask only the id, leaving the secret of, for
  example, an enrollment token on an agent's command line readable.
  (#472)

- (ui) Dialogs taller than the window now scroll inside it instead of
  running off-screen. In a 720-pixel-high window the Generate button of
  "Generate install command" could not be reached. (#510)

- (e2e) The Playwright suite passes again, and a new `e2e` workflow
  runs it. Two specs now match the "Open terminal" button by exact name,
  because the shell picker from #500 added a second button with a
  similar name. `task e2e:run` now builds the web UI into the server,
  which one spec needs. Setup fails at once if the server has no web UI.
  When a run ends, Vite is stopped with SIGTERM, so a run started right
  after no longer fails with "Found another Vite dev process". (#510)

- (ui) A terminal tab no longer loses part of its screen (the prompt
  cut to e.g. "root@deb") after another tab on the same host is opened
  and closed: a hidden terminal was fitted to a bogus ~10-column width
  and reflowed. Hidden terminals are no longer fitted. (#500)

- (hosts) `GET /api/v1/projects/:pid/hosts/by-tag` no longer lists
  archived hosts that still carry the tag. (#502)

- (desktop) The native desktop Connect flow no longer uses the legacy
  `/api/v1/auth/token` secret exchange, which the server refuses with
  410 Gone once it has been bootstrapped — so Connect failed against
  any set-up server. A profile now stores an access token (a `pat_`
  personal access token or a `pst_` session token) in the OS keychain
  and sends it as the `Authorization: Bearer` header directly; Connect
  validates it with `GET /api/v1/account/permissions` before marking
  the profile connected.

### Changes

- (files) Uploads of more than 8 MiB go on by themselves after a lost
  connection, while a host is away and after a restart of the server (#565).
  They are sent in parts that the host checks, and the file appears under its
  name only when it is whole. The button and drag and drop ask before they
  replace a file. Needs an updated agent; with an older one a file is sent as
  before.
  Migration 000089.
- (security) The security scan notices processes and kernel modules that are
  missing from one of the kernel's lists, and mounts that cover a process.
  Autostart lists libraries in `/etc/ld.so.preload`. The scan no longer
  reports `at`, Postfix and other programs that distributions install with a
  setuid or setgid bit (#476). Needs `sys-security` 3.1.0 and
  `sys-autostart-linux` 1.0.1.
- (alerts) A new kind of rule, *Out of memory* (`oom_kill`), opens an
  alert when the kernel of a Linux host ends a process for lack of memory
  (#450). **It is on by default**: turn it off under *Alerts → Rules* if you
  do not want it. *High usage* can also watch how much of the time a host
  waits for memory (`memory_pressure`). Both need an updated agent. At most
  50 services and containers of a host have an alert within 24 hours.
  Migration 000093. See [alerts](docs/alerts.md#rules).
- (hosts) *Usage* of a Linux host also shows what it waits for (#450): the
  share of the time in which something waited for CPU, memory or disk, the
  services that used most in a busy minute, and the processes the kernel
  ended for lack of memory, with their container or service. See
  [usage](docs/hosts.md#usage). The metrics route and the MCP tool
  `host_metrics` return it. It needs an updated agent, and one that runs as
  root to name the ended processes; only fields of those records leave the
  host. This adds about 0.1 GB for 1,000 hosts in 7 days.
- (inventory) Changes: what appeared, went or changed on a host between two
  collections of its inventory: programs and variables, ports, autostart,
  containers, SSH, hardware, credential files, developer tools, Git
  repositories and package sources (#453), with before and after, in the
  timeline of the host page. The first collection after the upgrade is what
  later ones are compared with. Over REST `GET hosts/{hid}/changes` and `GET
  inventory/changes` for a project, over MCP `list_host_changes` and
  `list_inventory_changes`, all with `inventory:read`; commands and serial
  numbers are masked as in their own views, and of a variable is recorded that
  its value changed, never the value. Changes are kept for 180 days and at
  most 20,000 per host (`inventory.changes_retention_days`,
  `inventory.changes_max_per_host`). Long
  names, paths and values are kept in part. See
  [changes](docs/host-inventory.md#changes).
- (inventory) **Network security is collected every hour**, no longer every 24:
  listening ports, firewall, name servers and certificates (#453). This changes
  the default of existing deployments. `inventory.access_interval_hours` now
  applies to it, so a deployment that has it at `0` collects network security
  only on connect and on demand; `inventory.schedule_interval_hours` no longer
  sets how often. Finding the program of a port costs the host much less: about
  0.4 s of CPU with 20 ports and 4,400 open files, up to 6 s before. That needs
  `sys-net-security-linux` 1.0.1; `sys-net-linux` 1.1.1 has the same search.
- (alerts) A rule for what is new on a host (`item_new`): autostart entries,
  containers and ports, or programs too (#453). It is off by default.
- (inventory) Hardware: what a Linux host is made of, its kernel modules, and
  whether hardware and kernel are in order (#449). The new plugin
  `sys-hardware-linux` starts no program; it reads the processor with its
  known weaknesses, memory and its modules, PCI and USB devices, disks,
  software RAIDs, loaded modules and the running kernel. It is installed on
  every Linux host and collected with the environment, as the new kind
  `hardware`, with a switch in the policy. *System → Hardware* shows it, with
  past starts and the kernel's warnings from the journal. Serial numbers,
  UUIDs, module parameters and the kernel command line need
  `inventory:secrets`.
  - [Checks](docs/host-inventory.md#hardware) for failing memory, a RAID
    without a disk, a pending reboot and others are about health: they are not
    among the security findings. The new alert rule *Host health*
    (`host_health`) opens alerts for them; it is off.
  - `GET /api/v1/projects/{pid}/hosts/{hid}/hardware`, `GET .../items`
    (`inventory:read`, paged) and `POST .../refresh` (`inventory:refresh`);
    MCP tools `get_host_hardware`, `list_host_hardware` and
    `refresh_host_hardware`. Audited as `inventory.hardware.view`, `.list`
    and `.refresh`. Migration 000092.
  - `sys-journald-linux` 1.1.0 returns the kernel's log on its own; with an
    older one the browser filters it.
- (inventory) File integrity: which important files of a Linux host changed, and
  what in them (#466). Accounts, `sudo`, SSH, PAM, jobs, services and package
  sources are watched every hour, and up to 50 paths an admin adds. A change is
  open until somebody accepts it or it is undone; what a package delivers is
  accepted by itself.
  - *Security & network → File integrity* on a host, *Inventory → File changes*
    for the project, *Settings → Data collection* for the list.
  - Versions up to 256 KB are kept and compared line by line, for who has
    `files:read`. The content of password files and private keys never leaves
    the host. See [file integrity](docs/host-inventory.md#file-integrity).
  - The new permission `inventory:accept` is held by operators and admins.
    The new alert rule *Watched file changed* is on, for high and worse.
  - Needs `sys-files-read` 1.1.0, and `sys-pkg-linux` 1.3.0 to tell package
    updates apart. Neither asks for a new permission.
  - Versions are kept for ever unless
    `inventory.file_versions_retention_days` is set. MCP tools
    `get_host_file_integrity`, `list_file_changes` and
    `refresh_host_file_integrity`. Migration 000105.
- (inventory) Developer tools and Git repositories of Linux hosts (#452, #448),
  from the new plugins `sys-devtools-linux` and `sys-git-repos-linux`. Both
  are installed on every Linux host and collected with the environment, as the
  new kinds `developer_tools` and `git_repositories`, each with a switch in
  the policy. No tool is started and git is not run: they read files.
  - *System → Developer tools* lists every version of language runtimes and
    tools, from packages, own directories and version managers, whose it is and
    which one is used, and copies the list as text. A version that no file says
    is unknown. See [developer tools](docs/host-inventory.md#developer-tools).
  - *System → Repositories* shows path, branch, remote and last change. No
    credential in the address of a remote leaves the host.
    [Checks](docs/host-inventory.md#git-repositories) for a credential in the
    configuration, a `.git` that everyone can write to and a repository in
    `/var/www` are security findings and open alerts. Changed files, commits
    ahead and authors are not known.
  - `GET /api/v1/projects/{pid}/hosts/{hid}/developer-tools` and
    `.../git-repositories`, each with `/items` (`inventory:read`, paged) and
    `POST .../refresh` (`inventory:refresh`); MCP tools
    `get_`, `list_` and `refresh_host_developer_tools` and
    `_host_git_repositories`. Migration 000094.
- (inventory) Network security: what can be reached on a Linux host, what
  filters it, who answers its DNS questions, and its TLS certificates
  (#477). You see which services other hosts may reach although they often
  have no login, whether the firewall closes the rest over IPv4 and IPv6, and
  which certificates are about to expire, without a scan of the network. The
  new inventory kind `network_security` is collected on connect,
  on schedule and on demand; the policy's `collect.network_security`
  switches the automatic collection (on by default, and left as it is by a
  client that does not send it). **The host looks nothing up and connects to
  nothing.** Of a file with a certificate only the first certificate leaves
  the host, never a private key; the server keeps its subject, names, issuer,
  validity, key type and signature. Findings
  ([rules](docs/host-inventory.md#network-security)) appear in the Security
  findings as `network_security.<rule>`, and new ones of high severity open
  alerts under the rule *New security finding*. The host page has a
  **Network security** view under *Security & network*. Routes:
  `GET /api/v1/projects/:pid/hosts/:hid/network-security`, `GET .../items`
  (`inventory:read`, paged) and `POST .../refresh` (`inventory:refresh`). MCP
  tools: `get_host_network_security`, `list_host_network_security`, and
  `refresh_host_network_security` with `--mcp-allow-actions`. Activity:
  `inventory.network_security.view`, `.list`, `.refresh`. Migration 000088.
  **The collector `com.platypus.sys-net-security-linux` becomes a mandatory
  system plugin**, installed on every Linux host without a confirmation. Its
  only capability is `fs.read`:
  - sockets and the programs that have them: `/proc/net/tcp`,
    `/proc/net/tcp6`, `/proc/net/udp`, `/proc/net/udp6`,
    `/proc/net/if_inet6`, `/pro?`, `/proc/*/fd`, `/proc/*/fd/*`,
    `/proc/*/status`, `/proc/*/cgroup`, `/etc/passwd` (user names);
  - the resolver: `/etc/resolv.conf`, `/run/systemd/resolve/resolv.conf`,
    `/run/systemd/resolve/stub-resolv.conf`,
    `/run/NetworkManager/resolv.conf`,
    `/run/NetworkManager/no-stub-resolv.conf`,
    `/run/resolvconf/resolv.conf`, `/run/netconfig/resolv.conf`,
    `/etc/systemd/resolved.conf`, `/etc/systemd/resolved.conf.d`;
  - certificates: `/etc/?sl`, `/etc/ssl/*.pem`, `/etc/ssl/*.crt`,
    `/etc/ssl/*.cer`, `/etc/ssl/cert?`, `/etc/ssl/certs/*.pem`,
    `/etc/ssl/certs/*.crt`, `/etc/ssl/certs/*.cer`, `/etc/pki/tls/cert?`,
    `/etc/pki/tls/certs/*.pem`, `/etc/pki/tls/certs/*.crt`,
    `/etc/pki/tls/certs/*.cer`, `/etc/nginx/ss?`, `/etc/nginx/ssl/*.pem`,
    `/etc/nginx/ssl/*.crt`, `/etc/nginx/ssl/*.cer`, `/etc/nginx/cert?`,
    `/etc/nginx/certs/*.pem`, `/etc/nginx/certs/*.crt`,
    `/etc/nginx/certs/*.cer`, `/etc/apache2/ss?`,
    `/etc/apache2/ssl/*.pem`, `/etc/apache2/ssl/*.crt`,
    `/etc/apache2/ssl/*.cer`, `/etc/httpd/ss?`, `/etc/httpd/ssl/*.pem`,
    `/etc/httpd/ssl/*.crt`, `/etc/httpd/ssl/*.cer`, `/etc/haproxy/cert?`,
    `/etc/haproxy/certs/*.pem`, `/etc/haproxy/certs/*.crt`,
    `/etc/haproxy/certs/*.cer`, `/etc/kubernetes/pk?`,
    `/etc/kubernetes/pki/*.crt`, `/etc/kubernetes/pki/etc?`,
    `/etc/kubernetes/pki/etcd/*.crt`, `/etc/letsencrypt/liv?`,
    `/etc/letsencrypt/archive/*/cert*.pem`.

  A `?` at the end stands for that directory without what is below it. A
  `.pem` file may hold a private key as well, so this scope would allow
  reading one; the collector does not report it.
- (plugins) `sys-firewall-linux` 1.0.3 has a second method, `firewall_state`:
  per address family, whether what no rule allows is dropped on its way in.
  It runs the commands it ran before. (#477)
- (inventory) Credential files: who can get at the files that tools keep
  credentials in, on a Linux host (#478). You see which keys, tokens and
  passwords other users of a host could read or replace, and can close them
  before someone does. The new inventory kind
  `credential_files` stores path, kind, owner, mode, size and age of cloud,
  cluster, registry, Git, database, GPG, mail, TLS and VPN credentials and
  `.env` files on connect, on schedule and on demand; the policy's
  `collect.credential_files` switches the automatic collection (on by
  default, and left as it is by a client that does not send it). **No
  credential file is opened**: nothing of the content is collected, not
  even a hash. Findings ([rules](docs/host-inventory.md#credential-files))
  appear in the Security findings as `credential_files.<rule>`. The host
  page has a **Credential files** view under *Security & network*. Routes:
  `GET /api/v1/projects/:pid/hosts/:hid/credential-files`, `GET .../files`
  (`inventory:read`, paged) and `POST .../refresh` (`inventory:refresh`).
  MCP tools: `get_host_credential_files`, `list_host_credential_files`, and
  `refresh_host_credential_files` with `--mcp-allow-actions`. Activity:
  `inventory.credential_files.view`, `.list`, `.refresh`. New ones of high severity open alerts
  under the rule *New security finding*. Migration 000088.
  **The collector `com.platypus.sys-credential-files-linux` becomes a
  mandatory system plugin**, installed on every Linux host without a
  confirmation. Its only capability is `fs.read`:
  - `/etc/passwd`, the only file it opens;
  - names and modes in `/home`, `/root`, `/srv`, `/opt` and `/var/www`,
    without what is below (`/hom?`, `/home/*`, `/roo?`, `/sr?`, `/op?`,
    `/var/ww?`);
  - in homes, wherever they are, `.aws/credentials`,
    `.azure/accessTokens.json`, `.azure/msal_token_cache.json`,
    `.azure/service_principal_entries.json`,
    `.config/gcloud/application_default_credentials.json`,
    `.config/gcloud/credentials.db`, `.config/gcloud/access_tokens.db`,
    `.aliyun/config.json`, `.config/doctl/config.yaml`, `.s3cfg`,
    `.config/rclone/rclone.conf`, `.boto`, `.kube/config`, `.vault-token`,
    `.terraform.d/credentials.tfrc.json`, `.terraformrc`,
    `.config/containers/auth.json`, `.pypirc`, `.cargo/credentials`,
    `.cargo/credentials.toml`, `.gem/credentials`, `.composer/auth.json`,
    `.config/composer/auth.json`, `.docker/config.json`, `.npmrc`,
    `.m2/settings.xml`, `.gradle/gradle.properties`, `.git-credentials`,
    `.config/git/credentials`, `.netrc`, `.config/gh/hosts.yml`,
    `.config/glab-cli/config.yml`, `.pgpass`, `.mylogin.cnf`, `.my.cnf`,
    `.gnupg/private-keys-v1.d/*.key`, `.gnupg/secring.gpg`, `.msmtprc`,
    and the directories on the way to them;
  - `.env` and `.env.{local,prod,production,staging,dev,development,test}`
    wherever they are (`/**/.env`);
  - of the system `/etc/kubernetes/*.conf`, `/etc/kubernetes/pki/*.key`,
    `/etc/kubernetes/pki/etcd/*.key`, `/etc/rancher/k3s/k3s.yaml`,
    `/var/lib/kubelet/config.json`, `/etc/mysql/debian.cnf`,
    `/etc/postfix/sasl_passwd`, `/etc/postfix/sasl_passwd.db`,
    `/etc/exim4/passwd.client`, `/etc/ssl/private/*`,
    `/etc/pki/tls/private/*`, `/etc/letsencrypt/archive/*/privkey*.pem`,
    `/etc/wireguard/*.conf`, `/etc/openvpn/*.key`,
    `/etc/openvpn/client/*.key`, `/etc/openvpn/server/*.key`,
    `/etc/krb5.keytab`, `/etc/NetworkManager/system-connections/*`,
    `/etc/ipsec.secrets`, `/etc/ppp/chap-secrets`, `/etc/ppp/pap-secrets`,
    and the directories on the way.

  The agent has no capability for owner and mode alone, so this scope would
  allow reading these files; the collector never asks for it.
- (plugins) `sys-autostart-linux` 1.0.1 shares how it pages and reads with
  the credential file collector and behaves as before. (#478)
- (alerts) A sixth kind of rule, *High usage* (`usage_high`), opens an alert
  when a disk, the memory or the CPU of a host is at a limit for some
  minutes, and resolves it when that is over (#553). The built-in one, disks
  at 90 % for 15 minutes, is off. See [alerts](docs/alerts.md#rules).

- (hosts) The server records what each host uses, once a minute (#553):
  CPU, memory, swap, load, network traffic and how full each file system
  is, see [usage](docs/hosts.md#usage). Minutes are kept for 7 days, then
  one average and maximum an hour for ever. `GET
  /api/v1/projects/:pid/hosts/:hid/metrics` and the MCP tool
  `host_metrics` return it. *Usage* on the host page has charts for the
  last hour, 24 hours, 7 and 30 days, and the host list has columns for
  CPU, memory and the fullest disk. **It is on by default**, for agents of this
  version on; the settings `metrics.*` change the interval (0 = off) and
  the retention, and *Settings → Data collection* switches it off for a
  project. 1,000 hosts take about 1.2 GB for 7 days on SQLite and 3 GB
  on PostgreSQL. `GET .../topology/machines/:hid/stats`, which never
  returned anything, is gone.

- (files) The file browser shows the real permissions of files and
  directories, and links as links with their target (#566). Permissions a
  host does not report are shown as a dash, and the dialog that changes them
  then starts empty instead of with `000`. Opening a link opens what it
  points to. The MCP tool `fs_list` reports directories as directories. Needs
  an updated agent and sys-files-read 1.0.5.
- (files) Changing permissions to a mode beyond 0777 is refused with 400
  (#566). Setuid, setgid and sticky were dropped before while the change was
  reported as done. The dialog says when saving removes them.
- (ui) Transfers show their current speed and the time left in the drawer, on
  the transfers page and in the detail. A transfer without bytes for
  8 seconds reads "Stalled", and one of unknown size shows its speed only.
  (#564)
- (server) The progress of a slow download no longer jumps ahead by
  megabytes and then stands still (servers on Linux). (#564)
- (website) A registry for plugins that other people submit, with a check of
  checksum, signature and permissions for each pull request
  ([guide](docs/plugins/PUBLISHING.md)). It is empty, and submissions are not
  open yet. (#552)
- (docs) The table of what each system plugin does is written from the
  plugins. (#551)
- (docs) [Hardening a server](docs/hardening.md): what the defaults do and
  what to do before the server faces an untrusted network (#558).

- (api) The [API description](docs/swagger.yaml) covers the whole API
  (#546): sign-in, tokens, users, roles, settings, hosts, files, recordings
  and the rest were missing. Every operation has a stable `operationId` for
  generated clients, its permission, its answers and its errors.

- (build) `task vulns` looks for known vulnerabilities in the Go, npm and
  Rust dependencies (osv-scanner and govulncheck); a workflow runs it
  every week. It found css-what in the website's build
  (GHSA-2xp8-p559-r942, GHSA-4x64-245j-54h4, GHSA-9j36-46c5-8qff), now
  8.1.0: only the build used it, on this repository's own files (#558).

- (build) A release, its images (`/licenses`) and the desktop packages carry
  the licence texts of the Go, npm and Rust libraries inside, in
  `THIRD_PARTY_NOTICES.md`.

- (build) A release carries `sbom.cdx.json`, the packages it is built from
  (CycloneDX), covered by the signed `checksums.txt`. Base images and
  GitHub Actions are pinned, and the binaries can be
  [built again](docs/releasing.md#build-a-release-again) (#558).

- (ui) Give a user access to chosen projects from one place (#563), see
  [permissions](docs/permissions.md#give-someone-one-project). *New user*
  takes projects and the role in each, *Users* shows and changes them
  later, and *Members* lets whoever may change the project's settings add
  an existing user by exact name. Custom roles can be given, in a project
  and globally, within what the caller holds. For the API:
  `POST /api/v1/users` takes `projects: [{project_id, role}]`, all or
  nothing; `GET /api/v1/users` has each user's `projects` and
  `other_projects`, how many more the caller cannot see;
  `POST /api/v1/projects/:pid/members` takes `username` in place of
  `user_id`, 20 at once and then one a minute per user; new are
  `GET /api/v1/projects/:pid/roles` and `GET /api/v1/users/roles`, the
  roles with `assignable`. Adding a user id that does not exist answers
  404, no longer 500.

- (ui) **The *New user* dialog starts with the global role Viewer**, no
  longer Operator (#563). By itself neither shows a project.

- (ui) The web UI asks the server what the caller may do
  (`GET /api/v1/account/access?project=<id>`) instead of comparing role
  names (#563). A custom role now gets exactly the buttons and pages of
  its permissions, and a page that is not for the caller names the
  missing permission. The file browser no longer offers changes, or takes
  dropped files, from who may only read files; the server refused them
  before.

- (docs) The old documentation site (`docs/platypus`), which described
  version 1, is removed. How to choose a terminal's shell is now in
  [docs/terminal.md](docs/terminal.md). A website for version 2 is in `website/`, not
  published yet. The icon of the Helm chart is now the one of the website;
  charts already released point to the removed file and show no icon. (#493)

- (ui) The host list shows each host's public IP with its place and ISP:
  what the agent found out for itself, else the address its link comes
  from, never a private one. *Primary IP* is now off until chosen under
  **Columns**; what you chose before stays. Host page, sessions,
  approvals and notifications write place and ISP the same way, and the
  `.PublicAddress` of a notification template is empty where a host has
  only a private address. See [hosts](docs/hosts.md#searching-filtering-and-sorting).

- (ui) An icon of the operating system stands before its name, in the host
  list, on the host page, for hosts waiting for approval and in the
  topology. A Mac reads **macOS**, not Darwin. The marks and their
  licences are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

- (ui, api, mcp) The host list and the host page show each online host's
  latency, the round trip between the server and the agent (`latency_ms`).
  The server pings the agents on the links they have, with the heartbeat
  every 20 seconds; agents need no upgrade. The list is at most about two
  minutes behind. Migration 000078 adds the column `hosts.latency_ms`.
  See [latency](docs/hosts.md#latency).

- (ui, api) *Hosts → Map*, the third view of the hosts: where they are,
  by their public addresses, on a flat map or a turning globe. Hosts in
  one place share a marker with their number and how many are online; it
  opens the list of them. Hosts without a public address or a known place
  are counted beside the map. The map and the coordinates are part of
  Platypus, so it works without internet access; places are as
  approximate as IP locations are. For the API:
  `GET /api/v1/projects/:pid/hosts/places`, and `place=` in the host list.
  See [the host map](docs/hosts.md#the-host-map).

- (ui) The project Overview shows the hosts, on the map or as the
  topology: a card below **Needs attention** with a **Map | Topology**
  switch, which the browser remembers, and a link to the full view. Only
  the one shown is loaded. The page scrolls over it; zoom with the
  buttons, with Ctrl or Cmd and the wheel, or with two fingers. The
  topology, in the card and under *Hosts*, has zoom buttons and an **Open
  a host** menu, so it can be used without a mouse. See [the project
  overview](docs/hosts.md#the-project-overview).

- (ui) *Topology* is no longer a sub-tab of *Hosts* but the other view of
  the host list: **List | Topology | Map** at the start of its toolbar. Its
  address, `/hosts/topology`, and the command palette entry stay, and the
  list keeps its filters while you look at the topology.

- (ui) An empty *Marketplace* says why: no plugin index is set up (the
  default, and there is no public one yet), with what to do instead, or
  the index could not be fetched, with the error, or it lists nothing.
  **Refresh** is offered only when there is an index. `GET
  /api/v1/marketplace/status` also answers `configured`. See
  [setting up a marketplace](docs/plugins/USERS.md#setting-up-a-marketplace).

- (ui) *Inventory* opens on what there is: Environment, Command history,
  SSH keys and Logins list their first page at once instead of waiting
  for **Search**. A list or a host chosen narrows it down at once; what is
  typed, dates and *Exact* still wait for **Search**. Opening a tab is one
  search in the activity log. `GET .../inventory/ssh-keys/search` and the
  MCP tool `search_ssh_keys` list every key of the project when neither
  `fingerprint` nor `comment` is given; they answered 400.

- (inventory) **The SSH audit and login events of connected hosts are
  collected every hour**, no longer every 24, because alerts are based on
  them (#467). The new setting `inventory.access_interval_hours` changes
  that; `inventory.schedule_interval_hours` stays for the environment and
  the command history, and its `0` still turns every scheduled collection
  off. Collections are now spread evenly over the interval, so the first
  one after an agent connects can come earlier than a full interval. The
  inventory status has `interval_seconds` per kind. Saving an SSH audit no
  longer holds SQLite's write lock while it counts the hosts that share a
  key.

- (alerts) New findings about autostart and containers open alerts (#467),
  under the existing rule *New security finding*. What is stored at the
  upgrade is the baseline and opens none. They are collected once a day by
  default, so such an alert can be a day late. After an incomplete
  collection no finding counts as gone, except that a container runtime
  which never answers does not hold back the findings of the others.

- (alerts) More kinds of alert channels: Telegram through your own bot, to
  a person, group, topic or channel (#542); group bots of WeCom and
  DingTalk (#543); email (#544); phones through ntfy, Gotify or Bark, with
  a priority that follows the severity (#545); and Discord (#545). For
  email the operator sets the mail server with `--smtp-address` and the
  other `--smtp-*` settings, and admins of a project enter up to 10
  recipients. Mails of a channel are at least 5 minutes apart, and a
  project sends at most 200 an hour (`--smtp-hourly-limit`).
  `--telegram-api-url` names a self-hosted Bot API server. See
  [the kinds](docs/alerts.md#kinds).

- (alerts) Alert channels can also be told when a host goes online or
  offline (#541). It is off for every channel until turned on; the
  server-wide Feishu bot works as before. The details of a channel list
  the messages sent to it, where a failed one can be sent again. With
  `--alert-channel-proxy` messages go through an HTTP, HTTPS or SOCKS5
  proxy, which is asked only for the hosts of known services and for the
  host names in `--allow-internal-address`.

- (alerts) Alert channels wait as long as a receiver asks for with
  `Retry-After`, at most a day (#542). An alert that is too long for a chat
  message is cut instead of left out (#543).

- (alerts) Alerts can be sent to channels (#467): Slack, Feishu / Lark or a
  webhook that gets JSON with an optional signature. Admins add them under
  *Alerts → Channels* and choose them in rules; nothing is sent before
  that. Messages name hosts, accounts, IP addresses and key fingerprints. A
  message that does not arrive is tried 8 times over about 12 hours, and
  the alert shows what became of it. That an alert is over is sent once it
  has stayed so for 10 minutes. Internal addresses are refused unless the
  server runs with the new `--allow-internal-address`, and `HTTPS_PROXY` is not
  used. See [alerts](docs/alerts.md#channels).

- (ui, mcp) Connect an AI agent from the web UI (#550): *Account → AI
  agents → Connect an AI agent* asks for the client (Claude Code, Codex,
  Cursor, VS Code, the Claude app or another) and for what it may do,
  makes the access token, and shows the configuration to copy. The page
  says when the client has connected. The list shows each agent with its
  access and last use, links to what it did, and revokes it; below is what
  the server allows (`--mcp-*`), which is still set only when it starts.
  See [MCP](docs/mcp.md).

- (alerts) Alert rules can be changed and added (#467): admins set the
  name, limits, severity and hosts (by tag) of a rule under *Alerts →
  Rules*, add rules of the same kinds, up to 50 in a project, and preview
  a rule on the stored data before saving it. New: `POST` and `DELETE
  /api/v1/projects/:pid/alert_rules`, `POST .../alert_rules/preview`, and
  more fields in `PATCH .../alert_rules/:id`.

- (alerts) Alerts in the web UI (#467): a new project tab, *Alerts*, with
  the number of open ones. It lists them with filters by state, severity,
  rule and host, links each to the page of the host it is about, and lets
  operators acknowledge one or many. *Alerts → Rules* turns the built-in
  rules on and off (admins) and says what each one watches. Open alerts
  are the first row of *Needs attention* on the Overview. The pages follow
  changes by themselves.

- (alerts) Alert rules, first part (#467): the server opens an alert when
  a host gets a new SSH key, when a login succeeds after many failed ones
  from the same address, and when a new critical or high security finding
  appears. Two more rules, many failed logins and host offline, are off.
  **Every project gets these rules with the upgrade.** What a host has
  then is only a baseline: it opens no alerts, and neither do the
  findings of new checks after a later upgrade. Also over REST
  (`/api/v1/projects/:pid/alerts` and `/alert_rules`) and MCP
  (`list_alerts`, `get_alert`, `list_alert_rules`). New permissions:
  `alerts:ack` (operators) and `alerts:manage` (admins). Alerts are kept
  forever unless `alerts.retention_days` is set. The migration builds an
  index on the login events, which takes longer on a large timeline. See
  [alerts](docs/alerts.md).

- (ui, api, mcp) Compare 2 to 10 hosts side by side (#473): tick them in
  the host list and press **Compare**, or open *Inventory → Compare*.
  Facts, tags, environment, processes, sshd settings, packages, services
  and listening ports, one section at a time, differences first, with
  search, a filter by status and an export; the link keeps all of it. A row
  with a masked value is not compared, and data that is old, incomplete or not there is said and
  never shown as a difference. Packages, services and ports are not
  collected automatically: **Read now** (`rpc:invoke`) reads them and
  stores each host's last list. New: `GET
  /api/v1/projects/:pid/inventory/compare` and `.../compare/export`
  (`inventory:read`), `POST .../compare/read`, the MCP tools
  `compare_hosts` and, with `--mcp-allow-actions`, `read_host_lists`, and
  migration 000075 (three tables). Viewers can now tick hosts in the
  list, to compare them. Every inventory export says when it is not
  complete. A server runs 2 comparisons at a time; others wait up to 10
  seconds. See
  [comparing hosts](docs/host-inventory.md#comparing-hosts).

- (ui) *Inventory* searches SSH keys (by fingerprint, or by a part of the
  comment; `inventory:read`) and logins (`inventory:history`) on every
  host of the project, beside environment and command history (#530).
  Values are masked as on the host's own view, and logins can be exported.

- (api) Lists filter and sort in the database (#530).
  `GET /api/v1/projects/:pid/sessions` takes `host_id`, `user`,
  `sort=connected_at` and `desc`; `.../recordings` takes
  `sort=started_at|duration|size` and `desc`, and its `q` also matches
  host names, aliases and operators; `.../transfers` takes `direction`
  and `q` (either path); `.../inventory/env/search` takes `cursor` and
  answers `next_cursor`; `.../hosts` takes `sort=first_seen`. An unknown
  `sort` is a 400. Rows of sessions, transfers and
  `.../security-findings` carry `host_name`. `GET .../hosts/:hid` returns
  `tags`, the true `online` and the scan summary, as the list does; the
  MCP `get_host` tool returns the tags too.
  **Recording cursors are opaque now** and those taken before the upgrade
  are refused with 400; recordings that started at the same moment are no
  longer skipped between pages.

- (api) Events say who acted (#530). Rows of `.../activities` and
  `GET /api/v1/activities` carry `actor_name`: the username of a user and
  of an API token's owner, the host's name of an agent, the ID when that
  no longer exists. It is the last column of the CSV export and a new
  field of the JSONL one. `actor_user` is still the ID, and `actor=` takes
  a username or an ID. *Events* shows and filters by the name.

- (ui) The project Overview starts with what needs attention. (#530)
  One row each, with a count over the whole project and one action:
  critical and high security findings, hosts awaiting approval, offline
  hosts, old agents and plugin updates (the last two and approvals for
  admins only). A host offline for more than 7 days leaves the list and
  is counted under *Fleet* instead. "Nothing needs attention" appears
  only when every source has answered; one that failed is named. The
  number tiles, the quick actions and the Members button are gone;
  **Enroll agent** is new there. *Recent activity* lists sessions being
  closed as well as opened, at the time that happened.
- (api) `GET /api/v1/projects/:pid/hosts/summary` counts a project's
  hosts by presence and `GET .../security-findings/summary` its critical
  and high findings, both with `hosts:read`; `sessions/stats` gains
  `recent` and `plugins/updates` gains `online_hosts_behind`. **The
  project's security findings no longer include archived hosts.** (#530)
- (ui) New navigation, host page and terminal. (#529) The header is two
  bars: server, project and host with their switchers, the search and the
  user menu; below it one row of six tabs.
  - **Moved pages.** Enrollment is under Hosts (`/hosts/enrollment`),
    pending approvals first, and a waiting host is counted on both tabs.
    Members is a section of Settings (`/settings/members`), which every
    member can now open; each section still asks for the role it needs.
    Old addresses redirect with their query. Logging in returns to the
    full address, also in a browser that did not know the server yet.
    Switching project keeps the section.
  - **Host page.** A labelled sidebar in five groups replaces the icon
    bar; on a phone it folds into one row. A host opens on Info instead of
    Files. Views that do not apply to its OS are hidden, those that lack a
    plugin say so, an unknown address says so. An offline host shows when
    it was last seen and keeps its stored data; what needs the agent is
    disabled. A pending host is approved or rejected on its page.
  - **Terminal dock.** Terminals of all hosts share one dock at the bottom.
    Ctrl+` (on macOS too) toggles it anywhere, also from inside a shell; a
    dock opened that way starts no shell. Shells survive navigation and
    collapsing, closing one asks first, and a reload opens none. The dock's
    height is remembered per browser. The Processes and Logs panels below
    the page are gone; both are views in the sidebar.
  - **Status bar.** It shows the connection, its latency and running
    transfers. Memory, CPU, goroutines, uptime, version and fleet counts
    moved to Admin → Server, for server administrators. Members who are no
    server administrators now see the transfers of the project they are in
    instead of an error.
  - **Command palette.** Ctrl/Cmd+K finds every page, host, host view and
    project, and runs "Open terminal on …" and "Enroll agent", limited to
    what the role allows.
  - Landmarks, a skip link, one page heading, a visible keyboard focus and
    no motion for those who ask for none. No page scrolls sideways at 390px.
- (hosts) **Report** on the page of a host makes one document with what the
  server has stored about it (#471): findings, alerts, SSH, logins,
  autostart, containers, processes, packages and more, each with its age
  and with what is missing. It is stored and never changes; the new view
  **Reports** lists a host's reports to open, download (HTML that prints
  well and needs nothing else, or JSON) and delete. Works for offline and
  archived hosts, whose page *Hosts → Archived* now links to. Commands and
  environment values are only in it when asked for, with secrets masked
  whatever the host's policy. A reader never sees more than the views show
  them. `reports.retention_days` limits how long reports are kept (default:
  forever). In the activity log as `host.report.*`. Migration 000079. See
  [host report](docs/host-report.md).
- (inventory) The **Network** view says who listens (#447): the process,
  user, systemd service and container behind each TCP and UDP port of a
  Linux host, with links to Services and Containers. It is read live and
  not stored; command lines follow the host's inventory policy. New:
  `GET /api/v1/projects/:pid/hosts/:hid/listeners` (`rpc:invoke`; names of
  containers need `inventory:read`) and the MCP tool `list_host_listeners`,
  only with `--mcp-allow-actions`. macOS, Windows and hosts with an older
  plugin list ports without processes. See [host
  inventory](docs/host-inventory.md#network).

- (plugins) `sys-net-linux` 1.1.0 lists UDP and the process of each socket
  (#447). Its scope is now `fs.read` on `/proc/net/{tcp,tcp6,udp,udp6}`,
  `/proc/sys/net/ipv4/ip_local_port_range`, `/pro?`, `/proc/*/fd`,
  `/proc/*/fd/*`, `/proc/*/{status,cmdline,exe,cgroup}` and `/etc/passwd`,
  and no longer all of `/proc/net`.
  The autostart, containers, cron and SSH audit collectors get a patch
  version: many reads in one collection no longer slow each other down.

- (inventory) Autostart: what starts by itself on a Linux host, and what
  sudo allows (#443). The new inventory kind `autostart` stores cron and
  at jobs, systemd units, init scripts, shell, SSH and desktop startup
  files and sudoers rules on connect, on schedule and on demand; the
  policy's `collect.autostart` switches the automatic collection (on by
  default, and left as it is by a client that does not send it). The
  text of scripts and startup files never leaves the host: only path,
  owner, mode, time, size and the numbers of suspicious lines. Commands
  are masked without `inventory:secrets`, and the search does not look
  into masked ones. Findings
  ([rules](docs/host-inventory.md#autostart)) appear in the Security
  findings as `autostart.<rule>`. The host page has an **Autostart** view
  under *Security & network*, linked both ways with *Services* and
  *Scheduled tasks*, which stay live. Routes:
  `GET /api/v1/projects/:pid/hosts/:hid/autostart`, `GET .../entries`
  (`inventory:read`, paged) and `POST .../refresh` (`inventory:refresh`).
  MCP tools: `get_host_autostart`, `list_host_autostart`, and
  `refresh_host_autostart` with `--mcp-allow-actions`; over MCP commands
  need `--mcp-allow-secret-values` too. Activity:
  `inventory.autostart.view`, `.list`, `.refresh`. Migration 000074.
  **The collector `com.platypus.sys-autostart-linux` becomes a mandatory
  system plugin**, installed on every Linux host without a confirmation.
  Its only capability is `fs.read`, on the files
  listed in `examples/plugins/system/sys-autostart-linux/plugin.yaml`:
  accounts and the homes' own modes, cron and at, systemd units, init
  scripts, sudoers, and the startup files of every home by name (such as
  `/**/.bashrc`). It runs no command.
- (inventory) Containers: the containers and images on a Linux host
  (#446). The new inventory kind `containers` stores what Docker, Podman
  and, through `crictl`, containerd and CRI-O report, with ports, mounts,
  networks and what weakens the isolation, on connect, on schedule and on
  demand; the policy's `collect.containers` switches the automatic
  collection (on by default, and left as it is by a client that does not
  send it). A runtime that is not installed, stopped or refuses the
  agent's user is reported with the reason. Environment variables are
  dropped on the host, names too, and so are the values of most labels.
  Commands are masked without `inventory:secrets`. Findings
  ([rules](docs/host-inventory.md#containers)) appear in the Security
  findings as `containers.<rule>`. The host page has a **Containers** view
  under *System*. Routes: `GET /api/v1/projects/:pid/hosts/:hid/containers`,
  `GET .../list`, `GET .../images` (`inventory:read`, the lists paged) and
  `POST .../refresh` (`inventory:refresh`). MCP tools:
  `get_host_containers`, `list_host_containers`,
  `list_host_container_images`, and `refresh_host_containers` with
  `--mcp-allow-actions`; over MCP commands need
  `--mcp-allow-secret-values` too. Activity: `inventory.containers.view`,
  `.list`, `.images`, `.refresh`. Migration 000076.
  **The collector `com.platypus.sys-containers-linux` becomes a mandatory
  system plugin**, installed on every Linux host without a confirmation.
  Its capabilities are `exec` and a narrow `fs.read`,
  and **it may run `docker`, `podman` and `crictl`**. It runs them only to
  read, with arguments that are constants in its code, followed at most by
  checked IDs. It does not start a stopped Docker, which merely connecting
  to it can do: it reads Docker's PID file and that process's name first. The agent, however, checks the command and not its arguments:
  whoever controls a runtime is root on the host if the agent runs as root
  or is in the `docker` group, so the capability is worth as much
  ([details](docs/host-inventory.md#what-the-collector-may-run)).
- (plugins) `sys-ssh-audit-linux` 1.0.1 shares how it runs a command with
  the containers collector and behaves as before. (#446)
- (plugins) `sys-cron-linux` 1.0.5 shares its crontab parser with the
  autostart collector, so the two cannot disagree about a line. (#443)
- (ui) *Files* opens at a file with `?file=<path>` in the URL: in its
  directory, selected, with the preview open. (#443)
- (ui) SSH and Logins views on the host page. (#444, #445) **SSH** shows
  the findings with their fix, the settings sshd runs with, the host keys
  and the authorized keys with their last login. **Logins** shows a summary,
  what the timeline does not cover, and the timeline with its filters. Both
  collect on demand, and label what the role or the policy hides. The
  inventory policy in Settings → Data collection covers both kinds.
- (inventory) Login timeline, server side (#445). The new
  inventory kind `auth_events` stores a host's logins, logouts, failed
  logins, sudo and su commands, boots and shutdowns from `wtmp`, `btmp`,
  the journal and `auth.log` or `secure`, on connect, on schedule and on
  demand; the policy's `collect.auth_events` switches the automatic
  collection (on by default, and left as it is by a client that does not
  send it). The first collection goes 30 days back. **Events are kept
  forever**, without a limit per host, unless
  `inventory.auth_events_retention_days` or
  `inventory.auth_events_max_per_host` is set (both 0). Routes:
  `GET /api/v1/projects/:pid/hosts/:hid/auth-events`, `GET .../summary`,
  `GET /api/v1/projects/:pid/inventory/auth-events/search` and
  `.../export` (`inventory:history`), and
  `POST .../auth-events/refresh` (`inventory:refresh`). `coverage` says
  since when a host's timeline is complete and what is missing; a record
  that two logs have is shown once
  ([rules](docs/host-inventory.md#login-timeline)). A user name typed in
  a failed login that is no account may be a password: it is hidden, and
  not found by a search, without `inventory:secrets`. SSH keys in the key
  lists have `last_login`. MCP tools: `list_auth_events`,
  `get_auth_events_summary`, `search_auth_events`, and
  `refresh_auth_events` with `--mcp-allow-actions`; over MCP hidden names
  need `--mcp-allow-secret-values` too. Activity:
  `inventory.auth.view`, `.summary`, `.search`, `.export`, `.refresh`.
  Adds the tables `host_auth_events` and `host_auth_sources`.
  **The collector `com.platypus.sys-logins-linux` becomes a mandatory
  system plugin**, installed on every Linux host without a confirmation.
  Its scopes: `fs.read` on `/etc/passwd`,
  `/etc/localtime`, `/run/utmp`, `/var/log/wtmp`, `/var/log/wtmp.*`,
  `/var/log/wtmp-*`, `/var/log/btmp`, `/var/log/btmp.*`,
  `/var/log/btmp-*`, `/var/log/auth.log`, `/var/log/auth.log.*`,
  `/var/log/auth.log-*`, `/var/log/secure`, `/var/log/secure.*` and
  `/var/log/secure-*`; `exec` of `/usr/bin/journalctl` and
  `/bin/journalctl` only. (#445)
- (fleet) Agent upgrade batches are stored as bulk tasks (#533).
  `POST /api/v1/projects/:pid/agent_upgrades` and
  `GET .../agent_upgrades/:batch_id` answer as before; the batch id is
  the id of a bulk task of kind `agent_upgrade`, which can be listed,
  cancelled and retried like a bulk command, by anyone with
  `hosts:upgrade`. A batch now survives a restart of the server and the
  loss of a replica: agents not started carry on, and one whose upgrade
  was cut off reads `unknown` (`error` or `in_progress` in the upgrade
  routes) and is not upgraded again unless retried. Batches are no longer
  forgotten after an hour. An upgrade whose agent goes silent now really
  ends after 5 minutes. **A batch without a KEK is refused with 503.**
  Nothing writes `agent_upgrade_batches` any more; it is still read, for
  one release, for batches of replicas not upgraded yet. Such a replica
  does not see the batches of a new one: start none during the rollout.
- (fleet) Bulk plugin installs and upgrades are stored as bulk tasks
  (#533), kinds `plugin_install` and `plugin_upgrade`,
  readable by anyone with `plugins:manage`. `agents/bulk/install_plugin`
  and `agents/bulk/upgrade_plugin` answer as before, or with
  `"async": true` 202 with the task, and go on when the server stops. The
  publisher key and the host's scope change are checked again at each
  host's turn. `POST .../bulk_tasks/:id/retry` takes `codes` (such as
  `incompatible`) and, for a plugin task, `confirm_scope_change` with a
  `scope_digest`, which approves that change and repeats only the hosts
  waiting for it. The build is kept once in the object store, under the
  new prefix `bulk-builds/`, while a task refers to it; `objects migrate`
  copies it. Bulk tasks gain `codes`, and their hosts `upgrade` and
  `plugin`. **Bulk installs without a KEK are refused with 503.** See
  docs/hosts.md, "Bulk tasks".
- (fleet) Bulk commands are stored as bulk tasks (#533).
  `POST /api/v1/projects/:pid/agents/bulk/exec` answers as before, and
  each command, its hosts and their output (16 KiB per stream, **stored
  as the hosts sent it, not masked**) can be read afterwards by anyone
  with `hosts:exec` in the project. A command is sent to a host at most
  once per task: if the server stops after it may have been sent, the
  host reads `unknown`, and hosts not started carry on. The caller's
  permission and the host's state are checked again before each send. An
  agent id named twice now runs the command once. New: `"async": true`
  answers 202 with the task; `GET /api/v1/projects/:pid/bulk_tasks`,
  `/:id`, `/:id/hosts` and `/:id/hosts/:seq`, `POST /:id/cancel` and
  `/:id/retry`; the `/notify` event `bulk_task_updated`; activity rows
  `bulk_task.end`, `.cancel` and `.retry`, and `task_id` on
  `command.exec.bulk`. Tasks are kept forever unless
  `bulk_tasks.retention_days` is set. The command and environment are
  sealed with the KEK (**a bulk command without a KEK is refused with
  503**); environment values are never returned and are deleted when the
  task ends. Not offered over MCP. Migration 000072. During a rolling
  upgrade an old replica does not know the new routes and ignores
  `async`. See docs/hosts.md, "Bulk tasks".
- (inventory) SSH audit, server side (#444). The new
  inventory kind `ssh_audit` stores a host's sshd configuration,
  accounts and SSH keys on connect, on schedule and on demand; the
  policy's `collect.ssh_audit` switches the automatic collection (on by
  default, and left as it is by a client that does not send it).
  Routes: `GET /api/v1/projects/:pid/hosts/:hid/ssh-audit`,
  `GET .../ssh-keys`, `GET /api/v1/projects/:pid/inventory/ssh-keys/search`
  (`inventory:read`, paged) and `POST .../ssh-audit/refresh`
  (`inventory:refresh`). Commands (`ForceCommand`, `command=` and other
  option values) are masked without `inventory:secrets`. MCP tools:
  `get_host_ssh_audit`, `list_host_ssh_keys`, `search_ssh_keys`, and
  `refresh_host_ssh_audit` with `--mcp-allow-actions`; over MCP commands
  need `--mcp-allow-secret-values` too. Findings
  ([rules](docs/host-inventory.md#ssh-audit)) appear in the Security
  findings as `ssh_audit.<rule>` and replace the `ssh.config` check
  while the policy collects the audit and it is at most 48 hours older
  than the host's latest scan; a stale audit is shown next to
  `ssh.config`, one whose collection is off not at all. Activity: `inventory.ssh.view`, `.keys`,
  `.search`, `.refresh`. The inventory status says `collector_missing`
  for a collector that is not on the host. Migration 000070.
  **The collector `com.platypus.sys-ssh-audit-linux` becomes a mandatory
  system plugin**, installed on every Linux host without a confirmation,
  with the scopes listed below. (#444)
- (ui) The web and desktop UI share one set of building blocks. (#528) A
  page that cannot load says why and offers Retry, instead of a spinner
  that never ends or a message that disappears; a missing permission
  says that your role does not allow it instead of blaming the agent.
  Actions a role cannot perform are hidden or disabled on the pages that
  know the role. A search or filter that hides everything says so and
  can be cleared. Every dialog that deletes, revokes or stops something
  has a red button and shows a failure inside the dialog. A secret shown
  once (install command, enrollment token, personal access token) closes
  only with "I have saved this"; generating an install command no longer
  moves you to the hosts page, a notification offers it. Every page has
  its title, and cards are bordered boxes without a fill.
- (ui) One source for the look of the web and desktop UI. (#527)
  - `src/style.css` holds every colour, radius, spacing step and font;
    `layout/theme.ts` refers to its CSS variables. A test keeps raw
    colours and font sizes out of the components.
  - Text is set in Geist Sans, bundled with the app; Geist Mono is kept
    for machine values (IPs, IDs, hashes, paths, commands, versions,
    logs, code, the terminal). Five type sizes, none below 12px.
  - Borders are a quiet grey; tables, buttons and inputs used to get
    near-white lines.
  - Muted text has at least 4.5:1 contrast on every surface.
  - Each status colour has one meaning: green healthy or online, grey
    offline, amber warning, red failure or destructive, blue link, focus
    or information. The online dot is green everywhere (it was blue) and
    roles are neutral.

- (inventory) The inventory policy takes and returns the automatic
  collection switches as one map keyed by kind, `collect`
  (`{"environment": true, "command_history": false}`), on
  `GET`/`PUT /api/v1/projects/:pid/inventory/policy` and the host
  routes and the `get_inventory_policy` / `set_inventory_policy`
  operations; an unknown kind is refused with 400. `collect_env` and
  `collect_history` stay as aliases (used when `collect` omits that
  kind), so older clients keep working, and the settings page sends
  both. Internally the inventory kinds (collector plugin per OS, policy
  switch, collect function) are one registry, so later kinds such as
  the SSH audit (#444) and login timeline (#445) are registrations;
  environment and command history behave as before. No migration.
  (#444, #445)
- (agent) `host_fs_stat` and `host_fs_listdir(_page)` entries now carry
  the owner's numeric `uid` and `gid` on unix agents, which advertise
  the new `fs_stat_owner` feature. Windows agents and older agents omit
  the fields; plugins treat a missing owner as unknown. (#444)
- (plugins) New login collector for Linux,
  `com.platypus.sys-logins-linux`.
  `collect_auth_events` pages over logins, logouts, failed logins, boots,
  and sudo and su commands, newest first, from `wtmp`, `btmp`, `utmp`,
  the systemd journal and, for times the journal does not cover,
  `auth.log` or `secure`, rotated files included. It returns parsed
  fields, never log lines, and says per source how far back its records
  go (`covers_from_ts`); sudo and su commands are returned as logged,
  up to 4 KiB, without the environment variables given to sudo. Its
  scopes: `fs.read` on `/etc/passwd`, `/etc/localtime`, `/run/utmp`, and
  `/var/log/wtmp`, `/var/log/btmp`, `/var/log/auth.log` and
  `/var/log/secure`, each also with `.*` and `-*` appended for rotated
  files (not `/var/log` itself or anything below another directory);
  `exec` of `/usr/bin/journalctl` and `/bin/journalctl` only. (#445)
- (plugins) New SSH audit collector for Linux,
  `com.platypus.sys-ssh-audit-linux`. `collect_ssh_config` returns the sshd version, the
  `sshd_config` files and settings (Include and Match followed), the
  effective settings from `sshd -T`, and the host keys;
  `collect_ssh_keys` pages over each user's authorized keys (options,
  type, bits, SHA256 fingerprint), the modes and owners of `~/.ssh` and
  private keys, `known_hosts` counts and `~/.ssh/config` hosts. Private
  keys are never returned: at most the first 512 bytes of a user's key
  file are read, to say whether it is encrypted. Its scopes: `fs.read`
  on `/etc/passwd`, `/etc/ssh`,
  `/etc/crypto-policies/back-ends/opensshserver.config`, `/hom?`,
  `/home/*` and `/roo?` (the directories `/home`, `/home/<user>` and
  `/root` themselves, not what is below) and `/**/.ssh/**`; `exec` of
  `/usr/sbin/sshd` only. (#444)

- (recordings) Terminal recording switch and opt-in retention (#519),
  two admin settings (Admin → Settings → Terminal recordings).
  `recordings.enabled` (default on) turns terminal recording off: new
  shells still work but write no cast and no row; existing recordings
  stay viewable. `recordings.retention_days` (default `0`, keep
  forever, on new and upgraded deployments alike; nothing is deleted
  unless an admin sets it, e.g. to 90) makes the cluster leader
  delete, hourly, finished recordings that started longer ago than
  that: the cast in the object store (local or S3), then the row.
  Recordings still in progress are never deleted. Each sweep that
  deletes anything writes one activity row,
  `recording.retention_delete` (actor `system:retention`, meta:
  `deleted`, `bytes`, `projects`, `retention_days`, `cutoff`).
  `GET /api/v1/projects/:pid/recordings` (and the `list_recordings`
  operation) gains `recording_enabled` and `retention_days`, and the
  Recordings page says when recording is off and, when a retention
  period is set, when old recordings are deleted.

- (plugins) Publisher trust and upgrades in the web UI (#475): a
  publisher badge (system, trusted, marketplace, unknown) on the host
  Plugins tab, the marketplace and the install dialogs; a new **Admin →
  Plugin publishers** page to trust or stop trusting keys and switch
  `plugins.allow_unknown_publishers`; **Update to v…** and **Change
  version…** on the host Plugins tab, with a preview of the scope
  change that a widening upgrade or install must be approved for (a
  checkbox; the change's digest is sent); and a **Plugin updates**
  panel on the fleet Hosts view whose **Upgrade all** runs the bulk
  upgrade, with per-host results and one approval per digest. API
  additions for it: `GET .../agents/:agent_id/plugins` rows gain
  `publisher_status`; `POST /api/v1/plugins/inspect` answers
  `publisher_status`; `GET .../plugins/updates` rows gain
  `behind_agent_ids` (at most 500); `GET /api/v1/plugins/publishers`
  is paged (`limit`, `cursor`, `next_cursor`). The marketplace search
  (`?q=`) now matches plugin ids and descriptions as well as names, and
  the marketplace lists filter by tag. New read-only MCP tools
  `list_plugins` (a host's plugins with publisher status, paged) and
  `plugin_updates` (`plugins:read`, audited as `plugin.list` and
  `plugin.updates.list`).
- (mcp) Host inventory tools for AI agents (#472): `get_inventory_status`,
  `get_host_environment_summary` (counts, processes and files, no
  values), `list_host_env_variables`, `search_environment`,
  `list_command_history`, `search_command_history` and
  `get_host_annotations` (read-only), plus `refresh_host_environment`
  and `refresh_command_history` behind the new default-off
  `--mcp-allow-actions` / `PLATYPUS_MCP_ALLOW_ACTIONS`. Over MCP every
  environment variable value is masked unless the server runs with the
  new `--mcp-allow-secret-values` / `PLATYPUS_MCP_ALLOW_SECRET_VALUES`
  and the token holds `inventory:secrets`. MCP results are paged with
  `cursor` / `next_cursor` and bounded: variables 100 a page (at most
  500), values cut at 256 bytes (`value_truncated`); history 50 (at most
  200), commands cut at 1 KiB (`truncated`); project-wide searches 100
  (at most 200); summary lists at most 200 rows. Every call is in the
  activity log with `redaction`, `masked_values`, `values_hidden_by_mcp`
  and `returned`; `get_inventory_status` (`inventory.status.view`) and
  `get_host_annotations` (`host.annotations.view`) are recorded for MCP
  calls only. New REST route `GET .../hosts/{hid}/env/summary`; REST
  responses are otherwise unchanged.
- (inventory) Scale tests and benchmarks for the host inventory (#480):
  the caps and truncation of collection, storage and the MCP views are
  asserted in `task test`, and `task bench:inventory [-- sqlite
  postgres]` times large snapshots, 50 000-entry histories, a
  1000-host search, paging to the end and migrations on both
  databases ([limits and scaling](docs/host-inventory.md#limits-and-scaling)).
  Migration 000065 adds two command-history indexes covering the
  history's newest-first order: a host's history pages no longer sort
  the whole collection (first page of 50 000 entries 45 ms → 3 ms on
  SQLite; paging it to the end over MCP 15 s → 1.7 s, 28 s → 3.9 s on
  PostgreSQL), and deep pages of a project search no longer sort every
  entry before them. A collected history page is written with
  multi-row upserts instead of one statement per entry: 500 entries
  take 20 ms instead of 177 ms on PostgreSQL, under the write lock.
- (docs) User and plugin-author documentation for the recent host
  features (#481): new [hosts](docs/hosts.md) (notes and tags, the tag
  filter, bulk run / upgrade / plugin install with their limits,
  permissions and activity rows), [permissions](docs/permissions.md)
  (every permission and the built-in roles that hold it) and
  [paginated collectors](docs/plugins/COLLECTORS.md) (cursors and byte
  budgets under the 1 MiB reply limit, after the inventory collectors);
  [host inventory](docs/host-inventory.md) now lists what is collected,
  the history formats, requirements, privacy notes, troubleshooting and
  the per-host routes; the plugin, MCP, agent link and upgrading guides
  and the README index link them, and rc.1 agents are told to upgrade
  before their 30-day certificates expire.
- (e2e) Browser tests for the host **Environment** and **History**
  tabs (#479): snapshot summary, search, process and file detail,
  *Collect now* and the empty states, with screenshots of both tabs in
  [host inventory](docs/host-inventory.md). The e2e setup now installs
  the system plugin builds the server embeds instead of pinned, stale
  versions.
- (plugins) Install one plugin on many hosts (#508). The fleet's
  **Bulk actions** menu (a tag filter active) has **Install plugin…**:
  pick a marketplace version or the files of a plugin you built and
  signed (as in **Install from files**), untick hosts, grant the
  plugin's capabilities once for all of them and confirm. Each host
  then shows installed, failed (with the reason in words, e.g. a
  publisher key that conflicts with the one the agent pinned),
  incompatible (`needs agent upgrade` / `unsupported`), offline or
  outcome unknown, with counts and "Copy failed hosts". New
  `POST /api/v1/projects/:pid/agents/bulk/install_plugin` (`agent_ids`,
  `selector`, `source` `inline` with the single-agent install's
  artefact fields, or `marketplace` with `plugin_id` and `version`;
  `plugins:manage`): the build is uploaded or fetched once and
  installed on four agents at a time, carrying on if the caller
  disconnects; at most 500 agents, all in the project, else the whole
  call is refused. It answers once every agent is done, one row per
  agent. One `plugin.install.bulk` activity row records the selector,
  source, plugin, version and the outcome counts.
- (plugins) Install a plugin you built and signed yourself without the
  marketplace (#509). The host's Plugins tab has **Install from
  files**: pick or drop `plugin.yaml`, the `.wasm`, its `.minisig` and
  the publisher's `.pub` (the manifest only names the key); the dialog
  shows the plugin id, version, publisher key id and requested
  capabilities, grants through the capability dialog, and explains a
  bad signature, a key that conflicts with the one the agent pinned
  (`publisher_key_conflict`) or an agent too old for the plugin (409
  `needs_agent_upgrade` / `unsupported_plugin`). New `platypus-cli
  plugin install --server --project --agent [--grant all|cap,...]
  [--pubkey] [--ca] <dir-or-files>`, with a personal access token from
  `--token` or `PLATYPUS_TOKEN`, does the same from the command line:
  it checks the signature and key id locally, grants capabilities only
  with `--grant`, and exits non-zero on failure. Both use the existing
  `POST /api/v1/projects/:pid/agents/:agent_id/plugins`; the web UI
  reads the manifest through the new `POST /api/v1/plugins/inspect`
  (authentication only; parses and validates a manifest, touches no
  agent). The Rust plugin that `platypus-cli plugin new` scaffolds now
  logs through `host_log`, so its lines show in the plugin's logs (it
  used extism's `info!`, which the agent does not keep), and the
  scaffold README and `plugin keygen` describe this install instead of
  copying the public key onto every agent.

- (security) A live agent link is now closed once the certificate it
  was let in with expires, by the 2-minute link re-check
  (`operations.RunLinkRecheck`; logged as `link.revoked` with reason
  `certificate expired`), so a link may outlive its certificate by up
  to one interval. It used to stay up until the agent reconnected.
  Only the links proved by that certificate close, never the agent's
  links on a renewed one, and each replica closes its own. An agent
  that renewed over the link (which keeps running on its handshake
  certificate) takes the close as an ordinary disconnect and
  reconnects at once with the renewed certificate (#507).
- (agents) Automatic certificate renewal. Two thirds into its
  certificate's lifetime (give or take 5%, so a fleet does not renew
  at once) an agent asks the server for a new certificate for the same
  key over its live link (new stream type `STREAM_TYPE_CERT_RENEW`,
  answered with one `CertRenewResponse`; no protocol version bump). The
  server re-checks the admission rules from the database (serial on
  record, issued to this agent and not revoked; host not rejected,
  pending or archived), renews the newest unrevoked certificate of the
  agent's key (so a long-lived link renews again and again, and each
  certificate renews once), refuses it when it has expired or has more
  than half its lifetime left (`too_early`, not audited), and issues a
  `rotation` certificate (operation `renew_agent_cert`, audited as
  `cert.renew`). The agent checks it (same key, agent and project,
  same project CA, later expiry; tolerant of an agent clock behind the
  server's) and swaps the certificate file with one atomic rename,
  unless the host was enrolled again with another key meanwhile; the
  live link keeps running and the next connect uses the new
  certificate. The old certificate is not revoked and expires on its
  own. Refusals are retried (6 h after `too_early`, 1 h otherwise,
  each capped at a quarter of the time left), a failed renewal stream
  with a growing delay while the link is up; an older server answers
  `unsupported_type` and the agent tries again on its next link. The
  agent's mesh identity is loaded at start and does not follow
  renewals: restart the agent for the mesh to use the renewed
  certificate. An expired certificate can never renew itself: such
  an agent no longer exits but logs how to recover (re-run the install
  command from the web UI) and retries hourly (it re-enrolls with its
  install token only on the first connect of an install run, never on
  later retries); re-running the install
  command enrolls a new agent (pending, marked as conflicting with the
  old host: approve it with "Replace host") and the old process then
  exits. See docs/agent-link.md, "Certificate lifetime and renewal".
- (ui) Relative times in the web/desktop UI now show two units
  ("1d 23h ago", "24m 12s ago") instead of a single coarse unit, with
  the full local and UTC timestamp on hover; a host's last-seen reads
  "just now" while it is online. One shared `RelativeTime` component
  over helpers in `lib/time.ts`. (#494)
- (docs) The host inventory endpoints (environment snapshot and
  refresh, command history and refresh, collection status, the project
  and host inventory policy, and the fleet-wide search and export) now
  carry OpenAPI annotations, so `docs/swagger.{json,yaml}` document
  their parameters, response shapes and the permission each needs. A
  `docs` test keeps the spec covering them. (#482)
- (hosts) Hosts can carry a free-form note and `key`/`key=value` tags
  (#487). New operations behind `hosts:read` (view) and a new
  `hosts:annotate` permission (edit), audited, exposed over REST under
  `/hosts/{hid}/annotations`, `/note`, `/tags` and `/hosts/by-tag`
  (not as MCP tools: MCP only shows and filters tags, through
  `list_hosts`, #503). Notes and tags live in side tables keyed by host id, so
  they survive a host being replaced after an identity conflict, and
  are returned verbatim for clients to render safely. The host-detail
  UI, tag-based bulk operations and a host-list tag filter are still to
  come. (#487)
- (hosts) The host list can be filtered by tag. `GET
  /projects/{pid}/hosts` returns each host's `tags` and takes repeated
  `tag=key` (any value) or `tag=key=value` (exact value) parameters; a
  host must carry all of them, matched case-sensitively as stored. The
  MCP `list_hosts` tool takes the same filters as `tags` and shows each
  host's tags. The filter runs in SQL before paging, so totals and
  cursors count matching hosts only. In the web UI, the Cards and Table
  views show tags as chips; clicking one, or ticking it in the new Tags
  menu, filters the list (kept in the URL as `?tag=`). Migration 000064
  makes tag changes move the host-list revision, so the list's ETag and
  live refresh pick them up. (#503)
- (hosts) The host detail Info tab has a Notes & tags card: the host's
  note as plain text (line breaks kept), its tags as `key=value` chips,
  and, for callers holding `hosts:annotate`, editing the note and
  adding or removing tags, with the server's error shown on failure.
  Callers without it see the card read-only. `GET .../annotations` now
  returns `can_edit`, whether the caller holds `hosts:annotate` on the
  host, since the web UI otherwise only knows the caller's permissions
  across all projects. Edits refresh the host list's tag chips. (#501)
- (fleet) Bulk actions by tag in the web UI. With a tag filter active,
  the host list (table and cards) shows a Bulk actions menu: "Run
  command…" and "Upgrade agents…". Both open on a preview of the
  filtered hosts taken when the dialog opens, one tickbox per host;
  hosts without an agent cannot be picked and offline hosts are kept
  and reported as offline. Running a command on more than one host
  asks the operator to type the number of hosts first; the result
  shows ok / exit-code / failed / offline counts and each host's
  output, with "Copy failed hosts". The upgrade starts a batch for the
  ticked agents and shows its progress. The command goes to the
  previewed agent ids, never to whatever the tag matches later; the
  request's `selector` (e.g. `tag:env=prod,tag:role=db`) is recorded in
  the activity row only, for `POST .../agents/bulk/exec` and
  `POST .../agent_upgrades`. (#502)
- (terminal) The browser terminal no longer hardcodes `/bin/bash`, so
  a host without bash (Alpine/BusyBox, minimal containers, the BSDs)
  can open a shell. The server picks a per-OS default and falls back
  down a chain — bash then sh on Unix, zsh then bash then sh on macOS,
  PowerShell then cmd.exe on Windows — opening the first the agent can
  start. A caller may name a shell with `?shell=<path>` on the terminal
  WebSocket (e.g. zsh or fish); the agent's process allowlist still
  gates it. The shell that started is recorded in the `shell.open` and
  `shell.close` audit rows and the session recording. A per-host/project
  default shell and an in-UI picker are still to come. (#485)
- (ui) Pick the terminal's shell in the Web UI. The chevron beside the
  host page's terminal button, and the new-shell menu in the terminal
  drawer, offer "Default" (the server's per-OS chain, shown as e.g.
  "bash → sh"), the usual shells for the host's OS (bash, sh, zsh;
  zsh, bash, sh on macOS; PowerShell, pwsh, cmd on Windows) and a
  custom path. A shell that started is remembered per host in the
  browser and used for the next terminal on that host, including the
  one opened on arrival; a picked shell that fails is not remembered,
  and a remembered one that fails is forgotten (the toast says the
  next terminal uses the host's default). Default sends no `?shell=`. The drawer tab shows the shell
  that actually started, so a fallback (bash → sh) is visible: the
  terminal WebSocket now sends it once as a new server→browser frame,
  opcode `'4'` plus the shell's path. A chosen shell has no fallback;
  when the agent cannot start it (not installed, or refused by its
  process allowlist) the WebSocket closes with code 4001 and reason
  `shell_failed: <agent error>`, which the UI shows instead of a bare
  "connection closed". The agent still does not report which shells a
  host has. (#500)
- (terminal) The browser terminal works on Windows agents: the agent
  runs the shell on a ConPTY pseudo console (Windows 10 1809 / Server
  2019 or later), with resize, and puts it in a job object so closing
  the session also ends the shell's child processes. Older Windows
  refuses with a clear error. On every OS the relay no longer drops the
  last output of a short-lived command, kills the shell when the
  session is cancelled, and cleans up a terminal that was opened but
  never attached. (#486)

## v2.0.0-rc.1 (2026-12-19)

### Breaking changes

- **#437** (security) `/notify` delivers every event only to the
  connections allowed to see it. `file_transfer_updated` (project,
  host, user, paths, status and byte counts of a transfer) used to go
  to every connected client; it now goes, like `hosts.changed`, only
  to users who may list the project's transfers via REST (a member
  with viewer rights or a global admin). An open socket now follows
  its session: it is closed on logout, session or token revocation,
  password change and user deletion, and each event re-checks the
  session (cached for 5s, with a sweep every 15s), so a revoked or
  expired session receives nothing further and a role change applies
  without reconnecting. The legacy server-secret token is still accepted on `/notify`
  (the Wails desktop client connects with it) but such a connection
  names no user and receives only events without project data; no
  event type is of that kind today, so it receives nothing. Events
  are sent through one hub that requires each event type to be
  declared with its scope and refuses `project_id` in unscoped
  events.

- **#435** `GET /api/v1/projects/:pid/hosts` sends an `ETag` and answers
  `If-None-Match` with `304 Not Modified` (no body) while nothing the
  host cards show has changed: host rows, approval, version, archive,
  latest scan summary, and which hosts are online. The heartbeat that
  only moves `last_seen_at` does not change the ETag, so each host now
  carries a server-computed `online` flag; clients should use it rather
  than recompute presence from a `last_seen_at` a 304 may have left
  stale (the UI shows an online host as seen "a few seconds ago").
  CORS allows `If-None-Match` and exposes `ETag`. The server pushes
  `hosts.changed` (`{"project_id"}`) over `/notify` when a project's
  list changes, checked every 3s while a browser is connected, and
  only to connections whose user may read that project (a member with
  viewer rights or a global admin, as for the hosts endpoint). To know
  that user, a `/notify` connection now keeps the principal it
  authenticated as: `POST /api/v1/ws/ticket` binds the ticket to the
  caller, and a Bearer header on `/notify` also accepts user session
  tokens; a connection made with the legacy server-secret token names
  no user and gets no `hosts.changed` events. Migration 000044 adds the per-project revision its triggers keep.
  The Fleet cards poll every 4s only while an install or approval is
  pending, otherwise every 30s with `/notify` connected (refetching on
  each push) or every 15s without. The agent upgrade summary reuses
  the release manifest's agent version for 30s; starting an upgrade
  still reads it fresh.

- **#430** `GET /api/v1/projects/:pid/security-findings` pages by
  cursor instead of page number: pass `limit` (default 50, max 200)
  and the previous page's `next_cursor` as `cursor`; `page` and
  `page_size` are gone and an undecodable cursor returns 400. `total`
  is sent with the first page only, counts at most 10,000 findings and
  sets `total_capped` beyond that. The Security page pages with
  first / previous / next over the cursors, shows "page N of M" (just
  "page N" with "10000+ findings" past the cap) and offers 50, 100 or
  200 findings per page; changing a filter or the page size goes back
  to page 1. Rows, order and totals are the
  same as before. The list and the hosts endpoint's scan summaries now
  read a per-host latest-scan pointer kept up to date when a scan is
  saved; migration 000043 fills it for existing scans. When two scans
  of a host have the same start second, the one saved last now counts
  as the latest everywhere. The search box waits 300ms after typing
  before it queries. The unused `ConfigAuditsRepo.ListLeaks` and
  `ConfigAuditsRepo.LatestSummariesForProject` are removed.

- **#427** The activity log coalesces repeated reads. Listing a
  directory (`file.list`), stat-ing a path (`file.stat`) and reading
  host info (`agent.sysinfo`) by the same actor (user or token, from
  the same IP) on the same host and target, with the same parameters,
  within 5 minutes of the first call now update one row instead of
  adding one per call. Only these allow-listed reads coalesce, and only
  when they succeed; writes, deletes, uploads, downloads, command
  execution, sessions, auth and permission changes and denied or failed
  calls are still recorded one row per call. Retention is unchanged
  (kept forever by default). The activities API and JSONL export add
  `count`, `first_at` and `last_at` to every item (`at` stays the first
  call; `count` is 1 on an ordinary row); CSV export appends the same
  three columns. Search (`q`) is now full-text (SQLite FTS5) over
  action, target label and meta: each word matches as a word prefix
  ("pass" finds `/etc/passwd`, "asswd" no longer does) and all words
  must match. `include_total` counts at most 10,000 rows and sets
  `total_capped` beyond that; the UI shows "10,000+". Migration
  000041 builds the search index for existing rows on first start.
  The search box waits 300ms after typing before it queries.

- **#411** Archiving a host cancels its running and paused resumable
  jobs, with the reason `host archived` on each; they used to stay
  paused forever. Project-wide schedules skip archived hosts. The agent
  now refuses a plugin install whose manifest's `requires_features`
  names a feature it does not support (error code
  `needs_agent_upgrade`, message `<id>@<version>: needs agent upgrade:
  missing feature X`), covering installs that bypass the server's gate.
  `docs/swagger.{json,yaml}` is regenerated and now also documents the
  plugin install routes and their 409 responses, host logs, activity
  listing and install trust/platforms; `task lint -- docs` fails when
  the spec is out of date with the handler annotations.

- **#420** One version for every binary, taken from the git tag at
  build time (`pkg/version`, `-X …/pkg/version.Version=vX.Y.Z`); the
  hard-coded `0.0.1` (agent, CLI, API) and `1.5.1` (server) are gone.
  Builds without a tag report `v0.0.0-dev+<commit>`, so the
  `platypus_build_info` metric, `/api/v1/info`, agent sysinfo and logs
  show that instead of `1.5.1` / `0.0.1`. `platypus-server --version`
  is new. Release archives are now bare binaries named
  `platypus-{server,agent,cli}_<os>_<arch>[.exe]` (no tarballs, no
  `data/` folder); the server binary was misnamed
  `platypus-platypus-server` before.
- **#420** `platypus-server` starts with no flags at all.
  `--external-addr` is no longer required: it defaults to this host's
  primary IP on port 9443 (`external_addr_defaulted` warning). With no
  `--ca-kek`, `--ca-kek-file` or `--dev`, the server no longer refuses
  to start: it generates the CA key-encryption-key at
  `<data-dir>/ca.kek` and warns (`ca_kek_in_data_dir`). Deployments
  that set a KEK source are unaffected; for production keep the KEK off
  the data volume (`platypus-server install` does).

- **#421** The development Compose file moved from `docker-compose.yml`
  to `docker-compose.dev.yml`: run `docker compose -f
  docker-compose.dev.yml up` (or set `COMPOSE_FILE`). Production
  deployments use `deploy/compose` instead.

- **#418** Server logs go to **stdout** (they went to stderr), as JSON
  (including lines from libraries that used Go's default logger), and
  the server no longer writes `./platypus.log` by default:
  `--log-file` / `PLATYPUS_LOG_FILE` now defaults to empty. Set it to
  keep a file; it is now rotated by size (`--log-file-max-size`, 100
  MiB, `--log-file-max-backups`, 5). The agent logs JSON to stderr by
  default; `--log-format text` restores text. Agents forward their own
  and their plugins' warnings and errors to the server over the agent
  link (level per project in Settings, default `warn`), the server
  writes them to its log with project/host/plugin labels and can
  export logs over OTLP (`OTEL_LOGS_EXPORTER`, off by default). The
  plugin **Logs** drawer and the new host **Logs** panel read the
  server's recent window; `GET .../agents/:agent_id/plugins/:id/logs`
  is no longer used by the UI. See docs/observability.md#logging.

- **#428** The Makefile is gone; builds run through `Taskfile.yml`
  (go-task v3.55.0, via `scripts/task`). The verbs `build`, `dev`,
  `test`, `lint`, `fmt`, `check`, `gen`, `plugins`, `image`,
  `release` and `clean` cover Go, the frontend, the docs site and the
  plugins; `task test -- go` style arguments narrow them.
  `make check` is `task check`, `make check-complexity` is
  `task complexity:check`, `make complexity-baseline` is
  `task complexity:baseline`, `make releases` is `task release:dev`,
  `make stage-system-plugins` is `task plugins:stage`, and the
  `desktop-*`, `web-ui-serve` and `e2e*` targets moved under the
  `desktop:`, `web-ui:` and `e2e:` namespaces. `scripts/task --list`
  shows them all.

- **M0** Plugin id `com.platypus.sys-procs` renamed to
  `com.platypus.sys-procs-linux`.  The Go variant
  `com.platypus.sys-procs-go` renamed to
  `com.platypus.sys-procs-linux-go`.  The plugin's RPC and
  capabilities are unchanged; only the id moved to align with the
  per-OS naming convention now used across `sys-disk-linux`,
  `sys-systemd-linux`, `sys-journald-linux`.

  Operators with `baseline_plugin_ids` referencing the old id
  must update their host config / install tokens to the new id;
  an unmigrated reference will surface as `plugin_not_installed`
  on the next reconcile.  No compat shim is installed.

  Sibling plugins `sys-procs-darwin` and `sys-procs-windows` ship
  in the M1a / M1b commits later in Sprint 2.

- **I3a** Plugin id `com.platypus.sys-tunnel-pull` (and its Go
  counterpart `com.platypus.sys-tunnel-pull-go`) deleted; the TCP
  forwarding role is now owned by `com.platypus.sys-tunnel-tcp`
  with the same wire stream type (`STREAM_TYPE_TUNNEL_PULL`).
  Operators using the old id in their baseline must update.

### Added

- **#440** MCP server for AI agents at `/api/v1/mcp`
  ([docs/mcp.md](https://github.com/WangYihang/Platypus/blob/main/docs/mcp.md)). Streamable HTTP, stateless (any
  replica), authenticated with a personal access token; the token
  owner's project roles and the token's scopes apply (a token's scopes
  are capped by its owner's global role, so a global viewer's token
  cannot `exec` even where the owner is a project operator). Tools:
  `list_projects`, `list_hosts`, `get_host`, `list_processes`,
  `fs_list`, `fs_read` and, only with `--mcp-allow-exec`
  (`PLATYPUS_MCP_ALLOW_EXEC`), `exec`. Outputs are bounded (paginated
  lists, 64 KiB per file read and per exec stream, exec timeout at most
  5 minutes). Every call is in the activity log with origin `mcp` and
  the client's name and version. `--mcp-enabled=false` turns it off.
  - New operation layer (`internal/operations`) with its own
    authorization layer (`internal/authz`): the REST handlers for
    these seven operations and the MCP tools call the same code. See
    [docs/contributing/operations.md](https://github.com/WangYihang/Platypus/blob/main/docs/contributing/operations.md).
  - Behaviour changes on the REST routes moved to it (list projects,
    list/get hosts, host processes, `list_dir` and `exec` RPCs):
    calls made with a PAT are audited as the token (with its owner)
    instead of anonymously;
    `list_dir`/`exec` audit rows carry the actual error message, and
    a malformed request (400) is no longer audited; `?sort=` empty on
    processes now means `cpu`.

- **#438** Zero-downtime rolling upgrades
  ([docs/upgrading.md](docs/upgrading.md)).
  - On SIGTERM the server drains, in every mode: `/readyz` answers 503
    at once, new agent links get `503 Retry-After: 1`, the leader lease
    is resigned, and in-flight requests and streams get
    `--shutdown-grace` (`PLATYPUS_SHUTDOWN_GRACE`, default 20 s). Agents
    are handed over: each link closes once its open streams finished,
    after a `STREAM_TYPE_LINK_DRAIN` notice telling the agent to
    reconnect within 3 s; with several replicas, requests for an agent
    in transit wait for it to land on another replica instead of
    failing. Terminals still open when the grace ends close with
    WebSocket code 1012 and reason `connection_moved`, which the Web UI
    and the desktop app show as "connection moved, reopen"; cut file
    transfers fail with the same message.
  - Agents reconnect with full-jitter exponential backoff (1 s base,
    1 min cap, reset after a link that stayed up 10 s) and honour the
    drain notice's random delay.
  - A server runs on a database schema newer than it knows as long as
    the extra migrations are expand-only, so one release behind keeps
    working during a rollout. Contract migrations are recorded in the
    new `schema_contracts` table; `-- platypus:contract requires=NNNNNN`
    names the oldest server that may run after it, and an older one
    refuses to start (`/readyz` fails). Migrations still run once, under
    the write lock.
  - `platypus-server pre-stop --delay 5s`: a preStop hook for the
    shell-less image.
  - Helm chart: `server.shutdownGraceSeconds` (20),
    `server.preStopDelaySeconds` (5), `terminationGracePeriodSeconds`
    40 → 45 (the chart refuses less than preStop + grace + 15 s),
    `rollout.partition` for canaries, readiness probed every 5 s with a
    failure threshold of 2.
  - Version-skew policy: REST/JSON changes are additive within a major
    version, the replica channel and bus tolerate the previous release,
    and the server keeps accepting agents one protocol version older.

- **#425** Several server replicas
  ([docs/design/multi-replica.md](docs/design/multi-replica.md)).
  `--cluster` (with `--replica-id`, `--replica-listen` (default
  `0.0.0.0:9444`), `--replica-advertise` and `--replica-secret` / `_FILE`)
  runs the server as one replica of a deployment. It refuses to start
  without PostgreSQL and `--objects-backend s3`.
  - Agents and browsers may reach any replica. Every stream to an agent
    (RPC, terminal, files, plugins, upgrades, job segments) is forwarded
    to the replica holding its link, over an internal Noise channel that
    carries a protocol version. The host log window is forwarded as an
    HTTP request.
  - Token, user and role revocations, `/notify` events, settings changes,
    transfer cancels and job wakes reach every replica through
    PostgreSQL `LISTEN`/`NOTIFY`. WebSocket tickets live in the database
    and preview URLs are signed with a shared key, so either works on any
    replica.
  - One replica, elected by a database lease, runs the job runner and
    schedules, activity retention, the plugin index refresh and a janitor
    that cleans up after dead replicas. Upgrade batches run on the
    replica that accepted them and are visible from all.
  - Startup cleanup only touches the replica's own rows and those of
    dead replicas, so restarting one replica no longer fails recordings
    live on another.
  - On SIGTERM a replica refuses new agent links (503), gives up the
    leader lease and moves its agents to the others.
  - New `platypus_cluster_*` metrics.
  - The Helm chart accepts `replicaCount > 1` with PostgreSQL and
    `objectStorage.backend: s3`, adding a headless `-replicas` Service, a
    replica secret, a NetworkPolicy rule and a PodDisruptionBudget.
  - Migration 45 is additive: five new tables and a nullable
    `replica_id` on `terminal_recordings` and `sessions`. Without
    `--cluster` nothing changes. The global Postgres write lock is kept
    (measured, see the design doc).

- **#424** Object storage ([docs/object-storage.md](docs/object-storage.md)):
  recordings, agent release files, the agent release cache and
  marketplace plugin artefacts go through one object store.
  `--objects-backend local` (the default) keeps them under `--data-dir`
  with the existing layout; `--objects-backend s3` puts them in an
  S3-compatible bucket (AWS S3, MinIO, R2; `--objects-s3-endpoint`,
  `-region`, `-bucket`, `-prefix`, `-path-style`, static credentials
  with `_FILE` variants or the AWS credential chain), so several
  replicas can share them. Reads and writes stream (multipart above
  16 MiB); recording downloads honour `Range`. A recording is now
  written to `<data-dir>/spool/recordings/` while the session runs and
  copied to the store when it ends (failed uploads are retried, and
  retried again at startup). With `--objects-presign-ttl`, the Web UI
  downloads recordings from a presigned bucket URL
  (`GET /api/v1/projects/:pid/recordings/:id/download_url`, 404 when
  off). Marketplace installs cache the verified artefacts under
  `plugin-artifacts/`. `platypus-server objects migrate --to s3 [--dry-run]
  [--no-verify]` copies existing files to the bucket and checks their
  sha256; it is idempotent. New `/readyz` check `objects` (S3 only),
  metrics `platypus_objects_{operations,bytes}_total` and
  `platypus_objects_operation_duration_seconds`, and `objects.<op>`
  spans. Compose (`PLATYPUS_OBJECTS_*`) and Helm (`objectStorage.*`,
  credentials from an existing Secret) expose the settings;
  `scripts/task test -- s3` runs the S3 tests against MinIO and fails
  instead of skipping.
- **#423** PostgreSQL as a second server database, SQLite staying the
  default ([docs/database.md](docs/database.md),
  [docs/design/postgres.md](docs/design/postgres.md)). `--database-url`
  (`PLATYPUS_DATABASE_URL`, `_FILE` variant for the password-bearing URL):
  empty keeps `<data-dir>/platypus.db`; a `postgres://…` URL runs the
  server on PostgreSQL ≥ 13 through pgx, with OpenTelemetry tracing as on
  SQLite. A fresh Postgres database gets the whole schema from one baseline
  migration (version 44); later migrations share version numbers, with
  optional `.postgres.sql` bodies. Repositories run unchanged on both
  through a small dialect layer and a driver wrapper (placeholders, 0/1
  flags, microsecond timestamps, write transactions serialised by an
  advisory lock as SQLite serialises writers); activity search uses a
  GIN-indexed `tsvector` with the FTS5 semantics. Unique-constraint
  conflicts map to 409 on both (`storage.IsUniqueViolation`).
  `platypus-server db migrate-to-postgres --from <sqlite> --to <url>
  [--truncate]` copies a stopped server's data in one transaction,
  verifying every table's row count; a failed run changes nothing. Compose
  (`PLATYPUS_DATABASE_URL`) and Helm (`secrets.databaseUrl`) take an
  external/managed database URL; no production Postgres is bundled and the
  chart stays at one replica (#425). The storage suite runs on SQLite and PostgreSQL in
  every `go test` / `task check` (a `postgres:17` container is started via
  Docker) and fails when PostgreSQL is unavailable unless
  `PLATYPUS_SKIP_POSTGRES=1`; `scripts/task test -- postgres` runs only the
  PostgreSQL pass.
- **#438** Migration lint (`internal/storage/migrations/lint.sh`, run by
  `task lint`): new migrations may only add columns, tables and indexes —
  `DROP TABLE`/`DROP COLUMN`, `RENAME` and table rebuilds are rejected unless
  marked `-- platypus:contract`. It also rejects SQLite-only SQL in a shared
  migration without a `.postgres.sql` sibling, orphan overrides and gaps or
  duplicates in the numbering. This is the first piece of zero-downtime
  rolling upgrades (expand/contract migrations); the rule is documented in
  [docs/database.md](docs/database.md). Existing migrations are grandfathered.
- **#420** Single-file deployment ([docs/quickstart.md](docs/quickstart.md)):
  agent binaries for install links and self-upgrade are fetched lazily
  from the server's own GitHub Release (`--release-url`, default
  `https://github.com`; `off` disables), verified against the release
  signing key and the sha256 in the signed manifest, and cached under
  `<data-dir>/release-cache/`. `<data-dir>/releases` (`task release:dev`)
  still wins when present. With no source, install endpoints answer 503
  with the reason instead of 404. The ip2region geo databases download
  the same way into `<data-dir>/geo/`; without them geo columns stay
  empty. `task build:full` embeds agents and geo data (`-tags full`).
- **#420** `platypus-server install [--dry-run]` writes and starts a
  systemd unit (Linux only): `DynamicUser`, state in
  `/var/lib/platypus`, KEK in `/etc/platypus/ca.kek` passed as a
  systemd credential. `scripts/install.sh` downloads the right release
  binary and checks its checksum (and, with OpenSSL 3, the signature).
- **#420** The first-admin link: on a terminal the server prints
  `https://<addr>/#bootstrap=<secret>`, which opens the setup form
  pre-filled (the secret stays in the URL fragment, never sent to the
  server). Logs carry only the address.
- **#420** Release pipeline ([docs/releasing.md](docs/releasing.md)):
  `task release:keygen` mints a dedicated Ed25519 release key (public
  half committed as `scripts/release-signing.pub`); `task release
  VERSION=…` builds static linux/darwin/windows × amd64/arm64 binaries,
  signs `checksums.txt` and `agent-manifest.json`, creates the GitHub
  Release (pre-release for `-rc.N`), pushes multi-arch
  `ghcr.io/wangyihang/platypus-{server,agent}` images (`latest` only
  for final releases) and, once it exists, the Helm chart.
  `task release:snapshot` runs it all with a throwaway key and
  publishes nothing. The Dockerfile cross-compiles under buildx.
- **#421** Production Docker Compose ([docs/deploy-compose.md](docs/deploy-compose.md)):
  `deploy/compose/docker-compose.yml` runs the released server image
  (`PLATYPUS_VERSION`) with a named volume, the KEK as a Compose secret
  (`PLATYPUS_CA_KEK_FILE`), a `/readyz` healthcheck, a read-only root
  filesystem and resource limits; the ops listener is reachable only
  on the Compose network. The `observability` profile adds Prometheus,
  Grafana, Loki, Tempo and Pyroscope; with `PLATYPUS_OBSERVABILITY=1`
  the server exports traces, logs and profiles to them. The `proxy`
  profile adds Caddy with automatic HTTPS. Grafana dashboards
  (`deploy/grafana/dashboards`: server overview and fleet) and
  datasource provisioning are shared with the Helm chart.
  `platypus-server healthcheck` probes `/readyz` for container
  healthchecks (the image has no shell). `task compose:smoke` brings the
  stack up and checks it; `task lint -- docs` runs `docker compose
  config` over both Compose files when Docker is installed.
- **#422** Kubernetes deployment ([docs/deploy-kubernetes.md](docs/deploy-kubernetes.md)):
  the Helm chart `deploy/helm/platypus` (published as
  `oci://ghcr.io/wangyihang/charts/platypus` by `task release`) runs the
  server as a one-replica StatefulSet (schema-enforced) with a PVC, a
  ConfigMap for the YAML config, the KEK from an existing Secret or
  generated once (kept by `lookup`, immutable, kept on uninstall),
  probes on the ops port, a hardened pod (uid 65532, read-only root,
  no capabilities, no API token), NetworkPolicy, optional PDB,
  ServiceMonitor and PrometheusRule (server down, not ready, log ingest
  drops, agent link churn and failures) and Grafana dashboard
  ConfigMaps. One hostname: an Ingress (ingress-nginx, Traefik,
  cert-manager) or Gateway API HTTPRoute terminates TLS and the server
  runs with `--listen-plain`; agents dial `<hostname>:443`. With
  `observability.enabled` (default) Prometheus, Grafana, Loki, Tempo
  and Pyroscope are installed as pinned dependencies (`Chart.lock`),
  with the shared dashboards and datasources, and the server exports
  traces, logs and profiles to them; each can point at an existing
  backend instead. Argo CD Applications (`deploy/argocd`, OCI and Git)
  and a generated kustomize base (`deploy/kustomize`). `task gen --
  helm` syncs the Grafana copies and the kustomize base, `task lint --
  docs` runs `helm lint`/`helm template` over several value sets when
  helm is installed, and `task k8s:smoke` installs the chart into kind.

### Changes

- **#439** (security) Every revocation clears the REST token
  verification cache before the response is sent, so the revoked
  token is refused on the very next request instead of for up to 30s
  more: logout, session and PAT revocation, own-password change (other
  sessions), admin password reset, admin role change and user delete.
  Edits to a role's permissions apply to its holders' cached tokens
  at once too, and WebSocket tickets minted with a revoked token or
  for a changed user are dropped. With several replicas (#425) the
  invalidation still reaches only the replica that handled the
  request; the hook point for a cross-replica bus is documented in
  `internal/api/token_verifier.go`.

- **#434** `host_exec` no longer buffers a command's stdout/stderr
  without limit. Each stream is now capped: a request may set
  `max_output_bytes`, and when a stream exceeds it the agent keeps the
  **tail** (the end of the output — final log lines, the error that
  ended it) and sets `stdout_truncated` / `stderr_truncated` in the
  result. Requests without the field (every plugin built before the
  cap) get a generous 16 MiB default applied by the agent, and anything
  larger than 64 MiB is clamped, so a flooding command (package lists,
  `journalctl`, `log show`, Windows event logs) can no longer grow the
  agent's memory without bound. Agents advertise the `exec_max_output`
  feature; a plugin that must have the cap enforced or must read the
  truncated flags declares it in `requires_features`. `sys-pkg-linux`
  (1.1.0) now sets an explicit 8 MiB bound on its package-list exec.

- **#433** Recording AI-summary extraction (`internal/llm`) streams the
  `.cast` file and keeps only a bounded tail instead of holding the
  whole decoded recording twice in memory; memory is now proportional
  to the 50 KB prompt cap rather than to the recording size. The
  extracted text is unchanged.

### Performance / scaling (#407)

- **#431** Project group dispatch (`POST /projects/:pid/dispatch`) now
  fans out to every eligible host concurrently (capped), so the request
  latency tracks the slowest host instead of the sum of all hosts. The
  live-session resolution does one host query per request instead of a
  host lookup per session. Session list endpoints
  (`GET /projects/:pid/sessions`, `GET …/hosts/:hid/sessions`) are
  keyset-paginated: `?limit=` (default 50, max 200) and `?cursor=`, with
  `next_cursor` in the response ("" on the last page). New setting
  `sessions.retention_days` (default 90) prunes closed (disconnected)
  sessions via the existing retention reaper; 0 keeps them forever.

- **#432** The resumable-job runner scales to large job tables. Each
  tick now reads only jobs that are due (`state IN (running, paused,
  waiting) AND next_run_at <= now`, limited to the free segment slots)
  instead of loading every active row — including `request_json` —
  every second. A job whose agent is offline moves to a new `waiting`
  state parked at a slow safety-recheck horizon (default 5 min) instead
  of being retried every tick; the agent-connect event wakes an agent's
  waiting jobs immediately so a reconnect resumes them promptly.
  `waiting` is an active state, so archiving a host still cancels it
  (#411). New settings: `resumable.retention_days` (default 30) prunes
  finished (done / failed / cancelled) jobs via the existing retention
  reaper; 0 keeps them forever. New indexes back the due scan, the
  per-agent/plugin/method panel query and the retention prune.
  Migration 000042 rebuilds `resumable_jobs` to allow the `waiting`
  state.

- **#436** Agent connect now does constant work regardless of how many
  projects or plugins exist. Project-CA trust pools are cached and
  parsed once per CA write (not once per connect / mesh handshake); the
  embedded system-plugin bundle is enumerated once at startup instead
  of re-walked and re-parsed on every connect; and the connect-time
  reconciler loads an agent's plugin install-blocks with one SELECT and
  clears stale ones with a single batched DELETE instead of one DELETE
  per installed plugin. No behaviour or configuration change.

### New plugins (Sprint 1)

- `com.platypus.sys-systemd-linux` — three RPCs over `systemctl`
- `com.platypus.sys-journald-linux` — `query` over `journalctl -o json`
- `com.platypus.sys-tunnel-tcp` — replaces `sys-tunnel-pull`
- `com.platypus.sys-disk-linux` — filesystem usage via `df -B1 -T -P`

### New REST endpoints (Sprint 1, K-phase)

- `POST /api/v1/projects/:pid/agents/bulk/plugin_call`
- `POST /api/v1/projects/:pid/agents/bulk/exec`
- `POST /api/v1/projects/:pid/agents/bulk/sys_info`
