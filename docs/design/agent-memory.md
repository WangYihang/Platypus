# Memory of the agent (#562)

The agent used 168 MB at most and about 100 MB when nobody worked. Almost all of it was
plugins that were loaded and never unloaded. Now it is 83 MB and 32 MB; the target is 100.

**What it consisted of**, in MB, at rest with 9 of 25 plugins loaded, and new with all 25:

| | At rest | New |
|---|---|---|
| The program itself | 22 | 22 |
| Machine code of the plugins, about 1 MB each | 11 | 28 |
| Go heap: 2.1 MB for each plugin instance, garbage, and as much again in reserve | 64 | 113 |
| Rest | 5 | 6 |

## What the agent does

1. It unloads a plugin 5 minutes after its last call or stream ended (`pool_idle.go`), and
   gives the memory back to the system. The next call compiles it again.
2. It unloads a plugin after the check at installation.
3. `GOGC` is 50 unless the operator sets it.

| Real agent in a container, `task perf -- agent` | Before | Now |
|---|---|---|
| Memory at rest, after more than 5 minutes | 100 MB | 32 MB |
| Memory a minute after the first connect | 166 MB | 78 to 83 MB |
| Memory, highest, with the main pages opened | 165 MB | 83 to 93 MB |
| CPU, first connect | 5.0 to 5.3 s | 6.6 to 7.0 s |
| Page of files or processes, plugin not loaded / loaded | the same | 0.12 to 0.18 s / 0.01 s |
| Config audit, plugin not loaded / loaded | the same | 0.7 to 0.8 s / 0.04 s |

"The same": the old agent was as slow for the first page after its start, then never again.

## What stays loaded

- **A plugin with a call or stream in flight**, however long: terminals, log tails, transfers.
- **A plugin with an open process or connection** from an earlier call.
- **A plugin with `max_instances: 1`**, which is how authors keep state in memory. No system plugin has it.
- **In practice nothing at rest.** Usage and log forwarding are not plugins, and the server
  collects hourly or daily. An open page that refreshes keeps its own plugin loaded.

**State that unloading drops**, checked in all 53 system plugins: six (`users`, `info`, `cron`, `procs`,
`security`, `mounts`) remember which warnings they logged, so one may be logged again; `config-audit`
keeps compiled patterns. The audit's progress is on disk; logs and folder listings are the agent's own.

**Not done:** a cache of machine code on disk, because it has no signature and whoever can write it runs
code as the agent; a memory limit for Go, which took three times the CPU at the first connect.
**Not measured:** hosts with many processes and logs, Windows, macOS, ARM.
