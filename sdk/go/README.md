# Go client for Platypus

For programs that use a [Platypus](https://github.com/WangYihang/Platypus) server
of version 2. **Start with the [guide](https://github.com/WangYihang/Platypus/blob/main/docs/sdk.md)**: a token, the first program, commands,
files, errors and retries. This page has what is particular to Go.

It needs Go 1.26 or newer. From version 2.1.0 on:

```sh
go get github.com/WangYihang/Platypus/sdk/go/v2
```

## Use

```go
import platypus "github.com/WangYihang/Platypus/sdk/go/v2"

client, err := platypus.New() // PLATYPUS_SERVER and PLATYPUS_TOKEN
// …
host, err := client.Host(ctx, "web-1")
// …
result, err := host.Exec(ctx, "uname", "-r")
// …
fmt.Print(result.Stdout)
```

| Call | What it does |
|---|---|
| `New`, `Projects`, `Project` | Connect; the names of the projects; the same client for another one |
| `Hosts`, `Host` | Hosts by tag, text or status; one by its name or ID |
| `InstallCommand` | The command that adds a new host |
| `Exec` | Starts a command on many hosts, as a task |
| `Task`, `Tasks` | A task from before; all of them |
| `task.Results`, `Cancel`, `Retry` | The result of each host as it comes; stop it; again where it failed |
| `host.Exec` | Runs a command and waits for it |
| `host.Upload`, `Download` | Copy a file; `OnProgress` says how far it is |
| `host.Files`, `ReadFile` | A directory; the contents of a small file |
| `host.Terminal` | A shell for a program that answers questions; `WithShell` chooses it, `InContainer("shop-web")` starts it in a container |
| `client.AttachTerminal` | Comes back to a shell that was started with `Keep` or in the web UI; both take a client with the token of `ExchangeTerminalCode`, for which a person signs in |
| `Alerts`, `Acknowledge`, `Problems` | What needs attention |
| `API`, `ProjectID` | Every operation of the API, and the ID that most of them need |

* **Without the environment**: `New(WithServer(address, token), WithProject(…), WithCA(pem))` reads none of its variables.
* **Every host** is `Filter{All: true}` for `Exec`. A tag without its value, such as `role=` from an empty variable, is an error.
* **Output is text.** For bytes, copy a file.
* **Time limits** come from the context.

### Every other operation

The package `api` has them all: `list_hosts` in
[swagger.yaml](https://github.com/WangYihang/Platypus/blob/main/docs/swagger.yaml) is `ListHosts`.

```go
project, err := client.ProjectID(ctx)
// …
list, err := client.API().ListHostContainers(ctx, project, host.ID, nil)
```

* **In an answer**, a field that the server did not send is empty. Times are text, as the API sends them.
* **In a request**, a field that may be left out is a pointer, and nil leaves it
  out: `new(false)` turns a setting off, nil keeps it. An empty list is sent, nil is not.
* **Lists**: `api.Pages` asks for one page after the other.
* **Downloads and exports** return the `*http.Response`; close its body.

### Errors

A refusal or a failure of the server is a `*platypus.Error` with `Status`, `Code`, `Message`
and, when one is missing, `Permission`. Without an answer it is the error of `net/http`.

```go
if errors.Is(err, platypus.ErrOffline) { … }
if refused, ok := errors.AsType[*platypus.Error](err); ok && refused.Code == "rate_limited" { … }
```

`ErrNotFound` and `ErrForbidden` work like `ErrOffline`. `ErrNotFound` also means that no host or project has the name,
`ErrAmbiguous` that several have it. A file that is there already is `fs.ErrExist`, on a host and on your computer.

`api.WithRetries` changes how often a call is repeated where that is safe. One whose body is a stream that cannot be
read twice is never repeated.

## Versions

The client has the version of the server it was made from. It works with later
servers of the same major version, except for operations that the
[changelog](https://github.com/WangYihang/Platypus/blob/main/CHANGELOG.md) names as
removed; for new operations, take a newer client.

The calls above stay as they are within version 2. The operations of `API` keep their names as the API does, but
**the names of their types may change in a minor version**: they come from the server's code.

## Licence

The client is under the Apache License 2.0. The rest of the Platypus repository,
the server included, is under the LGPL 3.0.

## Work on it

The files `api/*.gen.go` come from `docs/swagger.json` with `scripts/api_types`. They are in
git, because Go fetches the module from there. The rest is written by hand.
`sdk/cases.json` says what every client does with an answer, `sdk/calls.json` what each call sends and
returns, `sdk/terminals.json` what goes through a terminal; the tests read them.

```sh
scripts/task gen -- swagger   # after a change of the API
scripts/task test -- sdk-go   # without a server
scripts/task test -- python   # with a server and an agent built from source
```
