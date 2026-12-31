# Using the REST API

For scripts and programs that use a Platypus server. The web UI uses the same
API. AI agents have [MCP](mcp.md) instead. To be called when something happens,
see [webhooks](alert-webhook.md).

* [First calls](#first-calls)
* [Tokens](#tokens)
* [Errors](#errors)
* [Lists and paging](#lists-and-paging)
* [Limits](#limits)
* [Tasks that take long](#tasks-that-take-long)
* [What stays stable](#what-stays-stable)

The [API reference](https://platypus.overflow.host/docs/api-reference/) has every
route with an example, the permission it needs and whether a token may call it.
For tools the same is in [swagger.yaml](swagger.yaml) (also
[JSON](swagger.json)). A running server gives it at
`/swagger/doc.json`, and shows the reference for its own version under *Help*.

For Python, Go and TypeScript there are [SDKs](sdk.md) with short calls for
hosts, commands, terminals, files and alerts, and with paging, retries and errors by code for the rest.

For Java, C#, Rust, PHP and Ruby you can [generate a client](other-languages.md). Each route has an `operationId`, such as `list_hosts`. It
is the name of the operation, the same as that of its [MCP](mcp.md) tool if there
is one, and is as [stable](#what-stays-stable) as the route.

## First calls

Make a token in the web UI under **Account → Tokens**, with the permissions
`projects:read`, `hosts:read` and, for the last call, `hosts:exec`.

```sh
SERVER=https://platypus.example.com
printf 'Token: '; read -rs TOKEN; echo          # not in the shell's history
api() { curl -sS --fail-with-body -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' "$@"; }

api "$SERVER/api/v1/projects" | jq -r '.projects[] | "\(.id) \(.name)"'
PROJECT=...                                      # one of those ids

api "$SERVER/api/v1/projects/$PROJECT/hosts?limit=200" | jq -r '.hosts[] | "\(.agent_id) \(.hostname)"'
AGENT=...

api -X POST "$SERVER/api/v1/projects/$PROJECT/agents/$AGENT/exec" \
  -d '{"command":"uname","args":["-a"]}' | jq -r .stdout
```

A server with its own certificate authority also needs `--cacert`. Do not use
`curl -k`: whoever is in between can then read the token.

A command that exits with an error is still a 200: look at `exit_code`. One that
the host could not run is the error `not_run`. Here the output is text; in the results of bulk commands it is base64.

## Tokens

Send a token as `Authorization: Bearer <token>`. For a script, use a
**personal access token** (`pat_…`), not a password:

* It can do what its permissions (*scopes*) name **and** what your role allows
  in that project. Give it only what the script needs:
  [all permissions](permissions.md#built-in-roles).
* It is valid for 90 days unless you choose otherwise, at most a year. It is
  shown once.
* It cannot change your account: not the password, not your sessions, and it
  cannot make or revoke another token. Such a call answers `session_required`.
* It changes neither who is an [administrator](permissions.md) nor the account
  of one, which answers `session_required` too. A script makes one, or sets the
  password, with a [command on the server](hardening.md#administrators-from-a-script).
* It can end itself, for a script that cleans up: `POST /api/v1/auth/logout`.
* You can revoke it at any time under **Account → Tokens**.

It can also be made with the API: `POST /api/v1/account/pat` with `name`,
`scopes` and `ttl_seconds`. That takes the session of a signed-in user, who
says once more who they are, so that nobody can do it with a stolen session:

1. `POST /api/v1/account/confirm` with `account_password`, and `code` if the user
   has a [second factor](hardening.md#a-second-factor). The answer has `confirmation`,
   which counts for this session and for 5 minutes, or until the password or a second factor changes. `POST /api/v1/auth/login` answers
   with one too, so right after signing in this step is not needed. With `for`, such as `new_token`, the
   activity log says what a refused try was for.
2. Send it as the header `X-Platypus-Confirmation` with `POST /api/v1/account/pat`.

Without it the answer is 403 `confirmation_required`. The same holds for a new secret
of a token, for more rights (a permission, project or address more), for the codes below, for [stopping messages
about accounts and rights](alerts.md#accounts-and-rights), and for [giving somebody else access](permissions.md#what-asks-who-you-are): a user, an
invitation, a password, a member, a wider role. One `confirmation` is good for several calls. A call with an access token does not need it.

A program on the user's computer gets a token without seeing the password or the
session: the user opens **Account → Command line** in the web UI, chooses what
the program may do and copies a code. The program sends it once, within a
minute, to `POST /api/v1/auth/cli-codes/exchange` as `{"code": "…"}`, without a
token, and gets the token in `token`. It can open the page with the token's
name filled in: `/account/cli?name=backup%20on%20laptop`. To sign out,
`POST /api/v1/auth/logout` with the token revokes it.

### Tokens for chosen projects

A token can work in some of your projects only: choose them under *Account →
Tokens → Issue token*, or in the API. Then it sees nothing of the
others, and it has no permission for the whole server, such as `admin:users` or
`projects:create`, even if you do. In the API,
send a document in place of the fields above; the page has the same under *JSON*:

```json
{
  "version": 1,
  "kind": "token",
  "name": "deploy-web",
  "projects": ["web", "shop"],
  "permissions": ["files:*", "hosts:read"],
  "expires_in_days": 90
}
```

* `projects` has the slugs of the projects. `"all"` is every project you are in,
  also later ones.
* `files:*` stands for every permission for files there is now. It is written out
  when the token is saved, so an upgrade adds nothing to it.
* A field the server does not know is an error, never ignored.
* If every project of a token is deleted, it works nowhere.
* With `"addresses": ["203.0.113.0/24", "2001:db8::7"]` the token works only from there,
  up to 50 addresses and ranges. Elsewhere the answer is 403 with the address the
  server saw. Behind a proxy that is not in `--trusted-proxy`, that is the address of
  the proxy, for everyone. Whoever connects from an address in `--trusted-proxy` can
  claim to be at any other, so name only your proxies there: the Helm chart trusts
  all private addresses unless you
  [narrow it](deploy-kubernetes.md#client-addresses).
* New addresses end what the token has open from elsewhere, such as a terminal, a
  tunnel or live events, within half a minute. A task that runs goes on. If the token
  was stolen, revoke it.
* A try from elsewhere with the right token is in the activity log as
  `pat.wrong_address`, once an hour for each address. It may be the sign of a stolen token.
* Ending a token does not end what it scheduled. A
  [schedule or job](plugins/RESUMABLE_JOBS.md#schedules) belongs to you, and each time a
  schedule starts its jobs, your own permissions count. The list of schedules shows
  who made each one.

The page of a token, and `permission_use` in `GET /api/v1/account/pat/{id}`, say
when it last used each permission, and how often a call failed because it lacked one.
What it never used you can take off, but think of what runs once a year. This is known
from the date in `since` on, and what another replica of the server knows comes up to a
minute later. A server of an older version notes nothing: after a rollback, wait before
you take permissions off. A schedule or resumable job works with your own permissions, so it is
no use of the token that made it. A security scan or config audit also ends when the token that
started it expires or is revoked.

`POST /api/v1/access/check` says what is wrong with a document and what it would
change, and saves nothing. `GET /api/v1/access/schema.json` is its JSON Schema, for
your editor.

To change a token, read it with `GET /api/v1/account/pat/{id}`, change its
`document` and send that with `PUT`. The token keeps its secret and its end. With
the `ETag` you read in `If-Match`, the answer is `changed_meanwhile` if somebody
saved it in between. [Roles](permissions.md#roles-as-json) work the same way.

### A new secret for a token

*New secret* on the page of a token, or `POST /api/v1/account/pat/{id}/secret`, replaces
the secret: what the token can do stays the same. The old secret
works for another day, so that you can change your scripts one by one. Choose up to
7 days, or 0, with `old_secret_seconds`. The page says when the old one was last used.

If somebody may have the secret, let it end at once, or press *End the old secret*
(`DELETE /api/v1/account/pat/{id}/old_secret`). What was opened with it ends too, such as
a terminal or a tunnel; a task goes on. Two weeks before a token ends, its page
says so. To renew it, choose another end with the new secret, or send `expires_in_days`,
1 to 365 from now. Without it the end stays. A token without permissions gets no new end. The old secret never works longer than it
would have.

During a rolling update, what the old secret has open on a server of the version before,
such as `/notify`, stays open until that server is replaced. After a leak, revoke the token.

### A link that fills in the form

A guide can bring its readers to the form for a new token with the right permissions
ticked. The link is `/account/tokens/new#` and a document, URL-encoded:

```sh
doc='{"version":1,"kind":"token","name":"backup","permissions":["files:read","hosts:read"]}'
echo "$SERVER/account/tokens/new#$(jq -rn --arg d "$doc" '$d|@uri')"
```

**Copy a link to this form** on the page makes one, too. What is after `#` is
not sent to the server, so it is in no log.

* The link never chooses the projects, also if the document names them, and it
  creates nothing: a person checks the form and sends it.
* Nor does it tick a permission for the whole server, such as `admin:users`. The page
  names those that the link asks for, and a person can tick them.
* The page says that a link filled it in. Go on only if you know who made the link.
* If the document has something the server does not know, nothing is filled in.

## Errors

Every error is JSON with two fields that are always there:

```json
{"error": "agent web-1 not connected", "code": "offline"}
```

* **`code` is for programs.** It is stable. Compare this.
* **`error` is for people.** Show it or log it, but do not compare it: it may
  change in any release.
* A code always comes with the same HTTP status. For a code you do not know, go
  by the status: new codes may be added.
* A body that is not this JSON did not come from the API, but from a proxy in
  front of it.

| Code | Status | Meaning | Try again? |
|---|---|---|---|
| `invalid_argument` | 400 | The request is malformed or a value is not allowed. | no |
| `manifest_not_signed` | 400 | The plugin's signature does not cover `plugin.yaml`. | after signing the plugin again |
| `unauthenticated` | 401 | No valid session or access token. | after signing in |
| `second_factor_required` | 401 | Signing in with a password: it is right, and a code of the [second factor](hardening.md#a-second-factor) is needed too. `reason` says `missing`, `wrong`, `used` or `locked`. If `methods` is `["passkey"]`, the user has no app but a [passkey](passkeys.md): `passkey_hosts` says for which names. | with a code; programs use an access token |
| `forbidden` | 403 | The role or the token does not allow this. `permission` names what is missing. | no |
| `session_required` | 403 | An access token cannot do this: it changes the account of its owner, a second factor, or who must have one, or who is an administrator, or the account of one, or it backs up the server, or it makes the link of a [display](big-screen.md#a-display-on-a-wall). | after signing in |
| `display_ended` | 403 | The link of a [display](big-screen.md#a-display-on-a-wall) does not work, or not any more. | with a new link |
| `confirmation_required` | 403 | A signed-in user must say again who they are: `account_password`, the password of the account, is missing or wrong. With `reason` it is about `code`, the code of their second factor. It comes before [a change to an administrator](permissions.md) or to one's own second factor, and before backing up the server. With `confirm_at` the header `X-Platypus-Confirmation` is missing or too old: before a new [access token](#tokens), or before [giving somebody access](permissions.md#what-asks-who-you-are). Without `confirm_at` the fields go in the body of this call; for a role, `{"document": …, "account_password": …, "code": …}`. In a browser `passkey` can take the place of both: the answer to the options of `POST /account/passkeys/confirm`. | with account_password, and code if the answer has a reason |
| `second_factor_setup_required` | 403 | The server requires a second factor and the signed-in user has none. Not for access tokens. | after setting one up on the account page |
| `not_found` | 404 | It does not exist, or the caller may not know that it does. | no |
| `offline` | 404 | The host's agent is not connected. | once the host is back |
| `canceled` | 408 | Somebody canceled the transfer. | no |
| `request_timeout` | 408 | The request body did not arrive in time. | yes |
| `conflict` | 409 | The current state does not allow this. | no |
| `changed_meanwhile` | 409 | Somebody saved it after you read it: your `If-Match` is old. | after reading it again |
| `already_exists` | 409 | The name is taken. | no |
| `already_running` | 409 | Such a job is running already: `active_job_id`. | once that job has ended |
| `needs_agent_upgrade` | 409 | The agent is too old for this plugin or job: `missing`. Or it is too old to run something as the user in your role. | after upgrading the agent |
| `host_user_unavailable` | 409 | The host cannot run it as the user that your role names, such as when it has no such user. It did not run. | after changing the host or the role |
| `not_run` | 409 | The host could not run the command, such as when there is no such program. | after changing the command |
| `unsupported_plugin` | 409 | No agent can run this plugin: `missing`. | no |
| `publisher_not_trusted` | 409 | The server does not trust the plugin's publisher: `key_id`. | after trusting the key |
| `publisher_key_conflict` | 409 | The server knows this key id with another key: `key_id`. | no |
| `scope_change_needs_approval` | 409 | The plugin asks for more than before: `scope_change`. | with the approval |
| `build_changed` | 409 | The marketplace now gives other files than those approved (`build_sha256`). | after reviewing the plugin again |
| `would_delete` | 409 | The container was made with `--rm`: stopping it deletes it. | with delete, if it may be deleted |
| `upload_position` | 409 | The upload is at another place: `upload`. | from the position in the answer |
| `gone` | 410 | It existed and was removed for good. | no |
| `too_large` | 413 | The request is larger than the server accepts. | no |
| `range_not_satisfiable` | 416 | The requested byte range is outside the file. | no |
| `rate_limited` | 429 | Too many requests. | after Retry-After |
| `internal` | 500 | The server failed. Its log says why; the answer does not. | reads only |
| `unsupported` | 501 | The agent is too old for this, or its system cannot do it. | after upgrading the agent |
| `upstream` | 502 | The agent or another service failed or reported an error. | reads only: a change may have happened |
| `plugin_not_installed` | 502 | The host lacks the plugin that does this: `plugin_id`. | after installing the plugin |
| `unavailable` | 503 | The server is too busy or is stopping. | yes, after a pause |
| `host_preparing` | 503 | The host has just connected and its plugins are still being installed. Nothing was done. The server waits up to 8 seconds for them before it says so. | yes, after a few seconds |
| `not_configured` | 503 | The server is not set up for this. | no: ask whoever runs the server |
| `timeout` | 504 | No answer in time. | reads only: a change may have happened |
| `no_space` | 507 | The host's disk has no room for it. | after making room |
| `cannot_save` | 507 | The server cannot store anything: its disk is full, or its database cannot be written. | once the server can save again |

Two of these need care:

* **Do not retry `not_configured`.** Many HTTP libraries retry every 503 by
  themselves; make yours look at the code first. It lasts until somebody
  changes the server's settings.
* **After `upstream` or `timeout`, check before you repeat a change.** The
  request may have reached the host.

```python
answer = requests.post(url, headers=headers, json=body)
if answer.ok:
    return answer.json()
code = answer.json().get("code") if "json" in answer.headers.get("Content-Type", "") else None
if code == "rate_limited":
    time.sleep(int(answer.headers.get("Retry-After", 1)))  # and try again
elif code == "offline":
    skip(host)
else:
    raise RuntimeError(f"{answer.status_code} {code}: {answer.text}")
```

A call for many hosts at once answers 200 or 202 when the call itself was fine.
Each host then has its own result, with codes of its own
([bulk actions](hosts.md#tasks)).

The connection of agents, install scripts, the health probes and
`/api/v1/mcp` have their own formats.

## Lists and paging

A list that grows holds 50 rows unless you ask for another number with
`?limit=`, up to 200. When there are more, the answer has `next_cursor`: send it
back as `?cursor=` with the same filters. No `next_cursor` means the last page.

```sh
cursor=
while :; do
  page=$(api "$SERVER/api/v1/projects/$PROJECT/hosts?limit=200&cursor=$cursor") || break
  jq -r '.hosts[].hostname' <<<"$page"
  cursor=$(jq -r '.next_cursor // empty' <<<"$page")
  [ -n "$cursor" ] || break
done
```

A cursor is opaque: do not build or keep one. A damaged one is a 400. The few
lists that page differently (`offset`, or a higher `limit`) say so in
[swagger.yaml](swagger.yaml).

## Limits

| What | Limit |
|---|---|
| Calls that work on hosts or read much at once: commands, file changes, bulk calls, collecting and exporting the inventory | 30 at once, then 10 a second, per user. All tokens of a user and MCP count together. |
| Failed sign-ins | 5 a minute per user name and address. After 10 in a row the user name is locked, for 30 seconds at first and up to 15 minutes. One address has 60 a minute over all names. Wrong sign-in codes count in the same way, per address. |
| Wrong [links to join or for a new password](permissions.md#links-to-join-and-for-a-new-password), and user names that are taken there | as failed sign-ins, per address. At most 200 links are open at a time. |
| `GET /api/v1/display`, with the link of a [display](big-screen.md#a-display-on-a-wall) | 30 a minute per link. A project has at most 20 displays. |
| Wrong current passwords when changing the password | 5 a minute per session |
| Wrong codes of the second factor | 5 in a row per user. Then they are locked, for 30 seconds at first and up to 24 hours. A recovery code still works, and ends the lock; a new password does not. |
| Wrong passkeys when signing in | 60 a minute per address. They lock no user. |
| [Passkeys](passkeys.md) | 20 per user |
| Hosts in one bulk call | 500 |
| A new password | at least as many characters as `min_password_length` of `GET /api/v1/auth/info` says (12 on new servers, 8 on those from before v2.14.0), at most 72 bytes, and not a common password, else a 400 `invalid_argument` with the reason. Older passwords go on working. |
| Size of a request body | 1 MiB, or what the operator set with `--max-request-size`; 16 KiB to sign in, 96 MiB for a plugin, no limit for a file written to a host. A larger one is a 413 `too_large`. |
| A new name of a user, project, role, token or preset, and a new description of an enrollment token | 255 characters, else a 400 `invalid_argument`. Longer ones from before stay usable. |
| Text in a request | UTF-8 without NUL. A NUL in the path, the query or a JSON body (`\u0000`) is a 400 `invalid_argument`. The content of files may hold any byte. |
| Time to send a request body | 30 seconds, except for a plugin or a file. Then the answer is a 408 `request_timeout`. |
| Time a command may take | 30 seconds unless `timeout_ms` says otherwise, at most 5 minutes |
| Output kept per host of a bulk command | 16 KiB of `stdout` and of `stderr` |

Past the first four the answer is 429 `rate_limited`, with the seconds to wait in
`Retry-After`. Ordinary reads are not limited. Do not ask for a list more often
than you need it; `GET .../hosts` sends an `ETag` and answers 304 to
`If-None-Match` when nothing changed.

## Tasks that take long

Commands, [scripts](scripts.md), [package updates](inventory/software.md#installing-updates), [SSH keys](inventory/access.md#adding-and-removing-keys), agent upgrades and plugin installs on many hosts are **tasks**, and so is a [host report](host-report.md#api).
Start one with `"async": true`; the answer is 202 with the task. It goes on when
your script or the server stops.

```sh
task=$(api -X POST "$SERVER/api/v1/projects/$PROJECT/agents/bulk/exec" \
  -d '{"agent_ids":["'"$AGENT"'"],"command":"uptime","async":true}' | jq -r .id)
tasks="$SERVER/api/v1/projects/$PROJECT/bulk_tasks"

while state=$(api "$tasks/$task") && [ "$(jq -r .state <<<"$state")" != finished ]; do sleep 2; done
api "$tasks/$task/hosts?state=failed,offline,unknown" | jq '.hosts'
```

`unknown` means that the server cannot say whether the command ran.
Canceling, retrying and all states are in [tasks](hosts.md#tasks).

Agent upgrades (`agent_upgrades`) always answer 202.

### Work on one host

These calls start something on one host, and answer before it is done:

| Call | Answer | How it ends |
|---|---|---|
| `POST .../hosts/{hid}/security-scan`, `.../config-audit` | 202 with a *resumable job*. 409 `already_running` with `active_job_id` if one of the same kind runs on the host | `GET .../resumable-jobs/{jid}`: `state` is `done`, `failed` or `cancelled`. Read the result with `GET` at the address of the call |
| `POST .../hosts/{hid}/reports` | 202 with a task ([host report](host-report.md#api)) | the task |
| `POST .../agents/{agent_id}/fs/delete`, `.../fs/trash` | 202 with a task. `paths` names up to 1,000 files and folders; to delete folders with what is in them set `recursive` | the task: `items` counts how many are dealt with, `removed` of its host counts what is gone, and names what stayed when you read that host alone |
| `POST .../hosts/{hid}/.../refresh`, `.../package-audit/check-files` | 200 with the result, or after two seconds 202 with `reading` | `GET .../hosts/{hid}/inventory/status`: `reading_since_unix` is gone. `last_error` says whether it failed. `waiting_task_id`: see below |
| Installing or upgrading a plugin, with `"async": true` | 202 with a task | the task |

A server does 500 readings and actions at a time, of which at most 400 are readings. If there is no place, a refresh waits as a [task](hosts.md#tasks) in place of being refused.
The answer is the same 202, and `reading` and the inventory status also have `waiting_task_id` until it starts. A client that waits
until `reading_since_unix` is gone needs no change. If `last_attempt_unix` is older than `reading_since_unix` was, it did not start:
the task says why. Cancel it with `POST .../bulk_tasks/{id}/cancel`.
Starting, stopping and restarting services and containers do not wait like this: without a place they fail after ten seconds, as before. Readings always leave them 100 places.

A scan waits while its host is offline, and after a restart of the server an audit goes on and a security scan begins again. It ends with an error when the token that started it expires or is revoked. So start one and read its result:

```sh
HOST=...                                         # an id from the list of hosts, not the agent_id
host="$SERVER/api/v1/projects/$PROJECT/hosts/$HOST"
jobs="$SERVER/api/v1/projects/$PROJECT/resumable-jobs"

job=$(api -X POST "$host/security-scan" | jq -r '.id // .active_job_id')
while now=$(api "$jobs/$job") && state=$(jq -r .state <<<"$now") && [[ $state =~ ^(running|waiting|paused)$ ]]; do sleep 2; done
[ "$state" = done ] && api "$host/security-scan" | jq .
```

To poll, a token also needs `hosts:read` for a job and `inventory:read` for the inventory status.

**Start, stop and restart of a container or service answer at the end**, as before. For a slow service under systemd that takes up to about 70 seconds; if it is
not done then, the answer has `"still_working": true`. They go on when your program leaves. While one runs, a second one on the same
container or service gets 409 `conflict`; a call for a service on several hosts is refused if one of them is busy with it.

### Programs from before v2.9.0

| Call | Before | Since v2.9.0 |
|---|---|---|
| `POST .../security-scan`, `.../config-audit` | 200 with the result | 202 with a job, or 409 `already_running` |
| `POST .../hosts/{hid}/reports` | 201 with the report | 202 with a task, which has the id of the report |
| `POST .../refresh` of an inventory, `.../check-files` | 200 with the result | the same, or 202 with `reading` |
| `POST .../inventory/compare/read` | the result of each host | a host that is not done has `reading` |
| Installing a plugin, when the end is not known | 202 | 200 with `status` `in_progress` |
| Start, stop, restart of a container or service | runs beside another | 409 `conflict` while another runs |

The [SDKs](sdk.md#from-v280-to-v290) of v2.9.0 have the new types.

## What stays stable

The API has the version of the server. **As long as version 2 is young, parts of
the API may go in a minor version**, such as 2.4. The
[changelog](../CHANGELOG.md) names each of them under *Removed*: read it before
you upgrade. Apart from what it names:

* A route, its `operationId`, a field, a query parameter or an error code is not
  removed, renamed or given another meaning, and a code keeps its status.
* A request that works keeps working: a new parameter is optional.
* There may be **more** at any time: routes, fields, error codes, values of a
  field such as `state`. Ignore what you do not know.
* A patch version, such as 2.4.1, removes nothing.

**Not promised:** the text in `error` and other text for people, the order of
JSON fields, the content of a cursor, limits and defaults, the routes that only
agents use, and anything that is not in [swagger.yaml](swagger.yaml). A security
fix may break a promise if there is no other way; the changelog says so.

**Also not promised:** operations with `x-web-ui: true` in
[swagger.yaml](swagger.yaml). They serve a page of the web UI, such as the
figures above a list or the preview in a dialog. They may change or go in any
version.
