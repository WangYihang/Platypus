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
manifest declared (and what you confirmed at install time), and
counts every call against a fuel + memory budget defined by the
plugin author. A misbehaving plugin can't break out — worst case it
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
  `marketplace`, `unknown`) and who first used it.
- **Trust a key**: `PUT /api/v1/plugins/publishers/<key_id>` with
  `{"pubkey": "<contents of the .pub file>", "name": "Acme"}`.
- **Stop trusting it**: `DELETE /api/v1/plugins/publishers/<key_id>`.
  Plugins already installed keep running; new installs are refused.
- **Allow unknown publishers** (setting
  `plugins.allow_unknown_publishers`, Admin settings, Plugins): off on
  a fresh deployment, on for a deployment upgraded from before the
  list existed. Turn it off once the keys your fleet uses are trusted.

An install signed by a key the server does not trust fails with 409
`publisher_not_trusted` and names the key id: ask a server admin to
trust it. `publisher_key_conflict` (409) means the server already
knows that key id with another key.

## Installing on one agent

Plugins from the marketplace are installed from the host's **Plugins**
tab (**Install from Marketplace**). A plugin you or a colleague built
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

On the host's **Plugins** tab, click **Install from files** and pick
or drop the four files (all at once or one by one; they are recognised
by extension). The dialog shows the plugin id, version, publisher key
id and requested capabilities read from the manifest, and refuses a
`.pub` whose key id is not the one the manifest names. **Review
capabilities** opens the usual capability dialog; nothing is granted
unless you tick it. The result lists the agent's install phases and
explains a failure: a bad signature, a key that conflicts with the one
the agent pinned, or an agent too old for the plugin (HTTP 409
`needs_agent_upgrade`).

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

The argument is the plugin directory (the command reads `plugin.yaml`,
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
streams progress back; the response body is the full progression:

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
`error_message` (e.g. `signature_mismatch`, `manifest_invalid`,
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

## Installing on many agents

To install one build on a group of hosts, tag them, filter the host
list by the tag and use **Bulk actions → Install plugin…**: pick a
marketplace version or the same four files as **Install from files**,
untick hosts you want to leave out, grant the capabilities once for all
of them and confirm. The server sends the build to four agents at a
time (at most 500 per call) and reports each host as installed, failed,
incompatible, offline or outcome unknown. The REST route is
`POST /api/v1/projects/:pid/agents/bulk/install_plugin`, with the same
artefact fields as the single-agent body above plus `agent_ids` and
`source`; it needs `plugins:manage` and every agent in the project.
Details, statuses and an example:
[hosts: install a plugin](../hosts.md#install-a-plugin).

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
      "publisher_key_id": "ABCDEF1234567890"
    }
  ]
}
```

System plugins (those baked into the agent build) appear in the same
list but are tagged differently in the desktop UI; they refuse to
uninstall.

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

System plugins return HTTP 400 + `plugin: cannot uninstall system
plugin` — the bundled bootstrap would reinstall them on the next
agent boot anyway.

## Reading plugin logs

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
`fuel_used`, `mem_peak_bytes`, `correlation_id`, and the operator
who triggered the action (`actor`). The server's activity log mirrors
the install / uninstall / enable rows for fleet-wide forensics.

## Troubleshooting

| Symptom                                          | Likely cause                                                                                       |
|--------------------------------------------------|----------------------------------------------------------------------------------------------------|
| `publisher_not_trusted` (409) on install         | The server does not trust the key that signed the plugin — a server admin trusts it under Plugin publishers |
| `publisher_key_conflict` (409) on install        | The server knows that key id with another key — sign with that key or generate a new one           |
| `signature_mismatch` on install                  | Publisher key on the agent doesn't match the .minisig — re-distribute the .pub file               |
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
