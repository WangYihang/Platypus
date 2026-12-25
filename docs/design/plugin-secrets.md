# Secrets of the project for plugins (#602)

**Status: built**, for the version after v2.6.0. For authors of plugins: [configuration](../plugins/CONFIG_AUTHORING.md).

**In one sentence: on a host's *Plugins* page somebody opens the settings of a plugin and chooses a secret of the project by its name; the
server sends the value to that plugin on that host, and the agent keeps it in memory only.**

- A plugin says in its signed manifest which of its settings are secret (`config.secret_fields`). Such a setting takes a secret of the
  project and nothing else: a value typed into it is refused, so no password is ever saved as a setting.
- Settings belong to one plugin on one host. This works for every plugin with a `config.schema`, from any publisher.
- The settings are checked against the schema when they are saved, and again before each delivery.

**What it does not do**

- It is no secret manager: no versions, no rotation by itself, no use of a secret outside of plugins.
- It does not give a secret to many hosts at once, nor with an install link: whoever has the link would get the secret.
  `plugin_specs` with a reference to a secret are refused.
- **It does not protect a secret from the host.** Whoever controls a host, as root or as the user the agent runs as, can read every
  secret given to a plugin there. Give a host only what it may lose.

## Who may choose

Saving settings needs `plugins:manage` on the host. If they name a secret, it needs `projects:secrets` too, also when the secret stays the
same and only another setting changes: with a new address, a plugin would send the old password elsewhere.

A person limited to [some hosts by tag](access-by-tag.md) cannot choose secrets, not even for a host they see: a secret belongs to the whole
project, and permissions about the whole project do not count under a limit. They see that a secret is chosen, not its name, and they can
take it away.

The activity log has a row for each time: who, which plugin, which host, the IDs of the secrets.

## What a plugin gets

A plugin gets the secrets that somebody chose for it on that host, and has no way to ask for others: no host function reads secrets,
and the agent cannot ask the server for them either. The server decides what to send from its own database, never from what the agent says it wants.

What the plugin does with the value is up to its publisher. The sandbox limits it to its permissions, but **a plugin with a secret and
network access can send the secret to every address that it may reach**, and one that may write files or run commands can store it or pass
it on. It can also put it into its answers. So the dialogs say it plainly:

- At the install, if the plugin has secret settings: that it gets none by itself, and what it can do with one.
- In the settings, beside the choice: the addresses, commands and paths that this plugin has on this host.

The choice was made for what the plugin may do **at that time**. The server remembers this with the settings, and stops sending secrets when the plugin
has another publisher or wider permissions than then. The page says so, and saving again confirms it. This holds for every way in
which a plugin changes: update, installation over it, bulk task.

## Where the value is

| Place | What is there |
|---|---|
| Database | The value sealed with AES-256-GCM in `project_secrets`, as before. The settings (`host_plugin_settings`) have the ID only: `{"$secret": "sec_…"}` |
| Backup of the server | The same two. Whoever has the backup needs the KEK as well (R-7 in the [threat model](threat-model.md)) |
| Memory of the server | From the unsealing to the end of the delivery, some milliseconds |
| On the way | Inside the agent link, which is encrypted from the server to the agent, also through proxies and other hosts |
| Memory of the agent | In the settings of the loaded plugin and in its instances, until the settings change, the plugin goes or the agent stops |
| Disk of the host | Nothing from Platypus. Swap and core dumps of the agent are the host's own matter, and a plugin with `kv` can store what it wants |
| Logs, activity log, traces, errors | Never. The agent also cuts a value of four characters or more out of what the plugin itself logs or returns as an error. That helps against a slip, not against a plugin that means to |
| API answers, reports, recordings | Never by the server or the agent. No route returns a value. An error about a value that does not fit the schema names the setting only |

## When something changes

| What | What happens |
|---|---|
| **The secret changes.** A value cannot be edited: revoke it and create one with the same name | A choice means the name. As soon as the new secret exists, all plugins with the old one get the new value |
| **The secret is revoked.** Always change it at its source too, the service that it is for | The plugins that have it lose all their settings at once and run as without any: half a configuration could make them connect without a password. The page says that the secret is gone |
| **The person who chose it leaves**, or loses the permission | Nothing. The settings belong to the host, unlike a schedule, which acts as the person who made it: a backup must not stop because somebody changed jobs. The activity log says who chose it |
| **The host is offline** | Settings can be saved only while it is connected, as its agent says what they are. Changes of a secret arrive when it is back. **Until then a revoked secret is still in the agent's memory** |
| **The agent restarts** | It has nothing. The server sends the settings after each connect, before anything else about plugins |
| **The plugin is updated** | It gets the settings again, if they still fit its schema and its permissions are not wider. Else the page asks to save them again |
| **The plugin is removed** from the host here | Its settings are deleted. Installed again, it has none |
| **The host is replaced** by a newly installed machine | The new machine gets none: the settings of the old one are deleted. Somebody chooses again whether this machine may have the secrets |

Running calls end with the settings they started with, for at most 30 seconds.

**An older agent** does not say which settings a plugin has, so the page offers none, and the server sends it nothing. **An older server** never
sends settings to a newer agent. A plugin that cannot work without its settings should list `plugin_settings` in `requires_features`.

## How it works

1. The agent reports the schema, its version and the secret fields of each installed plugin (`PluginInfo`), from the manifest whose signature it checked.
2. `GET …/plugins/{id}/settings` answers these and the saved settings with references. `PUT` sends back a digest of the version, publisher and permissions that were shown, and is refused if the plugin
   has others by now: also if the same version was installed again with more. Then it checks the settings, saves them and delivers. Settings have at most 16 KiB.
3. A delivery reads the settings, unseals the secrets, puts them in, checks the result against the schema, and sends one `PluginConfigureRequest`.
   Afterwards it reads again: if anything changed meanwhile, it sends again. So the last state wins, also with several servers.
4. The request names the copy of the plugin that was checked, by a digest which the agent gave with the list. If another runs by now, also one of the same
   version, the agent refuses and the server starts again at the list. Else the agent puts a new instance pool in the place of the old one and lets that one end. The plugin reads the settings as before, as `platypus_config`.

A schema comes from a host, so the server does not trust it: at most 64 KiB, and none with `$ref`, which could name files or addresses or take for ever to check.

Migration 000152 adds the table `host_plugin_settings`: host, plugin, settings, version of the schema, and what the plugin could do when they were saved.

## Pages

| | |
|---|---|
| Choosing a secret in the settings of a plugin | ![](plugin-secrets/1-settings-1440.webp) |
