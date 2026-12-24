# Go client for Platypus

For programs that use a [Platypus](https://github.com/WangYihang/Platypus) server
of version 2. Read [Using the REST API](https://github.com/WangYihang/Platypus/blob/main/docs/api.md)
first: tokens, error codes, limits and what stays stable are the same here.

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
| `Alerts`, `Acknowledge`, `Problems` | What needs attention |
| `API`, `ProjectID` | Every operation of the API, and the ID that most of them need |

* **The server** comes from `PLATYPUS_SERVER`, `PLATYPUS_TOKEN`, `PLATYPUS_PROJECT` and `PLATYPUS_CA`, or from
  `WithServer(address, token)`, which reads none of them. With only one project, it needs no name.
* **Lists** are loops over all pages: `for host, err := range client.Hosts(ctx, filter)`.
* **`Exec` on many hosts needs a filter.** `Filter{All: true}` is every host. A tag without its value, such as
  `role=` from an empty variable, is an error.
* **An exit code other than 0 is a result**, no error. A command that did not run is one, `ErrNotRun`. A command
  may take 5 minutes. Its output is text: copy a file for bytes.
* **Which one to take**: `Exec` for one command, `Terminal` when a program must answer questions or keep a
  folder, and `platypus-cli terminal web-1` for a person.
* **`Upload` and `Download` do not replace a file** without `Replace()`. The file appears once it is complete.
* **Time limits** come from the context.
* **A server with its own certificate authority** needs `PLATYPUS_CA` or `WithCA(pem)`, the
  authority's certificate and not only the server's own. The web UI offers it under
  **AI agents**. There is no option that turns the check off: whoever is in
  between could read the token. For the same reason `http://` works only for this computer.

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
and, for `api.CodeForbidden`, `Permission`. Without an answer it is the error of `net/http`.

```go
if api.IsCode(err, api.CodeOffline) { … }
if errors.Is(err, platypus.ErrNotFound) { … } // no host has the name
```

The client repeats a call up to 3 times (`api.WithRetries`) where that is safe: after
`rate_limited`, `unavailable` and `request_timeout`, with the pause the server asks for
if that is at most a minute; and a read that got no answer. It never repeats a
change that may have happened, nor one whose body is a stream that cannot be read twice.
`Upload` and `Download` go on where they were, for about two minutes without progress. If the
file changed meanwhile, that is an error.

## Versions

The client has the version of the server it was made from. It works with every
later server of the same major version; for new operations, take a newer client.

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
