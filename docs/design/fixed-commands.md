# Fixed commands: a permission without a free command line (#605)

**Status: built**, for the release after 2.0.0. First user: the plugin [Databases](databases.md).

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
# and runtime.os_targets: [linux]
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
   root and be writable by nobody else; otherwise the command is refused (`unsafe_program`). The agent opens
   them one after the other, checks each open handle, and starts the handle of the program, not its name again.
   A set-user-id or set-group-id program is refused, which includes `sudo` and `su`.
   **Scripts:** `psql` on Debian is a link to a script that needs to know its name. The agent checks the script and starts
   its interpreter, checked in the same way, with the declared path of the script. The interpreter opens that by its
   name; only root can change where it leads. `#!/usr/bin/env` is refused, and so is an interpreter that is a script.
2. **User.** The agent switches itself, with the group and further groups of that user, without a login. An agent that is
   not root can only be the user it is, and refuses others (`cannot_switch_user`).
3. **Surroundings.** Standard input is empty. The environment is always `PATH` (system directories), `LC_ALL=C`
   and `HOME=/dev/null`, so a program that asks `HOME` finds no file of a user with settings or passwords. Some ask the system instead,
   as `psql` before 15 does for `.pgpass`: their command line has to rule that out. Nothing of the agent's environment is
   passed on. The directory is `/`. A session of its own, so there is no terminal to type into. At the time limit its process group is killed.
4. **Output** over the limit is cut at the start, and the plugin is told.

`commands` is granted on its own, and does not include `exec`. Linux only: Windows and macOS agents do not
have the feature. Checking who may write to a program is different on Windows, and nothing needs it yet.

## What the administrator sees

One line for each command, made by the server from the manifest and quoted as for a shell:

    postgresql-sizes, as user postgres, up to 8 s: /usr/bin/psql -X -w -c 'SELECT …'

- At installation, in the dialog that asks for permissions, for one host and for many.
- At an upgrade a changed line counts as a wider permission and has to be approved again. This works
  already, because permissions are compared line by line. The agent writes the old lines and the server the new ones,
  so the format of a line must stay as it is.
- Only printable ASCII is allowed in a manifest here, so that a line cannot show something else than it runs.

The signature covers the manifest. A package signed the old way, over the wasm only, cannot have `commands`: it is
refused with `manifest_not_signed`.

What this does **not** do: a command that is shown may still be harmful. `sh -c` with a fixed script is allowed and looks like
what it is. And the plugin sees all the output, so a query that reads secrets hands them to the plugin; who
installs it has to read the lines. A plugin may repeat a command as often as it is called.
The limit of the output is not in the line, so an upgrade that changes only that asks for no approval.
The memory of a program has no limit: whoever answers in the place of a server can make its client grow, as
`redis-cli` did to 3 GB in 2 seconds. Only the time limit ends that.
What a program loads by itself is its own affair: on Debian, Perl looks for modules in `/usr/local` first, where the group `staff` may
write on older systems. And a process that a command leaves in the background
outlives it: only what runs when the time limit comes is killed, and only in the same group.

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

## Tried

With PostgreSQL 13 and 17, MySQL 8.0 and 8.4, MariaDB 10.6 and 11.4 and Redis 7.4 in containers. Refused as they should be: a client that a
group may change, one in a directory of another user, an agent that is not root, an agent without the feature,
an upgrade with a changed query, a manifest changed after signing.

## For the changelog

- **Plugins can ask for fixed commands** (#605): whole command lines that the plugin cannot change, each shown
  before it is installed, instead of a program with any arguments. For Linux hosts, and agents of this release.
