# Fixed commands: a permission without a free command line (#605)

**Status: proposed.** For the release after 2.0.0. First user: the plugin [Databases](databases.md).

`exec` names programs, and the plugin chooses the arguments. For `runuser`, `psql` or `mysql` that is a
root shell. `commands` names whole command lines, and the plugin chooses one of them by its name.

## In plugin.yaml

```yaml
capabilities:
  commands:
    - name: postgresql-sizes
      program: [/usr/bin/psql]            # the first that exists
      args: ["-X", "-w", "-c", "SELECT …"]
      user: postgres                      # left out: the agent's own
      timeout_seconds: 8                  # 1 to 60
      max_output_kb: 256                  # 1 to 4096, for each of stdout and stderr
requires_features: [fixed_commands]
```

`host_command("postgresql-sizes")` gives the exit code, stdout and stderr, as `host_exec` does. A name is all the
plugin can say. There are no placeholders: a second port is a second command. A value with a type and
a pattern would be one more thing to get wrong, and the databases do without:

| Value | Without it |
|---|---|
| Port of PostgreSQL | 5432 only. Sockets of other servers are named in the notes as not asked |
| Socket of MySQL, MariaDB | the client knows the one of its own package |
| MySQL or MariaDB, old or new | comments that only one of them runs: `/*M!100100 … */`, `/*!80000 … */` |
| Port of Redis | 6379 only, as now |

## What the agent does

1. **Program.** An absolute path, never `PATH`. The file and every directory and link on the way must belong to
   root and be writable by nobody else; otherwise the command is refused. So only root can exchange it, also
   between check and start. The declared path is started, not where a link leads: `psql` on Debian is a
   link to a script that needs to know its name. A set-user-id or set-group-id program is refused,
   which includes `sudo` and `su`.
2. **User.** The agent switches itself, with the group and further groups of that user, without a login. An agent that is
   not root can only be the user it is, and refuses others (`cannot_switch_user`).
3. **Surroundings.** Standard input is empty. The environment is always `PATH` (system directories), `LC_ALL=C`
   and `HOME=/dev/null`, so no file of a user with settings or passwords is found; nothing of the agent's environment is
   passed on. The directory is `/`. A session of its own, so there is no terminal to type into. At the time limit everything it started is killed.
4. **Output** over the limit is cut, and the plugin is told.

`commands` is granted on its own, and does not include `exec`. Linux only: Windows and macOS agents do not
have the feature. Checking who may write to a program is different on Windows, and nothing needs it yet.

## What the administrator sees

One line for each command, made by the server from the manifest and quoted as for a shell:

    postgresql-sizes, as user postgres, up to 8 s: /usr/bin/psql -X -w -c 'SELECT …'

- At installation, in the dialog that asks for permissions. From the marketplace it shows only the names of
  permissions today; it has to load the manifest of the chosen version, for one host and for many.
- At an upgrade a changed line counts as a wider permission and has to be approved again. This works
  already, because permissions are compared line by line.
- Only printable ASCII is allowed in a manifest here, so that a line cannot show something else than it runs.

The signature covers the manifest. A package signed the old way, over the wasm only, cannot have `commands`.

What this does **not** do: a command that is shown may still be harmful. `sh -c` with a fixed script is allowed and looks like
what it is. And the plugin sees all the output, so a query that reads secrets hands them to the plugin; who
installs it has to read the lines. A plugin may repeat a command as often as it is called.

## Old agents and servers

They skip a field of the manifest that they do not know. So a manifest with `commands` must also name the
feature `fixed_commands`: `ParseManifest` refuses it otherwise. An agent without the feature then refuses the
installation with `needs_agent_upgrade`, and the server says so before.

## Beside `exec`

`exec` stays as it is, for all plugins there are. These system plugins call programs with arguments that look fixed
and could move later; each needs a look first: `sys-disk-linux`, `sys-mounts-darwin`, `sys-env-darwin`, `sys-firewall-linux`, `sys-firewall-darwin`,
`sys-systemd-linux` (its lists, not its actions). Not: `sys-hardware-linux` and `sys-containers-linux`, which pass names of
devices and containers, and `sys-process`, which runs what the operator types.

## Prices

| Decision | Price |
|---|---|
| No placeholders | No second PostgreSQL on another port, and a longer list where there are variants |
| Programs only from directories of root | Not `/usr/local` where a group may write there, nor Homebrew |
| Databases need an agent that is root for PostgreSQL, MySQL and MariaDB | The way with a role `platypus` for an agent that is not root goes away |
| A new host function and a feature flag | Agents have to be upgraded before the databases plugin can be installed |
