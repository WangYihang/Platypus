# What belongs in the agent and what in a plugin

**Status: decided.** Step 1 is built, and the unused code of step 5 is gone. The
other steps are not done, see [the decisions](#decisions). The text describes
v2.1.0 before its release (commit 0ec91346). Two functions came to the agent after it, and change nothing
below: fixed commands for plugins (#605), a host function that gives plugins
fewer rights than free commands, and the check whether a host reaches a port
(#606), which uses the rules of port forwarding. Both together are 0.09 MB.

The question: which functions of the agent could be plugins instead?

**In short:** almost none. What could move has moved: commands, terminals,
files, processes, services, packages and all inventory are plugins, 56 of them,
and VPN mode is only in the CLI. The functions left in the agent are small.
Relay, port forwarding and disk space together are 0.4 MB of 25. The agent is
large for another reason: tracing, profiling and metrics, which are off by
default, take 5.5 MB. The useful steps go another way: less in the binary, and
file contents that do not pass through the plugin.

## What a plugin can and cannot do

| | Today |
|---|---|
| Speed | Download through `sys-files-read` 21 MiB/s, upload through `sys-files-write` 9 to 10. The agent alone, same frames: about 1,500. Each 256 KiB is copied several times and encoded as base64 in JSON |
| Platforms | wazero makes machine code only on amd64 and arm64, there on Linux, macOS, Windows, FreeBSD and NetBSD. 386, arm, riscv64, ppc64le, s390x, loong64 and all of OpenBSD and Android use its interpreter: download 2 MiB/s, upload 1 |
| Start | First call 0.09 to 0.14 s, then 0.2 ms for a small call. Unloaded after 5 minutes, 8 stay loaded |
| Long-running work | Only while a call or stream lasts. No timer, no threads; nothing between two calls |
| Streams | One instance each, 16 at most for a plugin |
| Ports | `host_net_listen` and `host_net_dial`, to targets fixed when the plugin is signed. No system plugin uses them |
| Terminal | Through `host_process_*`; the agent opens the PTY or ConPTY and moves the bytes |
| Not possible | System calls, changing a file's owner, block and device numbers, netlink, low priority |
| Update | A new plugin comes with a server release, and hosts get it without a restart. The owner signs it by hand. A new agent needs a signed release and a restart |
| Older agent | The server holds back a plugin that needs a missing host function; the old version stays. So a new host function always needs a new agent first |
| Newer agent | Keeps all old host functions, so older plugins work |

## The functions

Lines are Go without tests. Size is in the linux/amd64 agent (25.1 MB):
**bold** was measured by building without it, the rest is the sum of its symbols
and leaves out what it shares with others.

| Function | Lines | Size | Used by | Verdict |
|---|---|---|---|---|
| Link, enrolment, identity, certificates | 4,400 | 0.1 MB | Every host | Stays: needed before plugins |
| Upgrade | 650 | small | Every host | Stays: repairs the rest |
| Plugin host, signatures, host functions | 12,100 | **4.3 MB** | Every host | Stays |
| – PTY, ConPTY, processes | 1,000 of these | small | Terminal, exec | Stays: `sys-process` already decides, the agent moves the bytes |
| – Uploads in parts | 1,300 of these | small | Files over 8 MB | Does not pay: 7 to 9 MB/s instead of 630 to 740, no file owner ([why](resumable-upload.md)) |
| Service, reboot, single instance, Windows and macOS parts | 2,500 | 51 KB | Every host | Stays: starts the agent |
| Removal of itself | 850 | 20 KB | Hosts that are removed | Stays: removes the plugins too |
| DNS on Android | 550 | 16 KB | Android | Stays: needed before the link |
| Relay and ways to the server | 2,500 | **0.29 MB** | Hosts behind hosts | Stays: a host behind another has no link, and so no plugins, without it |
| Log shipping | 800 | 13 KB | Every host | Stays: reports failures of plugins |
| Usage, pressure, out-of-memory | 1,000 | 27 KB | Every host | Does not pay: must see what happens between two calls ([why](host-metrics.md)) |
| Disk space | 870 | **70 KB** | On request | Does not pay: 36 s instead of 2.2 ([why](ops-plugins.md)) |
| Port forwarding, SOCKS, VPN mode | 1,000 | **53 KB** | On request | Does not pay: 16 connections at most, targets fixed when signed ([why](port-forwarding.md)) |
| Neighbours | 240 | small | Network map | Does not pay: netlink would be a host function with one caller |
| System information at enrolment | 1,300 | **0.14 MB** for `ghw` | Every host | Stays, and could replace `sys-info`: step 4 |
| Typed calls to plugins (`bridge`) | 1,300 | 14 KB | Files, exec, processes, audits | Belongs in the server: step 5. 520 lines were dead |
| Traces and log export, Pyroscope | 600 | **3.7 MB** | Off by default | Take out: step 2 |
| Metrics listener with pprof | 600 | **1.4 MB** | Off by default | Keep, see step 2 |
| Command line (`kong`) | 350 | **0.5 MB**, 2.9 after step 2 | Every host | Replace: step 3 |

**Nothing is in the group "could move, and it pays".**

- **Fewer rights?** No. The agent keeps its rights either way, and a plugin for
  forwarding or neighbours would only wrap one host function with the same rights.
- **Easier updates?** Little. These functions rarely change without the protocol,
  and then server and agent change as well.
- **Build tags or a second agent** for relay, forwarding and disk space: no.
  Without all three the agent is 1.7% smaller, for two builds of 20 platforms
  and a host that must change its agent before it can forward.

## Steps

Each is useful without the others. Days are estimates for one person.

**1. Send file contents past the plugin.** Built. `host_fs_read_range` with
`to_stream` sends a range of a file to the stream, as `host_process_relay` does
for terminals: the plugin decides, the agent moves the bytes. The rights and the
checks of the path are the same. It is a field and not a new function, because a
plugin that imports a function which the agent lacks does not load there. So one
plugin serves all agents: an older one ignores the field and returns a piece.

Through a real server and agent on one computer, with TLS:

| | Before | Now |
|---|---|---|
| amd64, one large file | 17 MiB/s, 69 ms CPU of the agent per MiB | 140 MiB/s, 9 ms |
| amd64, 300 files of 4 KiB | 4.7 ms each, 4.4 ms CPU | 5.6 ms each, 2.5 ms CPU |
| 386 (interpreter), one large file | 1.3 MiB/s, 790 ms CPU per MiB | 17 MiB/s, 74 ms |
| arm (interpreter) in an emulator, one large file | 0.1 MiB/s | 11 MiB/s |
| arm in an emulator, 300 files of 4 KiB | 75 ms each | 21 ms each |
| Memory of the agent, highest, amd64 / 386 | 115 / 159 MB | 110 / 151 MB |

The emulator makes both numbers for arm lower than on a real device. A new agent
with the old plugin, and an old agent with the new one, are as fast as before.
On amd64, the differences in memory and with small files are no more than those
between two runs.

In the plugin host alone, without a server and TLS, the prototype did:

| Download, one stream | Today | After |
|---|---|---|
| amd64, machine code | 21 MiB/s | 1,360 MiB/s |
| Interpreter, on the same computer | 2 MiB/s | 420 to 460 MiB/s |

It needs a new agent and `sys-files-read` 1.3.0. Archives are packed in the
plugin and gain nothing.

*A file that changes during a download.* The server asks for a file in pieces
of 32 MiB, and the agent opens it anew for each. Within a piece, size and
contents are of the same open file. Between two pieces:

| The file | The download |
|---|---|
| gets longer, like a log | has the size it had at the start |
| gets shorter than that size | fails |
| is replaced by one of the same size or longer | goes on with the new file, unnoticed |

This was so before. To notice the last case, the agent would have to return which
file it opened. The time of the last change is not enough: every log would fail.
The number of the file is not cheap: it needs a new field in the protocol and code
for each system, and some file systems, such as sshfs, may give a file a new number at
any time. So it is not built.

**2. Take traces, log export and Pyroscope out of released agents** (1 to 2
days, by build tag). They need gRPC and most of OpenTelemetry. The server keeps
them.

| linux | Now | Without them | Without metrics and pprof too |
|---|---|---|---|
| amd64 | 25.1 MB | 21.4 MB (−15%) | 19.6 MB (−22%) |
| amd64, compressed | 9.4 MB | 8.0 MB | 7.4 MB |
| arm64 | 23.3 MB | not measured | 18.3 MB (−22%) |

Metrics and pprof are how one finds out why an agent uses much memory, so they
should stay. Cost: agents no longer appear in traces unless somebody builds one
with the tag. That is a change to announce.

**3. Replace `kong` in the agent with a small parser** (2 days). `kong` finds
methods by name at run time, so the linker cannot drop unused methods. gRPC does
the same, so this pays only after step 2: another 2.9 MB, **18.5 MB in all
(−26%)**. Cost: help text and errors must stay the same. The agent also carries
0.7 MB that extism imports for its own tracing and nobody uses; that is a request
to its authors, as a fork would cost more than it saves.

**4. Answer SysInfo in the agent, and retire `sys-info`** (2 days). This goes the
other way. The agent has this code anyway: for enrolment, for all systems but
Linux, and for half of the answer on Linux. The plugin has 925 more lines for the
rest. The server asks at each connect and waits 5 s at most; the plugin's first
call takes 0.09 s of that. Gain: one source of these facts, and a host is
complete even if plugins do not work. Nothing gets smaller in the agent. The
plugin must be shipped as long as older agents are supported, and a new field
then needs a new agent.

**5. Let the server call plugins directly** (half a day for the dead code, 4 to 5
for the rest). For 13 calls the agent translates between its protocol and the
plugin. So a new field in files or audits can need a new agent, although the
plugin has it; four of the feature names the server checks exist for that. All
collectors already use the general `PluginCall`. Exec comes last, because its
output goes past the plugin. Older agents need the typed calls until they are no
longer supported. 11 files of the bridge (520 lines) had no caller and are gone.
The binary does not change.

## Decisions

1. Step 1 comes with v2.1.0.
2. Steps 2 and 3 are not done for now: a smaller agent is not worth losing the
   diagnostics.
3. Steps 4 and 5 stay as options.

## How it was measured

- **Size:** built as in `.goreleaser.yaml` (Go 1.27.5, no cgo, `-trimpath -s -w`),
  then again with the part replaced by an empty one through `go build -overlay`.
  Compressed with `gzip -9`. Parts share code, so the sizes do not add up.
  Lines are rounded.
- **Speed:** the shipped plugins in the agent's plugin host, over a pipe in
  memory, 256 MiB with machine code and 16 MiB with the interpreter, on 4 amd64
  cores. No TLS and no network.
- **Memory:** a real server and agent on one computer, all system plugins
  installed, no page opened:

| | Agent today | Without traces, Pyroscope, metrics | 386, interpreter |
|---|---|---|---|
| CPU, first connect | 10.4 s | 10.3 s | 44.5 s |
| Highest | 104 MB | 101 MB | 160 MB |
| At rest, after 7 minutes | 44 MB | 37 MB | 43 to 60 MB |

One run each, so small differences mean little.
[agent-memory.md](agent-memory.md) has more careful numbers.

**Not measured:** speed and memory on real ARM, RISC-V, Windows or macOS; the
interpreter ran on amd64. Size on the BSDs. How many hosts use relay, forwarding
or traces: the product does not count it.
