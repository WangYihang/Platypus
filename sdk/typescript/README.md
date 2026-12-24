# TypeScript client for Platypus

For programs that use a [Platypus](https://github.com/WangYihang/Platypus) server
of version 2. Read [Using the REST API](https://github.com/WangYihang/Platypus/blob/main/docs/api.md)
first: tokens, error codes, limits and what stays stable are the same here.

It runs on Node.js 22 or newer and needs no other package. It is not for web pages: a page would show its
token to everybody, and the server answers no other origin. From version 2.1.0 on:

```sh
npm install platypus-client
```

Until then, build it from a checkout:

```sh
scripts/task build VERSION=v2.1.0 -- sdk-ts
npm install build/sdk-ts/*.tgz
```

## Use

```ts
import { Client } from "platypus-client";

const client = new Client(); // PLATYPUS_SERVER and PLATYPUS_TOKEN
const host = await client.host("web-1");
console.log((await host.exec("uname", "-r")).stdout);

const task = await client.exec({ tags: ["role=web"] }, "uptime");
for await (const result of task.results()) {
    console.log(result.host, result.exitCode, result.stdout);
}
```

| Call | What it does |
|---|---|
| `new Client`, `projects`, `project` | Connect; the names of the projects; the same client for another one |
| `hosts`, `host` | Hosts by tag, text or status; one by its name or ID |
| `installCommand` | The command that adds a new host |
| `exec` | Starts a command on many hosts, as a task |
| `task`, `tasks` | A task from before; all of them |
| `task.results`, `cancel`, `retry` | The result of each host as it comes; stop it; again where it failed |
| `host.exec` | Runs a command and waits for it |
| `host.upload`, `download` | Copy a file |
| `host.files`, `readFile` | A directory; the contents of a small file |
| `alerts`, `acknowledge`, `problems` | What needs attention |
| `api`, `projectId` | Every operation of the API, and the ID that most of them need |

* **The server** comes from `PLATYPUS_SERVER`, `PLATYPUS_TOKEN`, `PLATYPUS_PROJECT` and `PLATYPUS_CA`, or from
  `new Client({ address, token })`, which reads none of them. With only one project, it needs no name.
* **Lists** are loops over all pages: `for await (const host of client.hosts({ status: "offline" }))`.
* **`exec` on many hosts needs a filter.** `{ all: true }` is every host. A tag without its value, such as
  `role=` from an empty variable, is an error.
* **An exit code other than 0 is a result**, no error. A command that did not run is one, `NotRun`. A command
  may take 5 minutes. Its output is text: copy a file for bytes.
* **`upload` and `download` do not replace a file** without `{ replace: true }`. The file appears once it is complete.
* **A server with its own certificate authority** needs `PLATYPUS_CA`, the file, or `ca`, its contents (PEM):
  the authority's certificate and not only the server's own. The web UI offers it
  under **AI agents**. There is no way to turn the check off: whoever is in between
  could read the token. For the same reason `http://` works only for this computer.
* **A proxy** in `HTTPS_PROXY` is used by Node.js 24 and newer. For anything else, `transport` replaces how requests are sent.

### Every other operation

`client.api` has them all: `list_hosts` in
[swagger.yaml](https://github.com/WangYihang/Platypus/blob/main/docs/swagger.yaml) is `listHosts`.

```ts
const project = await client.projectId();
const { containers } = await client.api.listHostContainers(project, host.id);
```

* What they take and return is in `types`, with the names of the API: `import type { types } from "platypus-client"`.
* **Lists**: `pages((cursor) => client.api.listUsers({ cursor }))` asks for one page after the other.
* **Exports and downloads** return an `Answer`: `await answer.bytes()`, or a loop over its parts.

### Errors

A refusal or a failure of the server is an `ApiError` with `status`, `code`, `message` and `details`:

```ts
import { isCode } from "platypus-client";

try {
    await host.exec("uptime");
} catch (e) {
    if (isCode(e, "offline")) { /* not connected at the moment */ }
    else if (isCode(e, "forbidden")) console.log("missing:", e.permission);
    else throw e;
}
```

`not_found` also means that no host or project has the name, `Ambiguous` that several have it.
`ConnectionFailed` means no answer at all, or a certificate that is not trusted.
All are a `PlatypusError`. A local file that is there already has the code `EEXIST`, as in Node.js.

The client repeats a call up to 3 times (`retries`) where that is safe: after
`rate_limited`, `unavailable` and `request_timeout`, with the pause the server asks for if that is at
most a minute; and a read that got no answer. It never repeats a change that
may have happened. `upload` and `download` go on where they were, for about two minutes without progress. If the
file changed meanwhile, that is an error.

### Examples

[List hosts](https://github.com/WangYihang/Platypus/blob/main/sdk/typescript/examples/list-hosts.ts), [run a command on the hosts
with a tag](https://github.com/WangYihang/Platypus/blob/main/sdk/typescript/examples/run-command.ts), [read the
findings](https://github.com/WangYihang/Platypus/blob/main/sdk/typescript/examples/findings.ts).

## Versions

The client has the version of the server it was made from. It works with every
later server of the same major version; for new operations, take a newer client.

The calls above stay as they are within version 2. The operations of `api` keep their names as the API does, but
**the names in `types` may change in a minor version**: they come from the server's code.

## Licence

The client is under the Apache License 2.0. The rest of the Platypus repository,
the server included, is under the LGPL 3.0.

## Work on it

The files `src/api/*.gen.ts` come from `docs/swagger.json` with `scripts/api_types`. The rest is
written by hand. `sdk/cases.json` says what every client does with an answer, `sdk/calls.json` what each call sends and
returns; the tests read them. They run on Node.js 22.18 or newer, which takes TypeScript as it is.

```sh
scripts/task gen -- swagger   # after a change of the API
scripts/task lint -- sdk-ts   # tsc
scripts/task test -- sdk-ts   # without a server
scripts/task test -- python   # with a server and an agent built from source
```
