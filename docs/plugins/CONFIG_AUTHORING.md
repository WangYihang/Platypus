# Authoring plugin configuration

A plugin can declare settings that belong to the installation and not to
one call: endpoints, thresholds, lists of paths. The shape is declared
under `config:` in `plugin.yaml`, and the plugin reads the values at
runtime.

Somebody enters them for one plugin on one host: *Plugins* on the page of
the host, *Settings…* in the menu of the plugin. The form is made from the
schema. A setting can be a [secret](#secrets) of the project.

## TL;DR

```yaml
# plugin.yaml
config:
  schema_version: 1
  schema:
    type: object
    properties:
      max_files:
        type: integer
        description: "Stop after this many files"
        default: 1000
      skip_paths:
        type: array
        items: {type: string}
        description: "Directories to leave out"
  defaults:
    max_files: 1000
```

```rust
let cfg: MyConfig = match config::get("platypus_config")? {
    Some(raw) => serde_json::from_str(&raw).unwrap_or_default(),
    None => MyConfig::default(),
};
```

`platypus-cli plugin new --with-config` makes a project that does this,
and `plugins/system/sys-config-audit` is a plugin that uses it.

## How a config reaches the plugin

1. The agent tells the server the schema from your signed manifest.
2. The server checks what was entered against the schema, saves it and
   sends it to the agent. It sends it again whenever the agent connects.
3. The agent keeps it in memory and gives it to every instance under the
   key `platypus_config`. Without settings the key is absent. New settings
   get new instances: running calls end with the old ones.

The agent calls nothing in your plugin at that time. Read the config in the
method that needs it.

A system plugin can also get settings when it is installed, from
`plugin_specs` of an enrollment preset or an install token
(`config_overrides`, `schema_version`). Nobody checks those against the
schema, they are stored as plain text, and a reference to a secret in them
is refused. Settings from the page of the host replace them.

## What your plugin must do itself

- **Work without a config.** It has none until somebody enters it, for a
  moment after each start of the agent, and after a secret in it was
  revoked. Say what is missing instead of failing in an odd way.
- **Fill in the defaults.** `default:` and `defaults:` are not merged into
  what you receive. Keep the defaults in your code, and the same ones in
  the manifest for the reader.
- **Fit older agents.** They give no settings. If your plugin is useless
  without them, list `plugin_settings` in `requires_features`.

## Secrets

List a password or a token in `secret_fields`, as a JSON pointer:

```yaml
config:
  schema_version: 1
  schema:
    type: object
    properties:
      password: {type: string, description: "Password of the mail account"}
  secret_fields: [/password]
```

The form then offers the secrets of the project by name and takes no typed
value. Your plugin receives the value as a string in its place.

- **Never return your settings in an answer**, not even for debugging. Whoever
  may call the plugin sees its answers, also people who may not use the
  secrets of the project. Say `"password": "set"` if somebody must know.
- Do not log or store the value either. The agent cuts it out of your log
  and your errors, as far as it can, but not out of your answers.
- A revoked secret is taken from your plugin once its host is connected.
  That does not end it: the people who use your plugin must also change
  the password or token at the service that it is for.
- Ask for few permissions and name the addresses. Whoever chooses a secret
  sees beside it everything that your plugin may reach.
- An update that may do more than before, has another publisher, or whose
  schema the settings no longer fit, gets no settings until somebody has
  saved them again.

What protects a secret, and what does not, is in the
[design](../design/plugin-secrets.md).

## Writing the schema

Write **JSON Schema draft 2020-12**, with an object at the top, at most
64 KiB and without `$ref`.

- Keep it flat where you can: strings, numbers, booleans, enums and arrays
  of them.
- Group fields that belong together in an object (`database: {host, port}`)
  instead of names with dots (`database.host`). Two levels are enough for
  almost everything. For nested settings the form is a field for JSON.
- Give every field a `description:` that says what to enter.
- Raise `schema_version` when an old config no longer means the same.

## When not to use config

- **It changes from call to call:** make it an argument of the method.
- **The agent knows it** (operating system, home directory): ask a host
  function such as `host_uname` or `host_home_dir`.
- **One sensible value is enough:** use that value.

## See also

- [AUTHORS.md](AUTHORS.md): building a plugin
- [SECURITY.md](SECURITY.md): the trust model
