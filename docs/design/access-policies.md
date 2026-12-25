# Roles and tokens as JSON, tokens for chosen projects (#625, #626)

**Status: decided, being built.** Part of #609. It leaves room for access to chosen hosts
by tag (#612).

**In short.** One small JSON document describes a role or a token. The form
and the JSON view edit the same document, and the server stores it in the
tables of today. There is only "allow". A token can also be limited to
chosen projects, later to addresses. `authz.Authorize` stays the one place
that decides.

## 1. The format

A role:

```json
{
  "version": 1,
  "kind": "role",
  "slug": "deployer",
  "name": "Deployer",
  "description": "Puts new versions on the hosts",
  "is_global": false,
  "is_project": true,
  "permissions": ["files:read", "files:write", "hosts:read", "projects:read"]
}
```

A token for two projects:

```json
{
  "version": 1,
  "kind": "token",
  "name": "deploy-web",
  "projects": ["web", "shop"],
  "permissions": ["files:*", "hosts:read", "projects:read"],
  "expires_in_days": 90
}
```

Later, a role for the hosts with a tag (#612):

```json
{
  "version": 1,
  "kind": "role",
  "slug": "web-operator",
  "name": "Web operator",
  "is_global": false,
  "is_project": true,
  "hosts": { "tags": ["role=web"] },
  "permissions": ["hosts:exec", "hosts:read", "projects:read"]
}
```

| Field | Rule |
|---|---|
| `version` | Required, `1`. |
| `permissions` | Required, not empty for a token. `files:*` means every `files:` permission there is now. It is written out when saved, so an upgrade adds nothing. No other pattern, and no `*` alone. |
| `projects` | Tokens only, required: a list of slugs, or `"all"` for every project of the owner, future ones too. An empty list is an error. |
| `expires_in_days` | Only when creating; 1 to 365, 90 without it. |
| `addresses` | Tokens only: `["203.0.113.0/24", "2001:db8::7"]`. Without it: from anywhere. An empty list is an error, and so is a range written from its middle (`203.0.113.7/24`). |
| `host_user` | Roles in projects only: the user of the hosts as whom people with the role work ([#618](run-as-user.md)). Without it: the user of the agent. An empty text or a number is an error. |
| `hosts` | With #612. A host must have **all** of the tags, written as in the filter of the host list: `key` or `key=value`. |
| `$schema` | Allowed and ignored, for editors. |

- **An unknown field is an error**, never ignored: it may be a limit that
  this server does not know, and the result would allow more than was
  written. So a new limit needs no new version. The version changes only
  when a field gets another meaning.
- The parser also refuses a field given twice or in other letter case. Go's
  `encoding/json` would accept both, and the reader would see something else
  than what is saved.
- Slugs, not ids, so that a document reads well in Git and works on another
  server. The server stores ids: a new project with an old slug gets nothing.
- The document never has a secret or a token id.
- Limits: 64 KiB, 200 projects, 50 address ranges.

### Why no Deny, and no conditions

- AWS joins many policies on one user, so it needs a Deny that wins over
  [every Allow](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_evaluation-logic.html).
  Here a user has one role in a project. "Operator, but no deleting" is the
  list of operator without one line.
- With only "allow", the list is the whole answer to "what can this do?".
- Free conditions fail quietly. In AWS, a variable such as
  `${aws:username}` in a policy with the older version is
  [plain text](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_elements_version.html).
  Ours are a few fields with one meaning each; all of them must hold.
- To look at again when a user can have several roles in one project, for
  example from the groups of a company directory.

## 2. Tables and migration

| Document | Today | New |
|---|---|---|
| Role | `roles`, `role_permissions` | nothing |
| Permissions of a token | `auth_tokens.scopes` | nothing |
| `projects` | – | `auth_tokens.all_projects` (default 1), table `token_projects(token_id, project_id)` |
| `addresses` | – | `auth_tokens.addresses` (default empty), migration 000117 |
| `hosts` | `host_tags` exists | with #612 |

The JSON itself is not stored: it is made from the rows, so the two cannot
differ. Migration **000115** adds the column and the table; it only expands,
and the same SQL must work on PostgreSQL.

- **`all_projects` is a column of its own.** If "no rows" meant "all", then
  deleting the last project of a token would open every other one.
- **Existing roles** do not change at all.
- **Existing tokens** get `all_projects = 1`. Up to v2.3.0 two old kinds kept wider
  rights: scopes that counted over MCP only, and no scopes. Since v2.4.0 the
  scopes of every token count everywhere, and one without scopes reads only what
  every signed-in user may. `scopes_enforced` stays for a server of v2.3.0 on the
  same database: a new secret and every edit set it.
- **An older server must refuse a limited token, not ignore its limit.**
  Old and new replicas share the database during a rolling update, and an
  older server also starts on the new tables. So the stored hash of a limited
  token has a mark in front. An old server finds a wrong secret and answers
  401. Setting or taking off the mark needs no secret, so an existing token can
  get a limit and lose it again. Addresses have a mark of their own, as there may be
  servers that know only the limit to projects.

## 3. Who decides

`authz.Authorize` already decides for every way in. The limit goes there,
before the role is looked up; nothing else learns about it.

| Way in | Reaches `Authorize` through | To change |
|---|---|---|
| REST, CLI, Python client | authorize interceptor | – |
| MCP | the same operations | – |
| Lists over projects, host by name | `VisibleProjects` | It drops projects outside the limit |
| `list_projects` | its own query | Use `authz.Projects`, as `VisibleProjects` does |
| Port forwarding, terminals, transfers | the interceptor, then again every 15 s (`mayStillUse`) | – |
| Bulk tasks | `storedCaller`, before each host | Load the limit |
| Schedules, resumable jobs | `storedCaller`, before a schedule starts its jobs | – They belong to the user who made them, as in the web UI: checked against the rights of that user, not those of the token |
| Live events | `CanSeeProject` | – |

**One constructor.** A token principal is put together in several places
(`operations_adapter.go`, `ops_schedule_firing.go`, `ops_tunnels.go`). One
that forgets the limit would be open. So `Principal` gets
`Limits`, filled by one function (`SetToken`) from the stored token, and
`Authorize` refuses a token whose limits are nil.

**A limited token** is also refused for every server permission and
server-wide list: `admin:*`, `projects:create`, `projects:delete`. The check of
the document says so already. The account of its owner is closed to every
token, limited or not: password, sessions, tokens (403, `session_required`).
A token can only end itself.

**Addresses** (step 3) belong to the question "is this token good here?", so
they are checked in `TokenVerifier.Verify`, which gets the client address as a
new argument; the compiler then finds every caller. The WebSocket ticket and
the code of a tunnel stand for a token and need the same check. The answer is
403 and names the address the server saw, but only for the right secret. A
refused try counts as no use of the token. With the right secret it is noted in
the activity log (`pat.wrong_address`), one row per address and hour: the token
may be stolen. New addresses end what the token has open from elsewhere: a
terminal, a tunnel, a transfer, `/notify`. A bulk task that runs goes on.

### Nobody gives more than they hold

- Form, JSON and API call the **same operations**: `create_role`,
  `update_role`, `issue_pat` and a new `update_pat`. A pasted document has no
  path of its own.
- **Role:** as today. The caller holds every permission it has and gets, on
  the server and in each project where a member has the role.
- **Token:** each permission must be held in at least one of its projects, a
  server permission in the global role. Where it is not held, the page warns
  and the call is refused: a token counts only within its owner's role, at
  each use.
- Only a browser session creates or edits a token.
- `files:*` is written out first and checked after. If the caller lacks one
  of the permissions, the document is refused, not quietly made smaller.

### The API

| Call | |
|---|---|
| `POST /api/v1/access/check` | Checks and changes nothing: the document as it would be saved, what is added and removed, problems with their place (`/permissions/3`), warnings. It asks the operation itself (`Check`), so its answer is the one saving gives |
| `GET /api/v1/access/schema.json` | JSON Schema, made from the Go types and the permissions of this server |
| `POST /admin/roles`, `POST /account/pat` | Also take a document; `version` tells it from today's body, which stays |
| `PUT /admin/roles/{slug}`, `PUT /account/pat/{tid}` | Replace by a document. With `If-Match`, 409 if somebody saved in between, so that the changes shown are the changes made |

A role document with another slug than the role being edited is refused.
The activity log gets what was added and removed; today it has only the new
list.

### Lockout

A refused change changes nothing, and the check is in its transaction.

| Change | Answer |
|---|---|
| `admin` loses an `admin:*` permission | Refused |
| The last admin of a project is removed, deleted or gets another role | Refused |
| A role loses `projects:settings` and a project has no other admin | Refused |
| The last global admin is deleted or gets another role | Refused |
| Somebody takes `admin:roles` from their own role | Allowed after a clear warning: a global admin can repair it |

## 4. Form and JSON view

A page instead of a dialog, with **Form | JSON** at the top. The right column,
below on a phone, says in plain words what the token can do or what changes.

The form asks for each kind of thing: **None, View, Change**. The names of the
permissions stay visible in small print.

| Kind | View | Change adds |
|---|---|---|
| Projects | `projects:read` | `projects:settings` |
| Hosts | `hosts:read` | `hosts:annotate`, `hosts:enroll`, `hosts:manage`, `hosts:upgrade` |
| Files | `files:read` | `files:write`, `files:delete` |
| Inventory | `inventory:read` | `inventory:refresh`, `inventory:accept`, `inventory:policy` |
| Alerts and scans | (with Hosts) | `alerts:ack`, `alerts:manage`, `hosts:scan` |
| Plugins and agent logs | `plugins:read`, `hosts:logs` | `plugins:manage` |
| Recordings | `recordings:read` | `recordings:manage` |
| Activity | `activity:read`, `activity:export` | – |

- **Ticked one by one**, never part of a level: `hosts:exec`, `rpc:invoke`,
  `tunnels:open`, `inventory:secrets`, `inventory:history`,
  `recordings:read-input`, `projects:secrets`, `projects:pki`; for a global role also the server
  permissions.
- A level gives what the caller holds of it; the rest is grey and says why.
- A choice that is no level shows as **Custom** with its boxes. So every
  document can be shown in the form, and switching loses nothing. While the
  JSON has an error, the switch is off and says why.
- The table is in Go beside the actions. A test fails if a permission is in
  no row.
- The JSON view is the CodeMirror that the UI has already. Errors are marked
  in their line, with a suggestion for a typing mistake.

| Drawing | Shows |
|---|---|
| `1-token-form` | A new token, with templates (step 2) |
| `2-token-json` | Pasted JSON with two mistakes and `files:*` |
| `3-role-form` | A role, with a custom choice and a permission one cannot give |
| `4-role-json` | The same role as JSON, with what changes |
| `5-token-use` | Used and refused permissions, new secret (steps 4 and 5) |

## 5. What is worth taking over

Sizes: S is one small pull request, M a normal one, L several.

| From | What | Size | |
|---|---|---|---|
| GitHub | Chosen projects | M | Step 1 |
| Stripe | None, read, write for each kind | M | Step 1 |
| AWS | JSON, checked before it is saved | M | Step 1 |
| Stripe | Templates | S | Step 2: read only, monitoring, deploy files. For AI agents the form points to their own page, which has templates |
| GitHub | [Link that fills the form](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens) | S | Step 2: the document after `#`, so it is in no server log |
| Stripe | Address ranges | S to M | Step 3 |
| AWS | [Last use](https://docs.aws.amazon.com/IAM/latest/UserGuide/access_policies_last-accessed.html) of each permission, refused ones too | M | Step 4 |
| Stripe | [New secret with overlap](https://docs.stripe.com/keys), there up to 7 days; notice before the end | M | Step 5 |
| GitHub | An admin approves each token | M | No: a token never does more than its owner |
| Stripe | Countries, networks (ASN), anonymous proxies | L | No: needs outside data that ages |
| GitHub | Tokens without an end | S | No: a year at most, as today |
| GitHub | Header with the needed permission | S | No: our 403 names it |
| AWS | Deny, conditions, several policies for one user | L | No, see section 1 |

**First version: step 1.** Tokens for chosen projects, the form with levels,
the JSON view for roles and tokens, editing a token. Server first, then UI. Each later step is useful alone:

1. **Step 1 (L).** As above.
2. **Templates and link (S).** The link only fills the form and never names
   projects; the person chooses those and presses Create. It ticks no permission
   for the whole server, and the page names those it asks for. The page says that
   a link filled it. A template sets the permissions only, and gives what the
   user holds of it. If a link has something the form cannot show, nothing is
   filled in: it may be a limit that this server does not know.
3. **Addresses (S to M).** Behind a proxy that is not in `--trusted-proxy`, every
   client has the proxy's address, so the form shows the address that the
   server sees now, and offers it, or for IPv6 its /64, as an address changes
   within it. The verifier gets the address and stores it as
   `last_used_ip`, too.
4. **Used and refused (M).** One row for each token and permission with the last
   use, the last refusal and a count, collected in memory and written once a
   minute. The activity log is no source: it leaves out reads over REST.
   Looking up what one may do (`HeldIn`) does not count as use.

   `Authorize` itself notes both, so no way in can forget it. A result that has
   more in it by a permission (`Uses`: values of the environment) counts, a hint for
   the page (`Can`: `can_edit`) does not. A test calls every route and tool with a
   token that holds everything, and again with only what was noted. A refusal
   counts if a permission was missing, not if the project was another one.
   Migration 000119 makes the table; its date is where the knowledge begins, and
   the page advises to take something off only after 32 days.
5. **New secret (M).** The old hash stays valid until a time; both are
   checked. Revoking ends both. The page shows a notice from 14 days before
   the end. Never more than two secrets work: another new one ends the one from
   before the last. Id and limits stay. The owner may choose a new end with the
   bounds of a new token; the old secret does not get longer by it.

   The old hash is in columns of its own (migration 000120), so an older server
   refuses the old secret at once and takes the new one. What is open knows
   the beginning of the hash it was opened with (`optoken.SecretID`), so it ends
   with its secret: a terminal, a tunnel, `/notify`, a ticket. A bulk task
   belongs to the token and goes on; after misuse, revoke the token.
6. **Hosts by tag (L, #612).** `Authorize` checks the tags of each host. A
   list, search or export over a project is refused for a limited caller until
   it filters by host, so a forgotten one is closed, not open. A tag that a
   limit uses may be changed only with `projects:settings`, since changing it
   now gives access.

## 6. Tests and threats

Tests of step 1:

- `internal/server/access` calls every route and MCP tool with a token for
  project A: nothing of project B, no server permission, no account call.
- The same limit for a tunnel, a terminal, a bulk task and live
  events; making the token smaller ends those that run.
- A token principal without limits is refused.
- Migration on SQLite and PostgreSQL: an old token gets the same answers before
  and after. (Since v2.4.0 the scopes of every token count everywhere.)
- The verifier of the release before refuses a limited token.
- Deleting the last project of a token leaves it with none.
- Parser: unknown field, double field, other letter case, wrong version,
  empty lists; fuzzed. Document to rows and back gives the same document.
- `check` and saving agree for each kind of caller; a pasted role with one
  permission too many changes nothing.
- UI: document to form and back; axe and 390 px.

| Threat | Answer |
|---|---|
| A stolen token (A2) | Fewer projects, later addresses; it cannot end its owner's sessions |
| A pasted document gives more than it seems | Strict parser, `*` written out, changes shown, sensitive permissions marked |
| The secret of a token leaks | A new secret; the old one ends at once, with what was opened with it. The page shows its last use |
| A link gets somebody to create a strong token for an attacker | It creates nothing, names no project and ticks nothing for the whole server; the secret is shown only to the person. A person who then passes it on is not stopped |
| Asking for slugs to learn which projects exist | "Does not exist" and "you are not in it" have one answer |
| A project admin gives themselves more through a role | Roles need `admin:roles`, and nobody gives more than they hold |
| A limit is lost by an old replica or a new code path | The other hash; nil limits are refused |
| Whoever changes tags gives access (#612) | `projects:settings` for tags in use |

A limited token with `hosts:exec` still has the agent's account on every host of
its projects (R-2). A preview link made with a token works for 5 minutes from
any address.

### Before the merge

The branch starts from `main` at 218deeb1 and waits for v2.0.0.

**Migrations.** 000115 (projects), 000117 (addresses), 000119 (used permissions)
and 000120 (new secret). The numbers between belong to other branches, 000118 to
#634. `TestMigrationLint` fails until they are all there; if one is given up,
the later ones need new numbers: in the file names, in this document, and for
000119 in `permissionUseMigration` (`internal/storage/token_permission_use.go`).

**Generated files.** Do not merge these by hand; take one side and make them anew:
`docs/swagger.json`, `docs/swagger.yaml` and `schema.gen.ts` with
`task --force gen -- swagger`, `website/src/i18n/zh.json` with
`node scripts/zh.ts --done docs/zh/api.md` in `website/`, for each guide whose
translation was compared.
`website/data/since.json` follows the git tags (`pnpm since`): with v2.0.0-rc.3 or a
later tag the docs lint of this branch fails until `main` is merged.

**To do in the merge.**

- v2.0.0 limits new names to 255 characters (`nameFits` in
  `internal/operations/names.go`, `NAME_MAX` in
  `desktop/frontend/src/lib/names.ts`). Call it in `applyTokenDocument` and
  wherever a role document is saved, only for a new or changed name. Put
  `maxLength` on the name in `TokenFields.tsx` and `RolePage.tsx`, and add a test
  case for `PUT`.
- #610 has `session_required` as well: keep one constant and one row in the table
  of `docs/api.md`.

**What nobody has tried.**

- The Helm chart check, as there was no Helm.
- The migrations on a copy of a real, large database; only on test data.
- A rolling update or a rollback in a real cluster. Two servers of different
  versions (steps 4 and 5) were tried by hand on one machine.
- The macOS and Windows desktop apps; the pages were looked at in Chromium.

## Decisions

1. **Only "allow", no "forbid".** An operator who may delete no files gets a
   copy of the operator role without that line.
2. **The form asks for the projects of a new token**, and nothing is chosen in
   advance. "All" stays possible.
3. **The limit to tagged hosts belongs where a person is added** (#612): Li is
   Operator, only on hosts with the tag web. A project's admin cannot make
   roles. The JSON keeps its field `hosts`.
4. **No token changes the account of its owner**, whatever its kind and age.
5. **After the first version**: templates and link, addresses, used
   permissions, new secret, hosts by tag.
6. **An old and a new secret both work for 24 hours**, up to 7 days to choose,
   with a button to end the old one now.
