# The web terminal

**Open terminal** on a host's page starts a shell on that host, in the
panel at the bottom. A host can have several terminals open at a time.
Closing one ends its shell.

The shell runs as the user the agent runs as, often root. `TERM` is
`xterm-256color` when neither the agent's environment nor the request
sets it (Linux and macOS).

On Windows the terminal uses ConPTY, which needs Windows 10 1809 or
Windows Server 2019. An older Windows answers with an error that says so.

## Choosing the shell

By default the server tries the usual shells of the host's system and
opens the first one that starts:

| System | Tried in this order |
| --- | --- |
| Linux, BSD | `/bin/bash`, `/bin/sh` |
| macOS | `/bin/zsh`, `/bin/bash`, `/bin/sh` |
| Windows | `powershell.exe`, `cmd.exe` |

The arrow beside **Open terminal** opens another one: a common shell of
that system, or **Custom shell…** with any path, such as `/usr/bin/fish`.
A shell you name has no fallback. If the host does not have it, or the
agent's plugin may not run it, the terminal closes and shows the agent's
error.

The browser remembers the last shell that started, for each host, and
uses it for the next terminal there. **Default** goes back to the list
above. A remembered shell that no longer starts is forgotten.

## When a terminal closes by itself

A message says why:

- **The connection to the host was lost**: the agent stopped or its network
  broke. Open a new terminal once the host is online again.
- **The agent connected again**: a newer connection of the same agent
  replaced the one the terminal ran on. Once in a while that is a network
  that dropped and came back.

If terminals close again and again, a few seconds to a minute after they
open, two agents with the same identity are running and keep cutting each
other's connection. The host's page then shows a warning. To find them:

- On the host, `pgrep -af platypus-agent` lists the running agents. Keep
  one and stop the other: `kill <pid>`, or stop its service.
- The server's log has a `link.displaced` line for every connection that
  was replaced and one `link.duplicate_agent` line about it, both with the
  addresses of the two agents (`client_ip`, `previous_client_ip`). Two
  addresses mean two machines: one is a copy of the other, agent included.
  On the copy, stop the agent, delete its data directory
  (`~/.platypus/agent` by default) and run an install command.

An agent of this version does not start beside another one with the same
[data directory](agent-link.md#one-agent-per-data-directory).
