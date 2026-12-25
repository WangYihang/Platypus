# The command line and the client libraries (#627)

**Status: accepted** (2026-12-24). Covers #628 to #632 and what is left of #548.
Nothing here is built except what "What exists" names. The [decisions](#decisions)
are at the end.

* [In short](#in-short)
* [What exists](#what-exists)
* [1. The commands](#1-the-commands)
* [2. Terminal, commands and files](#2-terminal-commands-and-files)
* [3. The clients](#3-the-clients)
* [4. Languages and publishing](#4-languages-and-publishing)
* [5. How a change of the API is found](#5-how-a-change-of-the-api-is-found)
* [6. Order of work](#6-order-of-work)
* [Decisions](#decisions)

## In short

- One program, `platypus-cli`, with the nouns of the web UI. `login` once, then
  hosts, alerts, commands, a terminal and files.
- The terminal, the uploads and the bulk tasks of the server work for a program as they are.
  Missing are a sign-in with a code, the exit code of a shell, and downloads
  that go on.
- Three libraries: Python (exists), Go (the CLI uses it) and TypeScript. A guide
  for all others.
- The Go and TypeScript code comes from our own small generator, `scripts/api_types`,
  grown by the operations. The known generators write 8 to 28 times as much Go.

## What exists

| | State |
|---|---|
| `platypus-cli` | `forward` and `plugin`. Two HTTP clients written by hand, no profiles, no `--json`. Exit code 1 for every error |
| `sdk/python` | 560 generated files, not in git; 230 lines written by hand: token, pages, retries, errors by code, `wait_for_task`. Tested against a real server. Not on PyPI yet |
| API description | Swagger 2.0: 257 paths, 510 types on `main`. The measurements below are from a branch about to be merged, with 259 paths, 309 operations and 515 types |
| TypeScript | `schema.gen.ts`, 6,700 lines of types from `scripts/api_types`. No operations: the web UI writes each call by hand |

## 1. The commands

```
platypus-cli login URL [--profile NAME] [--token-stdin] [--ca FILE]
             logout | status | profile list|use|remove
             project list | use NAME
             host    list [--tag env=prod] [--status online] [-q TEXT] | show HOST
             alert   list [--state open] [--severity high] | show ID | ack ID...
             problem list [--host HOST] [--tag env=prod] [--severity high]
             exec    HOST... | --tag TAG | --all   -- COMMAND [ARG...]
             terminal HOST [--shell /usr/bin/fish]
             cp      [-r] SOURCE... TARGET
             task    list | show ID | follow ID | cancel ID | retry ID
             forward ...                    as today, and with a profile
             plugin  ...                    as today, and with a profile
             completion bash|zsh|fish|powershell
```

As a person types it:

```console
$ platypus-cli login https://platypus.example.com
Opening https://platypus.example.com/account/cli
Code from the web UI of https://platypus.example.com: …
Signed in to https://platypus.example.com as alice until 24 March 2027. Profile: platypus.example.com
Project: web (the only one)

$ platypus-cli host list --tag env=prod
NAME    STATUS   SYSTEM         ADDRESS     TAGS
web-1   online   Ubuntu 24.04   10.0.3.7    env=prod role=web
web-2   offline  Debian 13      10.0.3.8    env=prod role=web

$ platypus-cli exec --tag env=prod -- systemctl is-active nginx
web-1 | active
web-2 | offline, nothing was sent
1 succeeded, 1 offline. Task 5aae2c54: platypus-cli task retry 5aae2c54
$ echo $?
5

$ platypus-cli terminal web-1
$ platypus-cli cp -r ./site web-1:/var/www/site
$ platypus-cli alert list --json | jq -r '.[] | select(.severity=="critical").title'
```

**Names.** Groups are singular, as `plugin` is today: host, project, alert,
problem, task. A command does what the button with that name does, and
its help uses the texts of the web UI. A `HOST` is a name or an id. A name that
two hosts have is an error that lists both ids. The CLI is in English only.

**Output.** Tables for a terminal. `--json` writes the objects of the API,
with the field names of [the API description](../swagger.yaml), so the promise in
[What stays stable](../api.md#what-stays-stable) holds for scripts too. A
list is one array over all pages. Only the result goes to stdout; progress, questions and errors go
to stderr. With `--json` an error is `{"error", "code"}` on stderr. There is no colour in v1.
Text from a host, such as its name, loses its control characters in tables.

| Exit code | Meaning | API codes |
|---|---|---|
| 0 | Done | |
| 1 | Failed | every other code |
| 2 | Wrong usage | |
| 3 | **Refused**: not signed in, or not allowed. Trying again does not help | `unauthenticated`, `forbidden` |
| 4 | It does not exist | `not_found` |
| 5 | Not on every host: one failed, was offline or is unknown | `offline`, task results |
| 6 | The server was not reached, or its certificate is not trusted | |

`exec` on **one named host** ends with the exit code of the command, as `ssh`
does, and with 125 when Platypus itself could not run it, as `docker run`
does. A script that needs to know why reads the `code` of `--json`.

**Profiles.** One server and one user each. `--profile`, then
`PLATYPUS_PROFILE`, then the one in use. `PLATYPUS_SERVER`, `PLATYPUS_TOKEN`,
`PLATYPUS_PROJECT` and `PLATYPUS_CA` win over the profile, so CI needs no `login`.
The address in `PLATYPUS_SERVER` is never combined with the token of a profile
for another address.

| | Settings (no secrets) | Token |
|---|---|---|
| Linux | `~/.config/platypus-cli/cli.json` | Secret Service (GNOME Keyring, KWallet) |
| macOS | `~/Library/Application Support/platypus-cli/cli.json` | Keychain |
| Windows | `%AppData%\platypus-cli\cli.json` | Credential Manager |

The folder is not `platypus`: on a Mac another program of that name has it already.
Without a key store, as on a server without a desktop, the token goes to a file beside the
settings with mode 0600, and `login` says so and where. `gh` does
[the same](https://cli.github.com/manual/gh_auth_login). The library would be `zalando/go-keyring`, which `gh` chose because it
needs no cgo; our binaries are built without it.

**Sign-in through the browser.** A tunnel already works with a code from the web UI: single use, 60 seconds,
stored as a hash, typed at a prompt so that it is in no process list. The sign-in uses the same steps:

1. `login` opens *Account → Command line* (`/account/cli`), or prints the address. The page shows the
   name of the token (`platypus-cli on alices-laptop`), its permissions and its end, and has **Get a code**.
2. The code is pasted into the terminal. This works over SSH too, and needs no port on the user's computer.
3. The CLI exchanges the code for an ordinary personal access token.
   *Account → Tokens* lists and revokes it. `logout` revokes it with `POST /auth/logout`, which exists.

What the server lacks: `POST /account/cli-codes` (a signed-in session only, as for
making a token) and `POST /auth/cli-codes/exchange` (no token, limited like failed
sign-ins). There are already two kinds of one-time codes, those of tunnels and the
WebSocket tickets of `authn.Tickets`. The second has what is needed: a hash, a user, one use, all replicas, and it
dies with the session. It gets a **purpose**, checked on use, so that
a WebSocket ticket can never become a token, and the chosen permissions. No third kind.

The page warns: *Paste this code only into a terminal where you started the
sign-in yourself.* Who gets the code within a minute gets the token. The page
puts its own address in front of the code, and the CLI refuses a code for another
server than the one the person typed: a look-alike server gets none.

`login --token-stdin` takes an existing token, which works with every v2 server.
The CLI sends secrets only over `https://` or to this computer, as `forward` does now.

## 2. Terminal, commands and files

Checked with a program against a real server and agent, with a personal access
token:

| | Server today | Missing |
|---|---|---|
| Terminal | `GET …/agents/:agent_id/terminal/ws`. It takes the token in the `Authorization` header, so a program **needs no WebSocket ticket**: only `/notify` in browsers does. The session was recorded, with `shell.open` and `shell.close` in the activity log | It is not in the API description. When the shell ends, the socket breaks off without a close code, and its exit code is dropped (`readProcessOutput`). So `exit 7` looks like a lost connection |
| One command | `exec`: exit code, stdout, stderr; `command.exec` in the activity log | Bytes that are no UTF-8 are damaged. No output while it runs, no input |
| Many hosts | Bulk tasks: start, follow, cancel, retry; each is in the activity log | Nothing for v1. 500 hosts a call, 16 KiB of output a host. The server does not choose by tag, so the CLI lists the hosts first and names the tag in `selector` |
| Upload | Parts of 8 MiB that go on after a break or a restart, with a checksum; one entry in the transfers | Nothing for v1 |
| Download | `fs/read`, also with `Range`; goes on after a break as the same transfer (step E) | – |
| Folder | Down: `fs/archive` (tar). Up: file by file with `mkdirs` | An archive cannot go on after a break ([why](resumable-upload.md#archive-downloads)) |

**Rule: the CLI has no route of its own around the web UI's.** Permission, recording
and activity log sit in the server's operations, so they hold for every
client, and what is missing is added there. Three small changes:

1. **End of a terminal**: close code 1000 with the reason `exit:7`. The
   web UI must go on showing it as today's end. The CLI ends with 7. The route gets its description.
2. **Downloads that go on**: the first answer has `X-Transfer-Id` already. A later request sends
   it with its `Range`, and the server continues that transfer's row and checks
   size and date of the file; a changed file is a 409. A `Range` without an
   id stays what it is, the read of a viewer. Built: see [transfers](../transfers.md#downloads-that-go-on). A
   download that somebody canceled in the list does not go on either: also a 409.
3. **`exec` for programs**: output byte by byte when asked for, with `raw`. The `sys-process` plugin
   decides whether a command may run, but the output no longer goes through it: there it became text, so
   a byte that is no UTF-8 was lost on the host already. The agent keeps the output itself, so the plugin
   needed no new version. An agent without the feature `exec_raw` is refused before the command runs. One
   answer is one frame of 1 MiB, so the agent keeps 900 KiB of the output and 100 KiB of the errors and
   says when there was more. Built (step D2).

**`terminal`.** The local terminal goes to raw mode and is restored on every way out. The size is sent first and on
each change. The close codes 4001 to 4004 and 1012 get the texts of the web UI; the
same codes of tunnels have a table in `forward_client.go`, and it becomes one table. If `sz` or
`rz` starts, v1 cancels it and names `cp`. Every shell is its own session, as in the web
UI: when the connection breaks, the shell ends.

**`exec`.** One host: the `exec` call. More hosts, or `--detach`: an asynchronous bulk task, followed
until it ends. Ctrl+C stops following and prints how to go on; it does not cancel, because a
command that runs cannot be stopped. `--tag` and `--all` ask first and name the
number of hosts; `--yes` leaves that out, and without a terminal it is required.
The command is a program with its arguments; `--shell` takes a line for the host's shell.

**`cp`.** `web-1:/path` is on a host, everything else is here, `C:\` included; one side must be a host.
It never replaces a file without `--force`. Upload state is found again
in the server's transfers, by path and size, and the checksum chain says whether it is
the same file, so the CLI keeps no state. An unpacked archive never leaves its target folder (Go's `os.Root`).
Host to host is not offered.

## 3. The clients

**Changed since:** the libraries get [a small front](client-front-door.md) of 21 calls in place of 312, and the CLI uses it.

### Generators, tried on the real description

Swagger 2.0 was turned into OpenAPI 3.0 with `swagger2openapi` where needed,
and the types got the short names that Python and TypeScript use. "Program" lists the hosts and does nothing else;
without any client such a program has 6.7 MB. All on the same machine with 4 cores.

| Go | Reads 2.0 | Lines | Size | Extra modules | Program | Build after a change | Result |
|---|---|---|---|---|---|---|---|
| oapi-codegen 2.9.0 | no | 84,974 | 3.0 MB | 3 | 7.0 MB | 2.9 s | Works after an option against clashing names. `*[]string`, `*string` for every optional field. A 403 is no `error` |
| ogen 1.27.0 | no | 282,749 | 6.8 MB | 18 | 7.0 MB | 11 s | Leaves out 8 operations with files. `OptString` for optional fields |
| go-swagger 0.38.0 | yes | 284,320 | 8.0 MB | 36 | 13.4 MB | 2.5 s | 1,162 files. A pointer for each *required* field |
| OpenAPI Generator 7.28.0 | yes | 231,683 | 6.5 MB | 0 | 7.4 MB | 7.3 s | 582 files, needs Java; `ListHosts(…).Execute()` |
| **our own, a prototype** | yes | **10,341** | **0.45 MB** | **0** | 6.7 MB | **0.4 s** | 309 methods. 124 kinds of reads against a real server: 105 fit, 19 were refused by the server, none was misread |

| TypeScript | Lines | Result |
|---|---|---|
| openapi-typescript 7.13 | 29,352 | Types only. Needs TypeScript 5; the web UI is on 7 |
| @hey-api/openapi-ts 0.99 | 28,535 | Does not compile: a type of ours is named `Array` (of disks), and the generated code hides the built-in one with it |
| OpenAPI Generator, typescript-fetch | 85,349 | 582 files, a class for each group, conversion code for each type |
| **ours: `schema.gen.ts` and a prototype of the operations** | 6,731 + **1,242** | Checked by TypeScript 7 in 0.2 s |

Only ours and oapi-codegen (one call) were run against a server; the others were generated and compiled.

### Choice

**`scripts/api_types` also writes the operations, for Go and TypeScript.** It reads
the description, names the types and stops at a keyword it does not know, all of which exists. The prototype
of the whole Go and TypeScript output has 393 lines. The price is that we maintain it. It is
bounded: it only has to read what `swag` writes from our own code. If it becomes a burden, oapi-codegen is
the way back, and the written layer hides most of that from callers.

So the description **stays Swagger 2.0**. `swag` 1.x writes nothing else, and only the generators we do not
take need version 3. The guide for other languages has the command that converts it.

Python keeps OpenAPI Generator: it works, and its users need none of our build. `api_types` also writes the
prepared description for it, which removes the second copy of the naming rules from `generate.py`.

What the prototype taught:

- In an answer, an optional field is a plain value: absent and empty are the same in the server's Go too. In a
  request it is a pointer, because "leave it" and "set it to empty" differ in a `PATCH`.
- `bulk_exec` and two others answer with one of two types. The Go method returns
  both as named fields, of which one is set; putting them into one struct would silently lose
  fields with the same name.
- New values of an enum may come at any time. Go uses `string`; the published TypeScript
  types allow any other string, while the web UI keeps its closed ones.
- **Error codes come from the description too**, so that no list of them is written by hand, as Python's is now.

### The written layer, equal everywhere

| | Python (exists) | Go | TypeScript |
|---|---|---|---|
| Client | `Client(url, token, ca_file=…)` | `platypus.New(url, token, …)` | `new Client(url, token)` |
| Call | `list_hosts(…)` | `ListHosts(ctx, …)` | `listHosts(…)` |
| Pages | `pages(…)` | `iter.Seq2` | async iterator |
| Errors | class for each code | `*Error`, `IsCode(err, …)` | `ApiError` with `code` |
| Retries | 3, only where [the API guide](../api.md#errors) says it is safe | same | same |
| Bulk task | `wait_for_task` | `WaitForTask` | `waitForTask` |
| Upload in parts | later | with `cp` | later |

About 200 lines each. All refuse `http://` except to this computer (Python refuses it always today), and none has a
way to turn off the certificate check. TypeScript is for Node.js only, and sends with `node:https`: `fetch` can neither take
a certificate authority nor wait longer than 5 minutes, and the server answers no other origin, so a web page could not use it.
**One file, `sdk/cases.json`, holds the behaviour**: answers of a server, and what
the client must do (repeat, wait how long, which error). The tests of the
three languages read the same file.

`cp` with folders, tunnels and a terminal for a person stay in the CLI. A terminal for a program is in all three
libraries: [`host.terminal`](client-front-door.md).

**The CLI** uses the Go library for everything, and `plugin_install_client.go` and most
of `forward_client.go` go away. After step 9b of #594 it lives in `internal/cmd/cli`, one file for each command.
Tables, colours and JSON are one file for all. Kong stays. It has no completion, so a small hidden
command answers for the four shells from Kong's own model; it can also complete host names. The CLI
has 23 MB today, in part because it imports the web framework through `internal/apierror`; with the library's codes that import goes.

The web UI does not change now. It may later take the generated operations in place
of some 3,700 written lines in `lib/api`, page by page. That is no part of this epic.

## 4. Languages and publishing

| Project | Libraries of its own |
|---|---|
| [Docker](https://docs.docker.com/reference/api/engine/sdk/) | Go, Python; 17 others by users |
| [Nomad](https://developer.hashicorp.com/nomad/api-docs/libraries-and-sdks) | Go; those for Java and Scala are now listed as unsupported |
| [Teleport](https://goteleport.com/docs/zero-trust-access/api/), [Boundary](https://developer.hashicorp.com/boundary/docs/go-sdk), [Tailscale](https://github.com/tailscale/tailscale-client-go-v2), [Portainer](https://github.com/portainer/client-api-go), [Grafana](https://github.com/grafana/grafana-openapi-client-go), [Gitea](https://docs.gitea.com/development/api-usage) | Go. We found no other of their own on these pages |
| [Rundeck](https://github.com/rundeck/rundeck-cli) | Java, the language of its CLI |

Each keeps the language that its own CLI uses. Nomad shows what happens to the rest.

- **Go**: the CLI needs it anyway. Also for Terraform providers and operators.
- **Python**: exists. Scripts of administrators, notebooks, Ansible modules.
- **TypeScript**: half of it exists. Few comparable projects have one, so it is the last of the three and the first to leave out.
- **No** Java, C#, Rust, PHP or Ruby library. The guide (#632) has a tried command for
  each; the nightly checks run it for Java and C#. A library follows when people ask, and somebody
  uses it. The Ansible inventory is an example of the Python client.

| | Name | How it is published | Without GitHub Actions |
|---|---|---|---|
| Go | `github.com/WangYihang/Platypus/sdk/go/v2`, package `platypus`, a module of its own in `sdk/go` | A tag `sdk/go/v2.1.0` beside `v2.1.0`. The generated code is in git, as Go fetches it from there | **Works.** `scripts/release.sh` pushes the tag |
| PyPI | `platypus-client` (free on 2026-12-24) | `pypi.yaml`, trusted publishing | By hand with a token of the project, or it waits |
| npm | `platypus-client` (free on 2026-12-24) | A workflow like `pypi.yaml` | By hand, signed in with two factors, or it waits |
| CLI | `platypus-cli` | The GitHub Release has it. Then `install.sh` with a choice of program, a Homebrew tap and a Scoop bucket, whose files `release.sh` writes from `checksums.txt`; the two repositories are still to be made | **Works** |

- The path ends in `/v2` because Go requires it from version 2 on; the tag has the folder without it
  ([reference](https://go.dev/ref/mod#vcs-version)). The CLI uses the folder beside it with `replace`.
- npm takes trusted publishing [only from hosted runners](https://docs.npmjs.com/trusted-publishers), not from our own machine. Tokens that skip the second
  factor [lose direct publishing](https://docs.npmjs.com/about-access-tokens), announced for January 2027. So no plan may
  need a stored npm token. We have not tried a first upload by hand.
- All libraries have the version of the server and the Apache licence, as Python has now.

## 5. How a change of the API is found

Every check starts at `docs/swagger.json`, which comes from the Go code.

| | Check | Time, measured here | Tier |
|---|---|---|---|
| Description | Exists: `swag` again, compare | 15 s | 2 |
| Go | Generate, compare with git, compile | 0.4 s and the build | 2, with the check above |
| | A build of the CLI fails if it uses something that is gone | part of the Go tests | 1 |
| TypeScript | Generate, compare, `tsc` | 0.2 s | 2 |
| Python | Generated for each run, then `mypy` | 3 s and 4 s | 2 |
| Behaviour | `sdk/cases.json` in three languages | seconds, assumed | 2 |
| Real server | One server and agent for all three: every read, and the examples | 29 s for Python, building the server included; about 10 s more for the others, assumed | 2 |
| Java, C# | The commands of the guide | minutes, assumed | 3 |

That is less than a minute more in tier 2. Two things to add:

- **A route that is not described** is found by no client: the terminal shows it. A test compares the routes of
  the server with the description, with a list of exceptions (agents, install scripts, health).
- **A break of the promise** in [What stays stable](../api.md#what-stays-stable). A test compares with the description of the last release:
  no operation, field or parameter may be gone unless the changelog names it, and no parameter newly required.

## 6. Order of work

Sizes are lines written by hand, tests included: S up to 300, M up to 800, L more.

| | Step | Size | Needs |
|---|---|---|---|
| A | `api_types` writes Go operations and codes; `sdk/go` with its layer, `sdk/cases.json`, checks | L | – |
| B | Python: the shared cases. **Done**, with [the calls](client-front-door.md). Its codes stay a list by hand, which a test compares with the description | S | A |
| C | Server: code for signing in, and the page *Account → Command line* | M | – |
| D | Server: end of a terminal with its exit code, its description, test for routes without one | S | – |
| D2 | Agent and server: `exec` byte by byte. **Done** | M | after the CLI, F to K |
| E | Server: downloads that go on as one transfer. **Done** | M | – |
| F | CLI: `forward` and `plugin install` use `sdk/go`, one error output, exit codes | S | A, **#594 step 9b** |
| G | CLI: profiles, key store, `login`, `project`, `host`, `alert`, `problem`, `--json`, completion | L, in two merges | F, C for the browser |
| H | CLI: `exec` and `task` | M | G |
| I | CLI: `terminal`, tried on Windows too | M | G, D |
| J | CLI: `cp` | M | G, E for going on |
| K | `install.sh`, Homebrew, Scoop, Go tag in `release.sh`, guide "Command line" | M | G |
| L | TypeScript: operations, [the calls](client-front-door.md), package. **Done** | M | A, B |
| M | Guide for other languages, Ansible inventory, nightly check | S | B |

```
now:            A ── B ── L, M         C      D      E       (none touches cmd/platypus-cli)
after 9b:       F ── G ─┬─ H
                        ├─ I
                        ├─ J
                        └─ K
```

A, C, D and E can start at once and side by side; H, I, J and K too, once G is there. D and E both change the
description, so the second one generates it anew. After G #628 is useful, after J #629 is complete.

**Not here:** the CLI for administration (users, roles, settings), a Terraform provider, host to host copies, terminals that survive a lost connection.

## Before the merge

This branch waits until v2.0.0 is out. The merge has to look at these:

- **The migration** is `000114_download_resume.sql`. 000113 belongs to a repair for v2.0.0. Until that is on
  `main`, the migration lint, and with it `TestMigrationLint`, reports the gap. If `main` has a 000114 by
  then, the lint says that too.
- **Files that are generated**: on a conflict take those of `main`, then run `scripts/task gen -- proto swagger`,
  which also writes the types of the web UI and the Go and TypeScript clients. New fields of `main` in `rpc.proto` could
  have taken the numbers of `raw`, `stdout_truncated` and `stderr_truncated` in `ExecRequest` and `ExecResponse`.
- **New operations of `main`** need a description. Those only for the web UI are marked `x-web-ui`, see
  [the calls](client-front-door.md).
- **The changelog**: our entries move from the section of v2.0.0 to that of v2.1.0. The guides say v2.1.0 already.
- **Codes for the command line** name their server now. `forward` of a `platypus-cli` before this does not take them.
- **Not tried yet**: the workflows `npm.yaml` and `pypi.yaml`, a whole `release.sh`, Homebrew and Scoop, the CLI on
  Windows and macOS, `exec` with `raw` on Windows, and an agent of v2.0.0 with the new server.

## Decisions

1. **Our own small generator writes the Go and TypeScript code**, inside `scripts/api_types`. A new field changes 2 lines
   in a file of 10,000, and no foreign module is added. A mistake in it is ours to repair.
2. **The program stays `platypus-cli`.** Homebrew has another program named `platypus`. Who wants it short sets an alias.
3. **The token of `login` may do what the commands of the CLI need and the user's role has**, for 90 days. The page lists
   that before it gives the code, and the user can choose less. The browser session makes the token: a token never makes another one.
4. **Without a key store the token is in a file that only its owner can read**, and `login` says so.
5. **The packages for Python and npm wait for GitHub Actions.** The Go library and the CLI do not need it.
6. **Python, Go and TypeScript, and a guide for the rest.** TypeScript comes last.
