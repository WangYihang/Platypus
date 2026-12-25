# Python client for Platypus

For scripts that use a [Platypus](https://github.com/WangYihang/Platypus) server
of version 2. **Start with the [guide](https://github.com/WangYihang/Platypus/blob/main/docs/sdk.md)**: a token, the first program, commands,
files, errors and retries. This page has what is particular to Python.

It needs Python 3.11 or newer. From version 2.1.0 on:

```sh
pip install platypus-client
```

## Use

```python
from platypus_client import Client

client = Client()  # PLATYPUS_SERVER and PLATYPUS_TOKEN
print(client.host("web-1").exec("uname", "-r").stdout)

for result in client.exec("uptime", tags=["role=web"]).results():
    print(result.host, result.exit_code, result.stdout)
```

| Call | What it does |
|---|---|
| `Client`, `projects`, `project` | Connect; the names of the projects; the same client for another one |
| `hosts`, `host` | Hosts by tag, text or status; one by its name or id |
| `install_command` | The command that adds a new host |
| `exec` | Starts a command on many hosts, as a task |
| `task`, `tasks` | A task from before; all of them |
| `task.results`, `cancel`, `retry` | The result of each host as it comes; stop it; again where it failed |
| `host.exec` | Runs a command and waits for it |
| `host.terminal` | A shell for a program that answers questions; `container="shop-web"` starts it in a container |
| `host.upload`, `download` | Copy a file |
| `host.files`, `read_file` | A directory; the contents of a small file |
| `alerts`, `acknowledge`, `problems` | What needs attention |
| `api`, `project_id` | Every operation of the API, and the id that most of them need |

* **Without the environment**: `Client(address, token, project=…, ca_file=…)` reads none of its variables.
* **Every host** is `all=True` for `exec`. A tag without its value, such as `role=` from an empty variable, is an error.
* **Output is text.** For bytes, copy a file.

### A terminal

```python
with host.terminal(columns=80, rows=24) as terminal:
    terminal.write("exec sudo -k id\r")  # "\r" is Enter, "\x03" is Ctrl+C
    output = ""
    while "password" not in output:
        if not (more := terminal.read()):
            raise RuntimeError(output)
        output += more
    terminal.write(password + "\r")
    print("".join(terminal), terminal.exit_code)
```

With `exec`, the terminal ends with the program and has its exit code. Wait for each question before the answer, as
programs such as sudo throw away what was typed before it.

It returns once the shell runs, so nothing that is written before that gets lost. `read` waits for output and gives it
as text with the codes of a terminal in it, `""` after the shell has ended. An end that is not the shell's, such as
a host that goes offline, is `errors.TerminalError` with `code` and `reason`. Read all the time: the
server waits for you, and closes the terminal after five minutes. Terminals are in the activity log.

### Every other operation

`client.api` has them all, with the name of their `operationId` in
[swagger.yaml](https://github.com/WangYihang/Platypus/blob/main/docs/swagger.yaml):

```python
client.api.list_host_containers(client.project_id, host.id)
```

* What they take and return is in `platypus_client.models`. Names that Python reserves end with `_`:
  `exec_`, `async_`, `from_`.
* **A field that the server did not send is `None`**, and so may be a list.
* **Lists**: `client.api.pages(client.api.list_users, limit=200)` asks for one page after the other.
* **Exports and downloads** return `bytes`.

### Errors

A refused call raises the class of its code from `platypus_client.errors`, all of
them an `ApiError` with `status`, `code`, `message` and `details`:

```python
from platypus_client import errors

try:
    host.exec("uptime")
except errors.Offline:
    ...                                    # not connected at the moment
except errors.Forbidden as e:
    print("missing:", e.permission)
```

`NotFound` also means that no host or project has the name, `Ambiguous` that several have it.
`ConnectionFailed` means no answer at all, or a certificate that is not trusted.
All are a `PlatypusError`. A local file that is there already is a `FileExistsError`.

`retries=` changes how often a call is repeated where that is safe.

### Examples

[List hosts](https://github.com/WangYihang/Platypus/blob/main/sdk/python/examples/list_hosts.py), [run a command on the hosts with a
tag](https://github.com/WangYihang/Platypus/blob/main/sdk/python/examples/run_command.py), [copy a file to
them](https://github.com/WangYihang/Platypus/blob/main/sdk/python/examples/copy_file.py), [read the
findings](https://github.com/WangYihang/Platypus/blob/main/sdk/python/examples/findings.py).

## Versions

The client has the version of the server it was made from. It works with later
servers of the same major version, except for operations that the
[changelog](https://github.com/WangYihang/Platypus/blob/main/CHANGELOG.md) names as
removed; for new operations, take a newer client.

The calls above stay as they are within version 2. The operations of `api` keep their names as the API does, but
**the names of their types may change in a minor version**: they come from the server's code.

## Licence

The client is under the Apache License 2.0. The rest of the Platypus repository,
the server included, is under the LGPL 3.0.

## Work on it

`platypus_client/_generated` comes from `docs/swagger.json` with
[OpenAPI Generator](https://openapi-generator.tech) and is not in git. The rest is
written by hand. `sdk/cases.json` says what every client does with an answer, `sdk/calls.json` what each call sends and
returns, `sdk/terminals.json` what goes through a terminal; the tests read them.

```sh
scripts/task gen -- python    # after a change of the API
scripts/task lint -- python   # mypy
scripts/task test -- python   # with a server and an agent built from source
scripts/task build VERSION=v2.1.0 -- python   # the package, in build/python; needs Java 11 or newer
```
