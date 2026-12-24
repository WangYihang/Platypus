# Python client for Platypus

For scripts that use a [Platypus](https://github.com/WangYihang/Platypus) server
of version 2. Read [Using the REST API](https://github.com/WangYihang/Platypus/blob/main/docs/api.md)
first: tokens, error codes, limits and what stays stable are the same here.

It needs Python 3.11 or newer. From version 2.1.0 on:

```sh
pip install platypus-client
```

Until then, build it from a checkout, which also needs Java 11 or newer. Its calls will
become fewer and shorter in 2.1.0, so a script written now will need changes:

```sh
scripts/task build VERSION=v2.0.0 -- python
pip install build/python/*.whl
```

## Use

```python
from platypus_client import Client

client = Client("https://platypus.example.com", token)
for page in client.pages(client.list_hosts, project, limit=200):
    for host in page.hosts or []:
        print(host.hostname, host.online)
```

* **Every operation of the API is a method** with the name of its `operationId` in
  [swagger.yaml](https://github.com/WangYihang/Platypus/blob/main/docs/swagger.yaml), such as `list_hosts`. What it takes and
  returns is in `platypus_client.models`. Names that Python reserves end with `_`:
  `exec_`, `async_`, `from_`.
* **A field that the server did not send is `None`**, and so may be a list.
* **A server with its own certificate authority** needs `ca_file="platypus-ca.pem"`,
  the authority's certificate and not only the server's own. The web UI offers it
  under **AI agents**. There is no way to turn the check off: whoever is in between
  could read the token.
* **Lists**: `client.pages(operation, ...)` asks for one page after the other.
* **Exports and downloads** return `bytes`.

### Errors

A refused call raises the class of its code from `platypus_client.errors`, all of
them an `ApiError` with `status`, `code`, `message` and `details`:

```python
from platypus_client import errors

try:
    client.exec_(project, agent, request)
except errors.Offline:
    ...                                    # not connected at the moment
except errors.Forbidden as e:
    print("missing:", e.permission)
```

`ConnectionFailed` means no answer at all, or a certificate that is not trusted.
Both are a `PlatypusError`.

The client repeats a call up to 3 times (`retries=`) where that is safe: after
`rate_limited`, `unavailable` and `request_timeout`, with the pause the server asks for if that is at
most a minute; and a read whose connection broke. It never repeats a change that
may have happened.

### Bulk tasks

```python
task = client.bulk_exec(project, BulkExecRequest(agent_ids=ids, command="uptime", async_=True))
task = client.wait_for_task(project, task, timeout=600)
print(task.counts)
```

After `timeout` it raises `TimeoutError`; the task goes on, and can be waited for
again with its id.

### Examples

[List hosts](https://github.com/WangYihang/Platypus/blob/main/sdk/python/examples/list_hosts.py), [run a command on the hosts with a
tag](https://github.com/WangYihang/Platypus/blob/main/sdk/python/examples/run_command.py), [read the findings](https://github.com/WangYihang/Platypus/blob/main/sdk/python/examples/findings.py).

## Versions

The client has the version of the server it was made from. It works with every
later server of the same major version; for new operations, take a newer client.

## Licence

The client is under the Apache License 2.0. The rest of the Platypus repository,
the server included, is under the LGPL 3.0.

## Work on it

`platypus_client/_generated` comes from `docs/swagger.json` with
[OpenAPI Generator](https://openapi-generator.tech) and is not in git. The rest is
written by hand.

```sh
scripts/task gen -- python    # after a change of the API
scripts/task lint -- python   # mypy
scripts/task test -- python   # with a server and an agent built from source
```
