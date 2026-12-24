# Go client for Platypus

For programs that use a [Platypus](https://github.com/WangYihang/Platypus) server
of version 2. Read [Using the REST API](https://github.com/WangYihang/Platypus/blob/main/docs/api.md)
first: tokens, error codes, limits and what stays stable are the same here.

It needs Go 1.26 or newer and no other module. From version 2.1.0 on:

```sh
go get github.com/WangYihang/Platypus/sdk/go/v2
```

## Use

```go
import platypus "github.com/WangYihang/Platypus/sdk/go/v2"

client, err := platypus.New("https://platypus.example.com", token)
// …
host, err := client.GetHost(ctx, project, hostID)
if platypus.IsCode(err, platypus.CodeNotFound) {
	// …
}
```

* **Every operation of the API is a method** of `Client`. `list_hosts` in
  [swagger.yaml](https://github.com/WangYihang/Platypus/blob/main/docs/swagger.yaml) is `ListHosts`.
* **In an answer**, a field that the server did not send is empty. Times are text, as the API sends them.
* **In a request**, a field that may be left out is a pointer, and nil leaves it
  out: `new(false)` turns a setting off, nil keeps it. An empty list is sent, nil is not.
* **Lists**: `Pages` asks for one page after the other.
* **Downloads and exports** return the `*http.Response`; close its body.
* **Bulk tasks**: start one with `Async: new(true)`, then `WaitForTask`.
* **Time limits** come from the context. Without one, a call waits 330 seconds for its answer.
* **A server with its own certificate authority** needs `WithCA(pem)`, the
  authority's certificate and not only the server's own. The web UI offers it under
  **AI agents**. There is no option that turns the check off: whoever is in
  between could read the token. For the same reason `http://` works only for this computer.

### Errors

A refusal or a failure of the server is an `*Error` with `Status`, `Code`, `Message`
and, for `CodeForbidden`, `Permission`. Without an answer it is the error of `net/http`.

The client repeats a call up to 3 times (`WithRetries`) where that is safe: after
`rate_limited`, `unavailable` and `request_timeout`, with the pause the server asks for
if that is at most a minute; and a read that got no answer. It never repeats a
change that may have happened, nor one whose body is a stream that cannot be read twice.

## Versions

The client has the version of the server it was made from. It works with every
later server of the same major version; for new operations, take a newer client.

## Licence

The client is under the Apache License 2.0. The rest of the Platypus repository,
the server included, is under the LGPL 3.0.

## Work on it

The files `*.gen.go` come from `docs/swagger.json` with `scripts/api_types`. They are in
git, because Go fetches the module from there. The rest is written by hand.
`sdk/cases.json` says what every client does with an answer; the tests read it.

```sh
scripts/task gen -- swagger   # after a change of the API
scripts/task test -- sdk-go   # without a server
scripts/task test -- python   # with a server and an agent built from source
```
