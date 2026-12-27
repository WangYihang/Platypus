# A small library in front (#627)

**Status: accepted** (2026-12-24), with all three [questions](#questions) answered as recommended. The marks on the
operations of the web UI, the Go library but for `host.Dial`, and the Python and TypeScript libraries are done. It changes section 3 of
[The command line and the client libraries](cli-and-sdk.md#3-the-clients).

**In short.** Today every operation of the API is a method of the client: 312. In their place come
**21 calls written by hand**, with the same names in Go, Python and TypeScript, and the CLI uses them too.
The generated operations stay behind one door, `client.API()`.

## The calls

| Call | What it does | Why it is there |
|---|---|---|
| `New` | Takes address, token, project and certificate, or reads `PLATYPUS_SERVER`, `_TOKEN`, `_PROJECT` and `_CA` | everything needs it |
| `Projects` | Names of the projects | CLI, guide, MCP, examples |
| `Project(name)` | The same client for another project | CLI, examples |
| `Hosts(filter)` | Hosts by tag, text or status | CLI, guide, MCP, examples |
| `Host(name)` | One host, by name or id | CLI, MCP |
| `InstallCommand(os)` | The command that adds a new host | the install guide; for cloud-init and the like |
| `Exec(filter, command)` | Starts a command on many hosts, returns a task | CLI, examples |
| `Task(id)`, `Tasks` | A task from before; all tasks | CLI |
| `task.Results` | The result of each host as it comes, until all are there | CLI, examples |
| `task.Cancel`, `task.Retry` | Stop it; again where it did not succeed | CLI |
| `host.Exec(command)` | Runs a command, returns output and exit code | CLI, guide, MCP |
| `host.Upload`, `host.Download` | Copies a file | CLI |
| `host.Files(dir)`, `host.ReadFile(path)` | Lists a directory; the contents of a small file | MCP; `cp -r` needs the first |
| `Alerts(filter)`, `Acknowledge(alerts)` | Alerts, and marking them as seen | CLI; the first in MCP too |
| `Problems(filter)` | What is broken on the hosts | CLI, MCP |
| `API` | The generated operations | the rest |

**How it was chosen.** A call is in if a [command of the CLI](cli-and-sdk.md#1-the-commands) needs it, or if at least
two of these have it: the first calls of the [API guide](../api.md#first-calls), the tools for
[AI clients](../mcp.md), the examples of the clients. Two exceptions: `InstallCommand` and
`ReadFile`. All these sources are our own. We have no numbers on what users call.

**Nothing to carry around:**

- The project is part of the client. With one project, it needs no name.
- A host has its methods. That some routes want the id of the host and others that of its agent stays inside.
- Lists are loops over all pages, without a cursor.
- `Host` with a name that two hosts have is an error with both ids, as in the CLI.
- `Exec` on many hosts without a filter is an error. All hosts must be asked for: `Filter{All: true}`, `all=True`.
- An exit code other than 0 is a result. A command that could not start is an error, and so is an offline host.
- `Upload` and `Download` do not replace a file unless told to. A large file is sent in parts.

**Left out**, and reached through `API`: tags, usage over time, inventory, security findings, activity, inspections,
plugins, users, settings. The first candidates for later are setting tags and the findings, which is one of
today's Python examples. A call that is missing can come in any release; one that is there cannot go.

**In all three since then**: `host.terminal(columns, rows)` with write, read, resize, close and the exit code, for a
program that answers questions or keeps a folder. For one command there is `exec`, for a person `platypus-cli terminal`,
so no library joins it to the keyboard. It returns once the shell runs: what is written cannot get lost before that.
Python and TypeScript take a WebSocket library for it (`websockets`, `ws`), each without packages of its own, and as a
plain dependency: an extra to install would be one more thing to know. A web page has no direct way, as the server
answers no other origin and the token must not be there; the TypeScript library has an example with xterm.js that
goes through a program of the user.

**Only in Go**, as the CLI needs it: `host.Dial`, which reaches a port through the host.
The CLI uses `API` for signing in, installing plugins and the details of an alert.

**What building Go changed:**

- `Problems` has a filter of its own (kind, severity, host, tag): a problem has no status, and the text of a host's filter
  would mean something else there.
- `ProjectID` is new, since most operations of `API` need the ID.
- `InstallCommand` checks the server's certificate, as the [hardening guide](../hardening.md) wants. For a server with its own
  authority, `SkipTLSVerify()` must be asked for. The web UI skips the check where it would fail and says so beside the switch: a new
  server has a certificate of its own, which no new host knows, and somebody reads the command before running it. A program
  puts it into cloud-init, where nobody looks.
- A tag without its value (`role=`) is an error. The server takes it as `role`, any value: with an empty variable a
  command would reach more hosts than meant.
- `Exec` on many hosts leaves out hosts that wait for approval, and its text says so. More than 500 hosts are an error.
- Optional headers are fields of the query struct, like optional questions: a new one then changes no signature.
- `host.Dial` needs the connections of a tunnel, that is yamux, protobuf and two packages of the server. It comes with the CLI's
  port forwarding, or not at all if the CLI can keep its own.

## Before and after

`client` exists, and in "before" also the id of the project. Every example compiles, and mypy accepts the Python
ones. "After" was compiled against signatures only.

| Lines of code | Go before | Go after | Python before | Python after |
|---|---|---|---|---|
| 1. Offline hosts | 14 | 9 | 4 | 3 |
| 2. Command on one host | 15 + 16 | 12 | 6 + 6 | 2 |
| 3. Command on the hosts with a tag | 36 | 15 | 8 | 4 |
| 4. Copy a file to a host | 13 + 16 | 7 | not possible | 2 |
| 5. Critical alerts | 17 | 12 | 5 | 4 |

The lines count the whole function. 16 and 6 are for finding a host by its name, which tasks 2 and 4 need.

**1. Which hosts are offline?**

```go
// before
pages := platypus.Pages(func(cursor string) (*platypus.HostListResponse, error) {
	return client.ListHosts(ctx, project, &platypus.ListHostsQuery{Status: []string{"offline"}, Cursor: cursor})
})
for page, err := range pages {
	if err != nil {
		return err
	}
	for _, h := range page.Hosts {
		fmt.Println(h.Hostname, h.LastSeenAt)
	}
}
// after
for host, err := range client.Hosts(ctx, platypus.Filter{Status: "offline"}) {
	if err != nil {
		return err
	}
	fmt.Println(host.Name, host.LastSeen)
}
```

```python
# before
for page in client.pages(client.list_hosts, project, status=["offline"]):
    for host in page.hosts or []:
        print(host.hostname, host.last_seen_at)
# after
for host in client.hosts(status="offline"):
    print(host.name, host.last_seen)
```

**2. Run a command on `web-1`**

```go
// before; findHost is a function of your own: 16 lines with Pages, ListHosts and a comparison of the names
host, err := findHost(ctx, client, project, "web-1")
if err != nil {
	return err
}
r, err := client.Exec(ctx, project, host.AgentID, &platypus.V2RPCExecBody{Command: "uname", Args: []string{"-r"}})
if err != nil {
	return err
}
if r.Error != "" {
	return fmt.Errorf("not started: %s", r.Error)
}
fmt.Print(r.Stdout)
// after
host, err := client.Host(ctx, "web-1")
if err != nil {
	return err
}
r, err := host.Exec(ctx, "uname", "-r")
if err != nil {
	return err
}
fmt.Print(r.Stdout)
```

```python
# before, with a find_host of your own
host = find_host(client, project, "web-1")
r = client.exec_(project, host.agent_id or "", V2RPCExecBody(command="uname", args=["-r"]))
if r.error:
    sys.exit(f"not started: {r.error}")
print(r.stdout, end="")
# after
print(client.host("web-1").exec("uname", "-r").stdout, end="")
```

**3. Run `uptime` on all hosts with the tag `role=web`, print the failures**

```go
// before
var agents []string
pages := platypus.Pages(func(cursor string) (*platypus.HostListResponse, error) {
	return client.ListHosts(ctx, project, &platypus.ListHostsQuery{Tag: []string{"role=web"}, Limit: 200, Cursor: cursor})
})
for page, err := range pages {
	if err != nil {
		return err
	}
	for _, h := range page.Hosts {
		agents = append(agents, h.AgentID)
	}
}
started, err := client.BulkExec(ctx, project, &platypus.BulkExecRequest{AgentIDs: agents, Command: "uptime", Async: new(true)})
if err != nil {
	return err
}
id := started.BulkTaskView.ID
if _, err := client.WaitForTask(ctx, project, id); err != nil {
	return err
}
rows := platypus.Pages(func(cursor string) (*platypus.BulkTaskHostsResponse, error) {
	return client.BulkTaskHosts(ctx, project, id, &platypus.BulkTaskHostsQuery{Cursor: cursor})
})
for page, err := range rows {
	if err != nil {
		return err
	}
	for _, r := range page.Hosts {
		if r.State != "succeeded" {
			fmt.Println(r.Hostname, r.State, r.ExitCode, r.Error, r.Output)
		}
	}
}
// after
task, err := client.Exec(ctx, platypus.Filter{Tags: []string{"role=web"}}, "uptime")
if err != nil {
	return err
}
for r, err := range task.Results(ctx) {
	if err != nil {
		return err
	}
	if !r.OK {
		fmt.Println(r.Host, r.State, r.ExitCode, r.Error, r.Stderr)
	}
}
```

```python
# before
hosts = [h for page in client.pages(client.list_hosts, project, tag=["role=web"], limit=200) for h in page.hosts or []]
request = BulkExecRequest(agent_ids=[h.agent_id or "" for h in hosts], command="uptime", async_=True)
task = client.wait_for_task(project, client.bulk_exec(project, request))
for page in client.pages(client.bulk_task_hosts, project, task.id or ""):
    for r in page.hosts or []:
        if r.state != "succeeded":
            print(r.hostname, r.state, r.exit_code, r.error, r.output)
# after
for r in client.exec("uptime", tags=["role=web"]).results():
    if not r.ok:
        print(r.host, r.state, r.exit_code, r.error, r.stderr)
```

**4. Copy a file to `web-1`**

```go
// before; it replaces the file without asking, and starts again when the connection breaks
host, err := findHost(ctx, client, project, "web-1")
if err != nil {
	return err
}
f, err := os.Open("nginx.conf")
if err != nil {
	return err
}
defer f.Close()
_, err = client.FSUpload(ctx, project, host.AgentID, "/etc/nginx/nginx.conf", nil, f)
return err
// after
host, err := client.Host(ctx, "web-1")
if err != nil {
	return err
}
return host.Upload(ctx, "nginx.conf", "/etc/nginx/nginx.conf", platypus.Replace())
```

```python
# before: not possible. The generated fs_upload takes only text and refuses bytes.
# after
client.host("web-1").upload("nginx.conf", "/etc/nginx/nginx.conf", replace=True)
```

**5. Print the critical alerts and acknowledge them**

```go
// before
pages := platypus.Pages(func(cursor string) (*platypus.AlertsPage, error) {
	return client.ListAlerts(ctx, project, &platypus.ListAlertsQuery{State: "open", Severity: "critical", Cursor: cursor})
})
for page, err := range pages {
	if err != nil {
		return err
	}
	for _, a := range page.Alerts {
		fmt.Println(a.Hostname, a.Title)
		if _, err := client.AcknowledgeAlerts(ctx, project, &platypus.AlertAcknowledgeRequest{IDs: []string{a.ID}}); err != nil {
			return err
		}
	}
}
// after
for alert, err := range client.Alerts(ctx, platypus.AlertFilter{State: "open", Severity: "critical"}) {
	if err != nil {
		return err
	}
	fmt.Println(alert.Host, alert.Title)
	if err := client.Acknowledge(ctx, alert); err != nil {
		return err
	}
}
```

```python
# before
for page in client.pages(client.list_alerts, project, state="open", severity="critical"):
    for a in page.alerts or []:
        print(a.hostname, a.title)
        client.acknowledge_alerts(project, AlertAcknowledgeRequest(ids=[a.id or ""]))
# after
for alert in client.alerts(state="open", severity="critical"):
    print(alert.host, alert.title)
    client.acknowledge(alert)
```

## The generated part

Go: a package of its own, `sdk/go/v2/api`, reached by `client.API()`. Python: `client.api`. TypeScript: `client.api`.
Token, retries and errors are the same. The README has one sentence and one example of it:

```python
client.api.list_host_containers(client.project_id, host.id)
```

**33 of the 312 operations are not generated, 279 remain:**

| | Operations |
|---|---|
| Only for the pages of the web UI: 29 | |
| Signed in with a browser, 7 | `auth_info`, `change_password`, `list_auth_sessions`, `revoke_auth_session`, `issue_ws_ticket`, `issue_cli_code`, `get_mcp_setup` |
| Figures and filters of a page, 11 | `host_filters`, `host_places`, `host_summary`, `count_pending_hosts`, `alerts_summary`, `security_findings_summary`, `upgrade_summary`, `session_stats`, `link_traffic`, `lookup_ip`, `marketplace_status` |
| Previews in a dialog, 5 | `fs_preview_token`, `preview_alert_rule`, `preview_backup_check`, `get_host_report_contents`, `recording_download_url` |
| Saved choices of a dialog, 6 | `list_`, `create_`, `seed_`, `get_`, `update_` and `delete_enrollment_preset(s)` |
| WebSockets, which a generated method cannot carry: 2 | `open_terminal`, `connect_tunnel` |
| Older ways of a call that exists: 2 | `dispatch` (`bulk_exec`), `list_hosts_by_tag` (`list_hosts`) |

This is only a tenth, so it does not make the library small. The 21 calls do. It is still worth it: a page can
then change without breaking a promise. The 29 get a mark in the API description, `x-web-ui`, which the generators read.

**The mark has to come before v2.0.0.** The API guide promised then that nothing in the description is removed or renamed
within 2.x. Since v2.4.0 a minor version may remove what the changelog names.

## What stays stable

- **The 21 calls and their types**: nothing is removed, renamed or changed in meaning within 2.x.
- **The generated part follows the API**: the operations keep their names as the API promises. The names of its types may
  change in a minor version. In Go this is unusual within a major version, so the package says it in its first lines.
- **The 29**: no promise.

## Python

**Done.** Different from Go: a name that no host has is `errors.NotFound`, the same class as for a code of the server, so that one
`except` is enough; a file that is there already is Python's own `FileExistsError`; `client.api` leaves out the same 33 operations.

Before it was done: nothing is on PyPI, so everything can still change. As it is now it should not be published: `Client` *is* the
generated class, so taking its methods away later would break every script, and it cannot upload a file that is not
text. The smallest thing to do first is `client.api` in place of the inherited methods. But a first version
without the short calls would teach the long way.

**Recommended: publish it with v2.1.0**, together with Go. Publishing waits for GitHub Actions anyway. Before v2.0.0, three
places that name 2.0.0 for PyPI have to change: the client's README, the changelog and the release checklist.

## Cost

| Step | Size | When |
|---|---|---|
| The mark on 29 operations, a sentence in the API guide, the three places for PyPI | S | before v2.0.0 |
| Go: generated part into `api`, the calls with tests, against a real server too | L | after |
| E, as decided: downloads that go on, used by `Download`. **Done** | M | after |
| Python: the calls, bytes for uploads. **Done** | M | after Go |
| TypeScript, with step L. **Done** | M | last |

The CLI loses about as much as Go gains: names, pages, tasks and copies would be written there otherwise. The cases in
`sdk/calls.json` have the behaviour of the 21 calls, and those in `sdk/terminals.json` that of a terminal, so the three languages cannot drift apart.

## Questions

1. **Are these the right 21 calls?** Recommended: yes, and tags later if someone asks. Example: a script that sets the
   tag `role=web` on new hosts would need the long way, `client.API().SetHostTag(…)`.
2. **May the 29 operations of the web UI lose the promise, before v2.0.0?** Recommended: yes. Example: the map of the
   hosts asks `host_places`. With the promise, that route stays until 3.0 even if the map goes.
3. **Python on PyPI with v2.1.0 in place of v2.0.0?** Recommended: yes. Example: a script written for 2.0.0 with
   `client.list_hosts(project, …)` would break as soon as the short calls take its place.
