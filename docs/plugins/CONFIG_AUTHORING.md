# Authoring plugin configuration

A plugin can declare settings that belong to the installation and not to
one call: endpoints, thresholds, lists of paths. The shape is declared
under `config:` in `plugin.yaml`, and the plugin reads the values at
runtime.

**Today only system plugins get a config.** The install API for all other
plugins carries none, so your plugin finds nothing and must work with its
defaults.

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
and `examples/plugins/system/sys-config-audit` is a plugin that uses it.

## How a config reaches the plugin

1. An enrollment preset or an install token names the plugin in its
   `plugin_specs`, with the settings in `config_overrides` and the version
   of the schema in `schema_version`. The REST API takes both; the web UI
   shows no form for them.
2. When the server installs or upgrades that system plugin on a host, it
   sends `config_overrides` along, as it was saved. A host that already
   has this version of the plugin gets nothing new.
3. The agent keeps the JSON with the plugin and gives it to every
   instance under the key `platypus_config`. Without a config the key is
   absent.

The agent calls nothing in your plugin at install time. Read the config
in the method that needs it.

## What your plugin must do itself

Neither the server nor the agent looks at the values. Your code has to:

- **Check them.** Nobody compares them with your schema. A value may be
  missing, of the wrong type or out of range.
- **Fill in the defaults.** `default:` and `defaults:` are not merged into
  what you receive. Keep the defaults in your code, and the same ones in
  the manifest for the reader.
- **Cope with an old config.** The `schema_version` it was saved with is
  not compared with yours and not passed to the plugin. Keep reading the
  old field names, or ignore what you do not know.

## No secrets yet

Do not ask for a password or a token in the config. `secret_fields` can be
declared, but a reference to a saved secret, `{"$secret": "sec_..."}`,
reaches the plugin as it is and not as the value. A value written directly
into the config is stored as plain text on the server and on the host.

## Writing the schema

Write **JSON Schema draft 2020-12**, with an object at the top.

- Keep it flat where you can: strings, numbers, booleans, enums and arrays
  of them.
- Group fields that belong together in an object (`database: {host, port}`)
  instead of names with dots (`database.host`). Two levels are enough for
  almost everything.
- Give every field a `description:` that says what to enter.
- Raise `schema_version` when an old config no longer means the same.

## When not to use config

- **It changes from call to call:** make it an argument of the method.
- **The agent knows it** (operating system, home directory): ask a host
  function such as `host_uname` or `host_home_dir`.
- **One sensible value is enough:** use that value.

## Planned

A form in the web UI made from the schema, a check of the values against
the schema and its version, secrets that arrive as values, and a config
for plugins that are not system plugins. Parts of the code exist
(`internal/core/plugin/resolve_and_validate.go`,
`desktop/frontend/src/components/SchemaForm.tsx`), but no install uses them.

## See also

- [AUTHORS.md](AUTHORS.md): building a plugin
- [SECURITY.md](SECURITY.md): the trust model
