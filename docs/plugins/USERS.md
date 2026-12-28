# Installing + managing Platypus plugins

This guide is for **operators** — Platypus admins who install plugins
onto their fleet's agents. Plugin authoring is in
[AUTHORS.md](AUTHORS.md); the security model is in
[SECURITY.md](SECURITY.md).

## What plugins do

A plugin extends one specific agent's RPC surface. Once installed on
agent A, the server can call the plugin's exported methods on A;
calls to agent B that doesn't have it return `plugin_not_installed`.

Each plugin runs in a WebAssembly sandbox, can only do what its
manifest declared (and what you confirmed at install time). The
plugin author also sets a limit for the time and the memory of each
call. A misbehaving plugin can't break out — worst case it
returns errors or burns its own per-call deadline.

## Trusting a publisher

Every install carries the publisher's public key next to the signed
wasm, and the agent verifies the signature with it. The agent then
pins the key to its key id, trust on first use: the first install
under a key id stores the key under
`~/.platypus/agent/plugins/publishers/<keyid>.pub`, and a later
install that presents a different key for the same key id is refused
with `publisher_key_conflict`. The system publisher's key is compiled
into the agent and cannot be replaced this way.

Pinning does not stop a new key id from being accepted by the agent,
so the server vets keys first (#475): it installs only builds signed
by a key it trusts. The system publisher key and the keys the
configured marketplace index lists for a plugin are trusted
implicitly; any other key needs a server admin (`admin:settings`) to
trust it. Get a publisher's `.pub` through a channel you trust (the
author's website, a signed email) and check its key id first.

What an admin does:

- **See the keys**: `GET /api/v1/plugins/publishers` lists the system
  key, the marketplace keys and every key the server has seen (in an
  install, or on an agent), with its status (`system`, `trusted`,
  `marketplace`, `unknown`) and who first used it. It is paged
  (`?limit=`, default 50, at most 200; `?cursor=` from `next_cursor`),
  the system key first, then by key id.
- **Trust a key**: `PUT /api/v1/plugins/publishers/<key_id>` with
  `{"pubkey": "<contents of the .pub file>", "name": "Acme"}`.
- **Stop trusting it**: `DELETE /api/v1/plugins/publishers/<key_id>`.
  Plugins already installed keep running; new installs are refused,
  also of plugins that the marketplace index lists with the key.
- **Allow unknown publishers** (setting
  `plugins.allow_unknown_publishers`, Admin settings, Plugins): off on
  a fresh deployment, on for a deployment upgraded from before the
  list existed. Turn it off once the keys your fleet uses are trusted.

In the web UI all of this is on **Admin → Plugin publishers**: the
keys and their status, **Trust…** (paste the `.pub`; the dialog reads
the key id from it and refuses a key whose id is not the listed one),
**Stop trusting**, and the **Allow unknown publishers** switch.

Everywhere a plugin is shown (the host's Plugins view, the marketplace,
and the install dialogs) a badge names its publisher's status:
**system**, **trusted publisher**, **marketplace** or **unknown
publisher**. The marketplace dialogs show **marketplace** (the index
lists the key); **Install from files** asks the server
(`POST /api/v1/plugins/inspect` answers `publisher_status` too).

An install signed by a key the server does not trust fails with 409
`publisher_not_trusted` and names the key id: ask a server admin to
trust it. `publisher_key_conflict` (409) means the server already
knows that key id with another key. Ids that start with `com.platypus.`
are reserved for the plugins that come with Platypus: a build with such an
id and another key is a 400, whether or not its key is trusted, and an
index entry like it is ignored (the server's log names it).

## Installing on one agent

Plugins from the marketplace are installed from the host's **Plugins**
tab (**Install from Marketplace**). Before anything is installed, on one host or
many, a dialog shows what the version asks for: every command, path and address
of its signed manifest. The server installs only the files that were shown; if
the marketplace gives others by then, it refuses (`build_changed`) and you look
again.

From a terminal, one command does the same on one host or many ([more](../command-line.md#install-a-plugin)):

```bash
platypus-cli plugin install fail2ban --host web-1
platypus-cli plugin install fail2ban --tag role=web
```

### Included with the server

Most plugins of Platypus are on every host. [Web servers](WEB_SERVERS.md) and
[Databases](DATABASES.md) come with the server too, but you choose the hosts: **Install** in
the list *Available* of a host's **Plugins** tab, or the **Marketplace** page under
*Included with the server*, also when no marketplace is set up, or `platypus-cli plugin install sys-databases-linux --host HOST`. The dialog shows every
command and path before the install, and everything is ticked: untick what the plugin shall not do.
**Permissions…** in its menu opens the same dialog again later, and an installed plugin that lacks
one says so.

New versions come with a new server. A host that has the plugin gets one by itself if it asks for
nothing more than the installed one. If a command, a path or a permission is new, or the plugin is
switched off, the host keeps its version, and **Update** shows the change to approve.

### Built by you or a colleague

A plugin you or a colleague built
and signed (see [AUTHORS.md](AUTHORS.md)) is four files:

- `plugin.yaml`, the manifest
- `<name>.wasm`
- `<name>.wasm.minisig`, its signature
- the publisher's public key, the `.pub` that `platypus-cli plugin
  keygen` wrote. The manifest only names the key (`signature.key_id`),
  so the key itself comes with the files.

Three ways to install them, all through the same route and all
needing `plugins:manage` in the project (built-in role: admin; see
[permissions](../permissions.md)): the web UI, `platypus-cli` and
REST. To install on many agents at once, see
[below](#installing-on-many-agents).

### Web UI

On the host's **Plugins** view, click **Install from files** and pick
or drop the four files (all at once or one by one; they are recognised
by extension). The dialog shows the plugin id, version, publisher key
id and requested capabilities read from the manifest, and refuses a
`.pub` whose key id is not the one the manifest names. **Review
capabilities** opens the usual capability dialog; nothing is granted
unless you tick it. An agent too old for the plugin is refused at
once (HTTP 409 `needs_agent_upgrade`). Else the install becomes a [task](../hosts.md#tasks), whose page opens and explains a failure, such as
a bad signature or a key that conflicts with the one the agent pinned. When the install would widen the scope of a
plugin the host already runs, the dialog shows the change and asks you
to approve it (see [Approval](#upgrading-and-rolling-back)).

### CLI

```sh
export PLATYPUS_TOKEN=pat_...      # Account → Tokens in the web UI
platypus-cli plugin install \
    --server https://platypus.example.com \
    --project <project-id> --agent <agent-id> \
    --pubkey ~/.platypus/keys/me.pub \
    --grant fs.read,net.http \
    ./disk-monitor
```

`--host web-1`, with the name of the host, can stand in for `--agent`. The argument is the plugin directory (the command reads `plugin.yaml`,
then the `runtime.entry` wasm and `signature.sig_file` it names, and a
single `*.pub` there unless `--pubkey` is given), or the files
themselves. Capabilities are granted only with `--grant`: `all` for
everything the manifest requests, or a comma list; without it the
plugin is installed with none and the command says so. The command
checks the signature and the manifest's key id locally before
uploading, prints the agent's install phases, and exits non-zero on
any failure. `--ca <file.pem>` trusts a private CA for the server's
certificate; `PLATYPUS_SERVER` can stand in for `--server`.

### REST

The endpoint is
`POST /api/v1/projects/:pid/agents/:agent_id/plugins`. Body shape
(all three artefact bytes are base64):

```json
{
  "plugin_id": "com.acme.disk-monitor",
  "version": "1.4.2",
  "publisher_pubkey": "untrusted comment: ...\n<base64>\n",
  "manifest_b64": "<base64 of plugin.yaml>",
  "wasm_b64": "<base64 of disk_monitor.wasm>",
  "signature_b64": "<base64 of disk_monitor.wasm.minisig>",
  "granted_capabilities": ["fs.read", "net.http"]
}
```

The server pushes the bytes through a `STREAM_TYPE_PLUGIN_MGMT`
stream to the agent. The agent walks the install pipeline and
streams progress back; the response body is the full progression, or with
`"async": true` the [task](../hosts.md#tasks) that installs it:

```json
{
  "status": "installed",
  "plugin_id": "com.acme.disk-monitor",
  "version": "1.4.2",
  "progress": [
    { "phase": "PHASE_RECEIVE" },
    { "phase": "PHASE_VERIFY_SHA", "bytes_done": 81920, "bytes_total": 81920 },
    { "phase": "PHASE_VERIFY_SIG" },
    { "phase": "PHASE_EXTRACT" },
    { "phase": "PHASE_LOAD" },
    { "phase": "PHASE_INSTALLED" }
  ]
}
```

`status` is one of `installed` / `failed` / `in_progress`. Failed
installs include a terminal frame with `error_code` +
`error_message` (e.g. `signature_mismatch`, `manifest_changed`, `manifest_invalid`,
`capability_overgrant`).

### Operator-side curl helper

```sh
curl -X POST https://platypus.example/api/v1/projects/proj-abc/agents/agent-123/plugins \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d @<(jq -n \
    --arg pid "com.acme.disk-monitor" \
    --arg ver "1.4.2" \
    --arg pub "$(cat me.pub)" \
    --arg man "$(base64 -w0 plugin.yaml)" \
    --arg wasm "$(base64 -w0 disk_monitor.wasm)" \
    --arg sig "$(base64 -w0 disk_monitor.wasm.minisig)" \
    '{ plugin_id: $pid, version: $ver, publisher_pubkey: $pub,
       manifest_b64: $man, wasm_b64: $wasm, signature_b64: $sig,
       granted_capabilities: ["fs.read", "net.http"] }')
```

### Capability confirmation

`granted_capabilities` is the **enforced** capability set, not the
manifest's request. A plugin manifest that asks for
`["fs.read", "net.http", "exec"]` but is installed with
`granted_capabilities: ["fs.read"]` will:

- Successfully install (no overgrant — granted ⊆ requested).
- Have `host_fs_*` calls succeed (within the path allowlist).
- Have `host_http` and `host_exec` return `capability_denied`.

This is the correct posture when you trust an author's intentions
but want belt-and-braces: grant the minimum the plugin actually
needs to work; widen later if reports of broken functionality come
in.

The agent rejects an install whose `granted_capabilities` includes
an entry the manifest doesn't request (`capability_overgrant`) — you
can't grant more than the plugin asked for, only less.

## Setting up a marketplace

A new server has no plugin index, and its **Marketplace** page says so. From v2.10.0
on, that page also offers the [official directory](#the-official-directory). You do not need
either for the built-in plugins, which hosts get automatically, nor for a plugin
you [install from files](#web-ui).

To list your own plugins there, publish an index and start the server
with `PLATYPUS_PLUGIN_INDEX` (or `--plugin-index`) set to its
`https://`, `http://` or `file://` address. The server fetches it on
start and then every `PLATYPUS_PLUGIN_INDEX_REFRESH_INTERVAL` (15
minutes); **Sync index** on the page, for server admins, fetches it at once.
The index is one JSON file with an entry per plugin version:

```json
{
  "plugins": [
    {
      "plugin_id": "com.example.hello",
      "version": "1.0.0",
      "latest_version": "1.0.0",
      "name": "Hello",
      "publisher_key_id": "<key id>",
      "publisher_pubkey_b64": "<base64 of the .pub file>",
      "manifest_url": "https://plugins.example.com/hello/1.0.0/plugin.yaml",
      "wasm_url": "https://plugins.example.com/hello/1.0.0/hello.wasm",
      "signature_url": "https://plugins.example.com/hello/1.0.0/hello.wasm.minisig",
      "wasm_sha256_hex": "<sha256>",
      "capabilities": ["fs.read"]
    }
  ]
}
```

The server fetches the builds itself, so where they may be is limited: on
the index's own host, wherever that is (an internal mirror works), or at
a public address, redirects included. For builds on another internal
host, allow its address with
[`--allow-internal-address`](../configuration.md). `file://` URLs work only
in an index that is itself a `file://`, for files in its directory. An
index may be 16 MiB. Behind an `HTTPS_PROXY` the server checks the
addresses it can resolve and leaves other names to the proxy.

An index needs `wasm_sha256_hex` for each version; without it the version is
listed, but not installed. With `manifest_sha256_hex` the server compares
`plugin.yaml` as well. Addresses may be relative to that of the index.

The page says whether the index is signed. Yours need not be, and a signature
with a key of your own does not count. But when a server once got an index
signed by Platypus from an address, it takes only signed ones from there.

The keys an index lists are trusted for its plugins
([publisher trust](SECURITY.md#server-publisher-trust)), so use one you
control. That ends when the server starts with another index or none: it
then forgets what the previous one listed. Installed plugins run on; to
install or upgrade them, an admin trusts their key, or the new index lists
it.

### The official directory

It lists plugins, also by other people, that somebody has reviewed
([how](PUBLISHING.md#for-the-reviewer)), which is no promise that they are
harmless. From v2.10.0 on:

- It is off until a server admin presses **Use the official directory** on the
  **Marketplace** page. The setting is `plugins.official_index`.
- The server then asks the Platypus website for the list once a day, and for
  the files of a plugin when you install it. The website sees the server's
  address, the time, and which plugin it is. No id, name or version is sent.
- Turning the setting off removes the list, and with it the trust in the keys
  it named. Installed plugins run on, and withdrawn versions are no longer marked.
- The server takes the list only when Platypus has signed it and when it is not
  older than the last one. Otherwise the page says what is wrong, and the
  server keeps the list it had.
- When the website cannot be reached or has no list yet, the page says that and
  nothing else changes. The server tries again once an hour.
- An index set with `PLATYPUS_PLUGIN_INDEX` is used instead.

### Withdrawn versions

An index can withdraw a version, for example because it does harm. A server
that uses the index then stops offering the version and says why it was
withdrawn:

- on the **Overview**, for those who may manage plugins;
- above the list of **Hosts**, with links to the hosts that run it;
- on the host's **Plugins** tab, with a button to remove it;
- before you install it from files.

Nothing is removed by itself, and the plugin runs until you remove it. The
marks go away when the index is turned off. In an index of your own, add:

```json
"withdrawn": [{"plugin_id": "com.example.hello", "version": "1.0.0", "reason": "sends data away"}]
```

Plugins that come with Platypus cannot be withdrawn this way.

### A copy without internet

A server without internet can use a copy: put `index.json`,
`index.json.minisig` and the directories of the packages beside each other, on
a host inside or in a directory of the server, and set `PLATYPUS_PLUGIN_INDEX`
to the address of `index.json`. The signature is checked in the same way.

## Installing on many agents

To install one build on a group of hosts, tick them in the host list and
choose **Install plugin…**, or filter the list by a tag and use
**Bulk actions → Install plugin…**: pick a
marketplace version or the same four files as **Install from files**,
grant the capabilities once for all hosts, untick hosts you want to
leave out and confirm. The server sends the build to four agents at a
time (at most 500 per call). The install is a
[task](../hosts.md#tasks): its page under *Activity → Tasks*
shows what became of each host, it goes on after the tab is closed or
the server restarts, and the hosts that missed out can be retried later.
The REST route is
`POST /api/v1/projects/:pid/agents/bulk/install_plugin`, with the same
artefact fields as the single-agent body above plus `agent_ids` and
`source` (`inline`, `marketplace`, or `system` for a plugin that comes with the server).
With `"dry_run": true` it only says what would become of each host. It needs `plugins:manage` and every agent in the project.
Details, statuses and an example:
[hosts: install a plugin](../hosts.md#install-a-plugin).

## Upgrading and rolling back

An upgrade installs another marketplace version of a plugin a host
already runs; a rollback is the same call with an older version. Both
need `plugins:manage` and go through the publisher check above.

**Which plugins have updates.** The server keeps a snapshot of what each
host runs, written whenever it lists an agent's plugins (the plugin
list, an agent connecting, an install, upgrade or uninstall). It is a
cache for overviews only; every upgrade decision lists the agent live.

```
GET /api/v1/projects/:pid/plugins/updates?limit=50&cursor=…
```

needs `plugins:read` and returns, per plugin and publisher key, the
versions the project's hosts run and how many hosts run each (newest
first), the newest version the marketplace lists signed by **the same
key**, and how many hosts run an older one. Versions compare as semver
(`1.10.0` is newer than `1.9.0`). A plugin whose installed key the index
does not list for it is never offered an update, so an index cannot
swap the publisher of an installed plugin through this list.
`behind_agent_ids` lists the agents of those hosts (at most 500, by
agent id), so a client can upgrade them in one bulk call;
`online_hosts_behind` counts those that are online.

```json
{
  "plugins": [
    {
      "plugin_id": "com.acme.disk-monitor",
      "publisher_key_id": "abcdef1234567890",
      "publisher_status": "marketplace",
      "installed": [{ "version": "1.4.2", "hosts": 3 }, { "version": "1.3.0", "hosts": 1 }],
      "latest_version": "1.5.0",
      "hosts_behind": 4,
      "online_hosts_behind": 3,
      "behind_agent_ids": ["a1", "a2", "a3", "a4"]
    }
  ],
  "next_cursor": "…"
}
```

**Preview.** Before changing anything, preview what the version would do
on one agent:

```
POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade_preview
{ "version": "1.5.0", "granted_capabilities": [] }
```

The answer (`plugins:read`) has `from_version`, `to_version`,
`direction` (`upgrade`, `downgrade` or `reinstall`), the publisher
key's status and whether it is allowed, whether the agent can run the
build (`compatible`, `incompatible`), the `scope_change` and
`needs_approval`.

**Grants.** An upgrade keeps the capabilities the host granted that the
new version still requests. Families the new version requests for the
first time (`scope_change.newly_declared`) stay ungranted unless you
list them in `granted_capabilities`; granted families it no longer
requests are dropped (`revoked`).

**Approval.** When the new version may do more than the installed one,
the upgrade needs your approval: a capability family granted for the
first time (`added_families`), a granted family reaching new paths,
commands or hosts (`widened`), a different publisher key
(`publisher_changed`), or an agent that does not report the installed
plugin's scope (agents built before this change: `known: false`, and
`scopes` shows the whole new scope). Without approval the server answers

```
409 { "error": "…", "code": "scope_change_needs_approval",
      "plugin_id": "…", "version": "1.5.0", "scope_change": { …, "digest": "3f2a…" } }
```

and sends nothing. Review the change and send it again with
`"confirm_scope_change": true` and `"scope_digest"` set to the
`scope_change.digest` you reviewed:

```
POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade
{ "version": "1.5.0", "confirm_scope_change": true, "scope_digest": "3f2a…" }
```

The digest names that exact change (versions, keys, granted families
and every added entry): if the host changed in between, the digest no
longer matches and you get the 409 again with the new change. A
narrower or unchanged scope needs no approval. The plugins of Platypus that
every host has are exempt: the server upgrades them on connect and records a
widening (see [SECURITY.md](SECURITY.md#scope-changes-on-upgrade)). Installing a
plugin over itself with the install routes is an upgrade too, and needs
the same approval.

The upgrade answers like an install, plus `from_version` and the
`scope_change` it applied; the activity log records `plugin.upgrade`.

**Many hosts.** `POST /api/v1/projects/:pid/agents/bulk/upgrade_plugin`
takes `agent_ids`, `plugin_id`, `version`, `granted_capabilities` and
the approval fields, fetches the build once and upgrades each host
like the single call (each keeps its own grants). Besides the bulk
install statuses, a host can be `up_to_date` (it runs that version
from the same key), `needs_approval` (its change needs approval and
was not approved; the row carries `from_version` and `scope_change`) or
`failed` with code `plugin_not_installed`. In a bulk call
`confirm_scope_change` needs `scope_digest`: it approves the hosts
whose change has that digest, and every other host whose scope widens
reports `needs_approval` and gets nothing. Hosts that run the same
version with the same grants share a digest, so one review covers
them. The activity log records `plugin.upgrade.bulk`.

The upgrade is a [task](../hosts.md#tasks) too. With
`"async": true` the call answers 202 with it at once; the task's hosts
then carry the same rows, and
`POST /api/v1/projects/:pid/bulk_tasks/:id/retry` with
`confirm_scope_change` and a `scope_digest` approves that change and
upgrades just the hosts waiting for it, from the same build. The
publisher key and each host's scope change are checked again when the
host's turn comes: a key that lost its trust meanwhile gives `failed`
with code `publisher_not_trusted`.

**Web UI.** On the host's **Plugins** view a plugin with a newer
marketplace version from the same key shows **Update to v…**; the row
menu's **Change version…** opens the same dialog for any listed
version (older ones roll back). The dialog previews the version on the
agent and shows the publisher, whether the agent can run it, and the
scope change, widening lines first (unknown previous scope, publisher
change, newly granted families, entries a family reaches more). A
widening change needs the **I reviewed this change…** box ticked before
the upgrade is sent, with the change's digest. The fleet **Hosts** view
shows a **Plugins** panel (from `GET .../plugins/updates`) with
**Upgrade all** per plugin: it opens the bulk dialog with the hosts
behind, asks for confirmation and leads to the page of the
[task](../hosts.md#tasks). Hosts whose change needs approval
are grouped there by digest; approve a group to upgrade just those
hosts, as a new task.

## Listing what's installed

```
GET /api/v1/projects/:pid/agents/:agent_id/plugins
```

Returns

```json
{
  "plugins": [
    {
      "id": "com.acme.disk-monitor",
      "name": "Disk Monitor",
      "version": "1.4.2",
      "author": "Acme Corp",
      "enabled": true,
      "granted_capabilities": ["fs.read", "net.http"],
      "install_unix": 1714737600,
      "publisher_key_id": "ABCDEF1234567890",
      "publisher_status": "trusted",
      "methods": ["report"]
    }
  ]
}
```

`publisher_status` is the server's view of the publisher key
(`system`, `trusted`, `marketplace` or `unknown`; see
[Trusting a publisher](#trusting-a-publisher)). Over MCP the same list
is the read-only `list_plugins` tool, paged, and `plugin_updates`
lists a project's updates; MCP cannot install, upgrade or trust
anything ([MCP tools](../mcp.md)).

System plugins (those that come with Platypus) are in the same list, with a
badge of their own in the web UI.

### What a plugin found

A plugin that not every host has gets no view of its own in the sidebar. If it has a method
`report`, its row has the button **Show report**. It needs `rpc:invoke`; the host is asked
each time, and the call is in the audit log. [Web servers](WEB_SERVERS.md) and
[Databases](DATABASES.md) are such plugins.

## Settings and secrets

If a plugin has settings, *Settings…* is in its menu on the host's *Plugins*
page. They are for this plugin on this host. A password or a token is a secret
of the project, chosen by its name; that needs `projects:secrets` as well as
`plugins:manage`.

- **The plugin gets the value**, and whoever controls the host can read it.
  The dialog shows what the plugin may reach. If the plugin changes while the
  dialog is open, saving is refused: look again.
- To change a secret, revoke it and create one with the same name. All
  plugins that had it get the new value.
- **If you revoke a secret, change the password or token at its source too**,
  the service that it is for. An offline host still has the old value until
  it connects again, and a plugin could have stored it.

## Disable / re-enable

```
PATCH /api/v1/projects/:pid/agents/:agent_id/plugins/com.acme.disk-monitor
Body: { "enabled": false }
```

A disabled plugin stays loaded (cheap) but every `Invoke` call
returns `plugin_disabled` without entering the wasm runtime. Use
this to triage a runaway plugin without uninstalling it (so you
keep its log buffer + state for forensics).

## Uninstall

```
DELETE /api/v1/projects/:pid/agents/:agent_id/plugins/com.acme.disk-monitor
Body (optional): { "purge_state": true }
```

Removes the plugin from the catalog, closes its wasm runtime, and
deletes its install directory. `purge_state: true` also wipes the
plugin's `state/` directory; default is to preserve state across
uninstall+reinstall (subject to the documented Phase 2 limitation —
state currently lives inside the install dir so it's removed either
way; `purge_state` is wired through for forward compatibility).

The plugins that every host has come back when the agent connects the next
time. Switch one off instead to be without it.

## Reading plugin logs

On the page of a host, open **Log** in the panel at the bottom and choose the plugin, or use
**View logs** in the plugin's menu. You see what the plugin wrote and when the server
installed or upgraded it. Most plugins write only when something goes wrong, so an empty log
does not say that all is well. See [log forwarding](../observability.md#agent-log-forwarding)
for which lines are there. Over the API, with `hosts:logs`:

```
GET /api/v1/projects/:pid/agents/:agent_id/plugins/com.acme.disk-monitor/logs?tail=100
```

Returns the most recent N entries from the plugin's in-memory log
ring (every `host_log` call from the plugin lands here). `tail=0` or
unset returns everything currently buffered (capped agent-side).

```json
{
  "entries": [
    {
      "unix_nano": 1714737612345678901,
      "level": "info",
      "message": "scanning /proc/mounts",
      "correlation_id": "rpc-abc-1"
    }
  ]
}
```

`correlation_id` matches the inbound RPC that produced the log line,
which lets you trace a single operator action across the activity
log + per-plugin log buffer.

## Auditing

Every plugin install / uninstall / enable / invoke is recorded in the
agent's structured log with `plugin_id`, `granted_capabilities`,
`correlation_id`, and the operator
who triggered the action (`actor`). The server's activity log mirrors
the install / uninstall / enable rows for fleet-wide forensics.

## Troubleshooting

| Symptom                                          | Likely cause                                                                                       |
|--------------------------------------------------|----------------------------------------------------------------------------------------------------|
| `publisher_not_trusted` (409) on install         | The server does not trust the key that signed the plugin — a server admin trusts it under Plugin publishers |
| `publisher_key_conflict` (409) on install        | The server knows that key id with another key — sign with that key or generate a new one           |
| `scope_change_needs_approval` (409) on install or upgrade | The new version may do more than the installed one — review `scope_change`, then confirm with its `digest` |
| `signature_mismatch` on install                  | Publisher key on the agent doesn't match the .minisig — re-distribute the .pub file               |
| `manifest_changed` on install, "the signature is for another plugin.yaml" | `plugin.yaml` changed after the author signed the plugin — get the original file, or ask the author to sign again |
| `manifest_not_signed` on install | The signature covers the wasm only, not `plugin.yaml` — ask the author to sign it again |
| `capability_overgrant` on install                | `granted_capabilities` includes something the manifest doesn't request — narrow the list           |
| `manifest_id_mismatch` on install                | The id in `plugin.yaml` doesn't match the install request's `plugin_id` field                      |
| `plugin_not_installed` on call                   | Plugin isn't on this agent — install it first                                                     |
| `plugin_disabled` on call                        | Someone PATCH'd `enabled: false`                                                                   |
| `method_not_declared` on call                    | The method isn't in the manifest's `rpc:` list — add it + bump version + reinstall                 |
| `capability_denied: fs.read` from a plugin       | Either the operator denied `fs.read` at install OR the path isn't under the manifest's allowlist  |

## See also

- [AUTHORS.md](AUTHORS.md) — building plugins yourself
- [SECURITY.md](SECURITY.md) — the trust model + sandbox guarantees
- [hosts](../hosts.md) — tags and the bulk actions (run, upgrade, install)
