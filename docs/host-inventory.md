# Host inventory

Each Linux host's **environment** (every readable process's environment
variables, plus the variables in system and per-user environment and
shell startup files) and **command history** (shell and REPL history
files under `/root` and `/home/*`) are collected by the
`sys-env-linux` and `sys-command-history-linux` system plugins and
stored on the server, so the host page shows them while the agent is
offline. Collection runs after every agent connect and on demand
("Collect now").

Both routinely contain credentials, so access is split into separate
permissions and every view is audited (#460).

## Permissions

| Permission | Allows | Builtin roles |
|---|---|---|
| `inventory:read` | Open the Environment tab: variable names, values masked | viewer, operator, admin |
| `inventory:secrets` | See environment values (subject to the policy below) | operator, admin |
| `inventory:history` | Read the command history | operator, admin |
| `inventory:refresh` | Collect environment and history on demand | operator, admin |
| `inventory:policy` | Change the inventory policy of the project or a host | admin |

They are ordinary RBAC permissions: an admin can add or remove them from
any role under *Admin → Access control*. On upgrade, existing roles keep
what they could do before: every role with `hosts:read` gets
`inventory:read`, every role with `hosts:exec` gets `inventory:secrets`,
`inventory:history` and `inventory:refresh`, and every role with
`projects:settings` gets `inventory:policy`. The deliberate change is for
roles with `hosts:read` but not `hosts:exec` (the builtin viewer): they
no longer see environment values or the command history.

A refused request answers `403 {"error": "...", "permission": "inventory:history"}`
and the web UI names the missing permission.

## Policy

A project has an inventory policy, and a host may override it (*Project
settings → Host inventory*, or `PUT /api/v1/projects/{pid}/inventory/policy`
and `PUT /api/v1/projects/{pid}/hosts/{hid}/inventory/policy`):

- **`full`** (the default): collect, and show values to callers with
  `inventory:secrets`.
- **`masked`**: collect, but mask for every caller the values whose
  variable names match the policy's patterns (case-insensitive globs;
  empty means the built-in list: `*TOKEN*`, `*SECRET*`, `*PASSWORD*`,
  `*_KEY`, …) and anything that looks like a secret whatever its name
  (private keys, AWS, GitHub, GitLab, Slack and Platypus tokens, JWTs,
  passwords in URLs). The same rules mask `NAME=value` and
  `--flag=value` arguments in recorded commands and process command
  lines.
- **`disabled`**: do not collect (on connect or on demand; on demand
  answers `409`). Data already stored stays readable.

`{"inherit": true}` removes a host's override (or resets the project to
the default). Values are stored unredacted and masked when read, so a
policy change applies to data already collected.

Responses say how they were redacted: `redaction` is `none`, `policy`
or `all` (the caller lacks `inventory:secrets`), with `masked_values`
counting the masked values; the environment response also carries the
effective `policy_mode`.

## Audit

Every environment view (`inventory.env.view`), history view
(`inventory.history.view`), collection (`inventory.env.refresh`,
`inventory.history.refresh`) and policy change
(`inventory.policy.update`) is recorded in the activity log with the
caller, host and outcome; refused calls are recorded as `denied`.
Repeated identical views within five minutes share one row with a count.

## Limitations

- In `masked` mode the history search (`q`) still matches the stored,
  unmasked commands, so a search for a secret's exact text reveals that
  a matching command exists (the command itself is shown masked).
