# Python, Go and TypeScript SDKs

For programs that work with your hosts: list them, run commands, copy files. The
three SDKs have the same short calls. They come with version 2.1.0 of the server
and work with every later server of version 2.

[中文](zh/sdk.md)

- [What to take](#what-to-take)
- [Install](#install)
- [Connect](#connect)
- [List hosts](#list-hosts)
- [Run a command](#run-a-command)
- [Copy a file](#copy-a-file)
- [Errors and retries](#errors-and-retries)
- [More](#more)

## What to take

| For | Take |
|---|---|
| Work by hand, a shell script | [`platypus-cli`](command-line.md) |
| A program in Python, Go or TypeScript | an SDK |
| Java, C#, Rust, PHP or Ruby | a [generated client](other-languages.md) |
| Another language | the [REST API](api.md) |
| An AI client | [MCP](mcp.md) |

## Install

| | Needs | Install |
|---|---|---|
| Python | Python 3.11 | `pip install platypus-client` |
| Go | Go 1.26, a module (`go mod init`) | `go get github.com/WangYihang/Platypus/sdk/go/v2` |
| TypeScript | Node.js 22.18 | `npm install platypus-client` |

Newer versions work too. Run a program with `python list_hosts.py`, `go run .` or `node list-hosts.ts`. The TypeScript SDK is not for web pages: a page would show its token to everybody.

## Connect

In the web UI, open **Account → Tokens → Issue token**. Choose the one project that the
program works in, and only the [permissions](permissions.md#built-in-roles) it needs. For
everything on this page these are `projects:read`, `hosts:read`, `hosts:exec`,
`files:read` and `files:write`.

The SDKs read the address and the token from the environment:

```sh
export PLATYPUS_SERVER=https://platypus.example.com
printf 'Token: '; read -rs PLATYPUS_TOKEN; echo          # not in the shell's history
export PLATYPUS_TOKEN
```

- If the token works in several projects, name one in `PLATYPUS_PROJECT`.
- If the server has a certificate of its own, download its CA certificate under
  **Account → AI agents** and put the path of the file into `PLATYPUS_CA`. Nothing turns the check off:
  whoever is in between could then read the token.

## List hosts

This is a whole program. A loop over the hosts gets all pages of the list.

```python
from platypus_client import Client

client = Client()  # PLATYPUS_SERVER and PLATYPUS_TOKEN

for host in client.hosts():
    print(host.name, "online" if host.online else "offline")
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

func main() {
	client, err := platypus.New() // PLATYPUS_SERVER and PLATYPUS_TOKEN
	if err != nil {
		log.Fatal(err)
	}
	for host, err := range client.Hosts(context.Background(), platypus.Filter{}) {
		if err != nil {
			log.Fatal(err)
		}
		status := "offline"
		if host.Online {
			status = "online"
		}
		fmt.Println(host.Name, status)
	}
}
```

```ts
import { Client } from "platypus-client";

const client = new Client(); // PLATYPUS_SERVER and PLATYPUS_TOKEN

for await (const host of client.hosts()) {
    console.log(host.name, host.online ? "online" : "offline");
}
```

To get only some of them, filter by tag, text or status, such as `offline`.

The sections below go on with `client`. As one program with all imports, their code is in the repository:
[Python](../sdk/python/examples/guide.py), [Go](../sdk/go/examples/guide/main.go),
[TypeScript](../sdk/typescript/examples/guide.ts).

## Run a command

On one host:

```python
host = client.host(sys.argv[1])  # its name, such as web-1
result = host.exec("uname", "-r")
print(result.exit_code, result.stdout)
```

```go
host, err := client.Host(ctx, os.Args[1]) // its name, such as web-1
if err != nil {
	return err
}
result, err := host.Exec(ctx, "uname", "-r")
if err != nil {
	return err
}
fmt.Println(result.ExitCode, result.Stdout)
```

```ts
const host = await client.host(process.argv[2] ?? ""); // its name, such as web-1
const { exitCode, stdout } = await host.exec("uname", "-r");
console.log(exitCode, stdout);
```

- An exit code other than 0 is a result, not an error.
- There is no shell in between. For a pipe or a variable, run `sh` with `-c` and the line.
- A command may take 5 minutes. After that it is stopped.

On all hosts with a tag, at most 500. The results come as the hosts finish:

```python
task = client.exec("uptime", tags=["role=web"])
for result in task.results():
    print(result.host, result.state, result.stdout)
```

```go
task, err := client.Exec(ctx, platypus.Filter{Tags: []string{"role=web"}}, "uptime")
if err != nil {
	return err
}
for result, err := range task.Results(ctx) {
	if err != nil {
		return err
	}
	fmt.Println(result.Host, result.State, result.Stdout)
}
```

```ts
const task = await client.exec({ tags: ["role=web"] }, "uptime");
for await (const result of task.results()) {
    console.log(result.host, result.state, result.stdout);
}
```

`state` is `succeeded`, `failed`, or `offline` for a host that is not connected. With `unknown` the command may
have run. Without a filter the call is an error, so that no command reaches all hosts by mistake.

## Copy a file

From the host, and to the host:

```python
host.download("/etc/hosts", "hosts.txt", replace=True)
host.upload("hosts.txt", "/tmp/hosts-copy.txt", replace=True)
```

```go
if err := host.Download(ctx, "/etc/hosts", "hosts.txt", platypus.Replace()); err != nil {
	return err
}
if err := host.Upload(ctx, "hosts.txt", "/tmp/hosts-copy.txt", platypus.Replace()); err != nil {
	return err
}
```

```ts
await host.download("/etc/hosts", "hosts.txt", { replace: true });
await host.upload("hosts.txt", "/tmp/hosts-copy.txt", { replace: true });
```

Without *replace*, a file that is there already is an error. The new file appears once it is complete.

## Errors and retries

A call that the server refuses is an error with a code. Here the code is that of a host that is not connected:

```python
try:
    print(host.exec("df", "-h").stdout)
except errors.Offline:
    print(host.name, "is offline")
```

```go
disks, err := host.Exec(ctx, "df", "-h")
if errors.Is(err, platypus.ErrOffline) {
	fmt.Println(host.Name, "is offline")
	return nil
}
if err != nil {
	return err
}
fmt.Println(disks.Stdout)
```

```ts
try {
    console.log((await host.exec("df", "-h")).stdout);
} catch (e) {
    if (!isCode(e, "offline")) throw e;
    console.log(host.name, "is offline");
}
```

| What happened | Python (`errors`) | Go | TypeScript |
|---|---|---|---|
| The host is not connected | `Offline` | `ErrOffline` | code `offline` |
| A permission is missing; `permission` names it | `Forbidden` | `ErrForbidden` | code `forbidden` |
| No host or project has this name | `NotFound` | `ErrNotFound` | code `not_found` |
| The command could not start | `NotRun` | `ErrNotRun` | `NotRun` |
| No answer, or a certificate that is not trusted | `ConnectionFailed` | the error of `net/http` | `ConnectionFailed` |

The other codes are in the [API guide](api.md#errors).

The SDKs repeat a call by themselves, up to 3 times, but only where that is safe: when the server was too
busy, and when a read got no answer. A command or another change that may have happened is not
repeated. A copy goes on where it stopped after a broken connection.

## From v2.8.0 to v2.9.0

The calls on this page stay as they are. If you use `client.api`, in Go `client.API()`, for these, change your program when you take the SDK of v2.9.0:

- **A security scan, a config audit and a host report** give what was started, not the result: `ResumableJobResponse` for the first two, `BulkTaskView` for the report.
- **Refreshing an inventory and the check of installed files** give the result or, after two seconds, `StillReadingJSON`. If it has `waiting_task_id`, the server is busy and starts it later ([API](api.md#work-on-one-host)). In Go the answer is a struct with a field for each, and one of them is `nil`; in TypeScript it is a union of both; in Python it is an object of one or the other class: ask with `isinstance`, as type checkers know only the result.
- **Installing and upgrading a plugin** have the same form: the result, or with `async` the task.

**An SDK of v2.8.0 with a server of v2.9.0** gives no error there, but an answer without the expected fields, in Python also `None`. Upgrade it with the server if you use these calls.
What to ask afterwards is in [the REST API](api.md#work-on-one-host).

## More

- **A terminal**, for a program that answers questions or stays in a folder: `host.terminal`, in
  [Python](../sdk/python/README.md#a-terminal), [Go](../sdk/go/README.md#use) and
  [TypeScript](../sdk/typescript/README.md#a-terminal).
- **All calls** are in the READMEs: [Python](../sdk/python/README.md#use), [Go](../sdk/go/README.md#use),
  [TypeScript](../sdk/typescript/README.md#use).
- **Everything else in the REST API** is behind `client.api`, in Go `client.API()`, with the names from
  [swagger.yaml](swagger.yaml).
