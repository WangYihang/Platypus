# Use a webhook

A webhook sends what happens to a program of yours: a host comes online, a new
host waits for approval, an alert opens. This page sets one up, and has a
complete program for two jobs:

- [Send a host to another system](#send-a-host-to-another-system) when it comes
  online.
- [Collect more from a host](#collect-more-after-an-alert) when an alert opens.

## Set it up

You need to be an admin of the project.

1. Open **Alerts → Channels** and select **Add channel**.
2. As kind choose **Webhook (JSON)**. Enter a name, the URL of your program and a
   signing key, such as the output of `openssl rand -hex 32`. With the key your
   program can check that a message is from your server.
3. Choose what to send. *Tell when a host goes online or offline* and the events
   under *Tell also when* need no rule. For alerts, choose the channel in the
   [rules](alerts.md#channels) afterwards.
4. Without *Include details of the host* a message has only the id, the name and
   the URL of a host. Switch it on to also send its [details](#details-of-a-host).
5. *Example of a message* shows what your program will get with these switches.
6. Select **Add channel**, then **Send test** in the list. Your program gets a
   message with `"event": "test"` and has to answer with 2xx.

The URL is `https://` and public, through a web server in front of the program.
For a program in your own network the operator of the server allows its address,
here for one on the same machine; then `http://127.0.0.1:8099/` works too:

```sh
platypus-server --allow-internal-address 127.0.0.1 …
```

## The program

It checks the signature, skips what it had already, answers, and then does its
work. It needs Python 3.9 or newer and nothing else. Save it as
`platypus-hook.py`:

```python
import hashlib, hmac, json, os, queue, threading, time
import urllib.error, urllib.parse, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

KEY = os.environ["HOOK_KEY"].encode()
INVENTORY = os.environ.get("INVENTORY_URL")  # the other system
SERVER = os.environ.get("PLATYPUS_URL")
TOKEN = os.environ.get("PLATYPUS_TOKEN")
LISTEN = os.environ.get("HOOK_LISTEN", "127.0.0.1"), 8099

# What to collect when an alert of this kind opens.
COLLECT = {
    "ssh_key_added": ["autostart", "containers"],
    "login_after_failures": ["ssh-audit"],
}

seen = {}  # delivery ids, and when they came
todo = queue.Queue(maxsize=1000)


def signed(headers, body):
    timestamp = headers.get("X-Platypus-Timestamp", "")
    if not timestamp.isdecimal() or abs(time.time() - int(timestamp)) > 300:
        return False
    expected = "sha256=" + hmac.new(KEY, timestamp.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected.encode(), headers.get("X-Platypus-Signature", "").encode())


class Hook(BaseHTTPRequestHandler):
    timeout = 10

    def do_POST(self):
        length = int(self.headers.get("Content-Length", 0))
        body = self.rfile.read(length) if 0 < length < 1_000_000 else b""
        if not signed(self.headers, body):
            return self.answer(401)
        try:
            todo.put_nowait(json.loads(body))
        except queue.Full:
            return self.answer(503)  # the server tries again later
        self.answer(204)  # at once: the work comes after the answer

    def answer(self, status):
        self.send_response(status)
        self.end_headers()


def handle(message):
    if message["event"] == "test":
        print("the test arrived", flush=True)
        return
    now = time.time()
    for old in [i for i, at in seen.items() if now - at > 2 * 86400]:
        del seen[old]
    if message["delivery_id"] in seen:
        return
    seen[message["delivery_id"]] = now
    for host in message.get("hosts", []):
        if INVENTORY and host["event"] == "online":
            register(host)
    for alert in message.get("alerts", []):
        if TOKEN and alert["event"] == "opened":
            for kind in COLLECT.get(alert["kind"], []):
                collect((alert.get("project") or message["project"])["id"], alert["host"], kind)


def register(host):
    # Under the id of the host, so that a second time changes nothing.
    url = f"{INVENTORY}/{urllib.parse.quote(host['id'], safe='')}"
    body = json.dumps({"name": host["name"], **host.get("details", {})}).encode()
    request = urllib.request.Request(url, body, {"Content-Type": "application/json"}, method="PUT")
    try:
        with urllib.request.urlopen(request, timeout=30) as r:
            print(host["name"], "registered", r.status, flush=True)
    except OSError as e:
        print(host["name"], "not registered:", e, flush=True)


def collect(project, host, kind):
    ids = [urllib.parse.quote(i, safe="") for i in (project, host["id"])]
    url = f"{SERVER}/api/v1/projects/{ids[0]}/hosts/{ids[1]}/{kind}/refresh"
    request = urllib.request.Request(url, method="POST", headers={"Authorization": f"Bearer {TOKEN}"})
    for _ in range(3):
        try:
            with urllib.request.urlopen(request, timeout=150) as r:
                print(host["name"], kind, json.load(r), flush=True)
                return
        except urllib.error.HTTPError as e:
            print(host["name"], kind, e.code, e.read().decode(errors="replace"), flush=True)
            if e.code != 429:  # only "too many calls" is worth another try
                return
            time.sleep(int(e.headers.get("Retry-After", 1)))
        except OSError as e:
            print(host["name"], kind, e, flush=True)
            return


def work():
    while True:
        try:
            handle(todo.get())
        except Exception as e:  # a message we do not understand must not end the thread
            print("skipped a message:", repr(e), flush=True)


threading.Thread(target=work, daemon=True).start()
ThreadingHTTPServer(LISTEN, Hook).serve_forever()
```

## Send a host to another system

The program sends each host that comes online to the other system, as
`PUT <INVENTORY_URL>/<id of the host>` with the name and the details as JSON.
Change `register` to what your system expects.

1. Start the program, with the address of your system:

   ```sh
   export HOOK_KEY=$(openssl rand -hex 32); echo "$HOOK_KEY"      # the signing key
   export INVENTORY_URL=https://inventory.example.com/api/hosts
   python3 platypus-hook.py
   ```

2. [Add the channel](#set-it-up) with the URL of the program, that signing key,
   *Tell when a host goes online or offline* and *Include details of the host*.
3. [Add a host](install.md#add-the-first-host) and approve it. Within half a minute the program
   prints:

   ```text
   web-fra-01 registered 200
   ```

and your system got:

```json
{
  "name": "web-fra-01",
  "os": "linux",
  "platform": "debian",
  "platform_version": "13.2",
  "arch": "amd64",
  "kernel_version": "6.12.57+deb13-amd64",
  "cpu_model": "AMD EPYC 9354P 32-Core Processor",
  "num_cpu": 4,
  "mem_total_bytes": 8326279168,
  "primary_ip": "10.0.5.21",
  "public_ip": "203.0.113.21",
  "public_ipv4": "203.0.113.21",
  "primary_mac": "02:42:0a:00:05:15",
  "tags": [
    {
      "key": "env",
      "value": "prod"
    },
    {
      "key": "web"
    }
  ],
  "build_version": "2.0.0",
  "first_seen_at": "2026-12-22T05:10:09Z",
  "last_seen_at": "2026-12-22T05:12:06Z"
}
```

A host that was online before you added the channel is sent when it comes online
the next time. For those that are online already, ask the [API](api.md) once.

## Collect more after an alert

Platypus itself never changes a host because of an alert: whoever fails ten
logins and then gets in can cause one, on purpose. Your own program can act on
alerts, with your own rules.

When an account accepts a new SSH key, this one has the server collect autostart
and containers of the host at once and not at the next daily turn; after a
suspicious login, the SSH keys. (Autostart, containers and command history are
collected after such a login [without any program](alerts.md#collected-sooner).)

### A user and a token

A token works in **all** projects of its user. So:

1. Make a user for the program, for example `hook`, and add it to the one
   project, as operator. Viewers may not collect.
2. Sign in as that user and create a token under **Account → Tokens** with the
   single permission `inventory:refresh`. It cannot read what was collected,
   run commands or change anything.

The token ends after 90 days unless you choose otherwise. What it does is in
the activity log under the user `hook`.

### Start it

```sh
export PLATYPUS_URL=https://platypus.example.com
export HOOK_KEY=$(openssl rand -hex 32); echo "$HOOK_KEY"      # for the channel, below
printf 'Token: '; read -rs PLATYPUS_TOKEN; echo; export PLATYPUS_TOKEN
python3 platypus-hook.py
```

A server with its own certificate authority also needs
`export SSL_CERT_FILE=/path/to/ca.pem`. For real use, run it as a service
under a user of its own, and keep the key and the token in a file that only
this user can read.

[Add the channel](#set-it-up) with the URL of the program and as signing key what
`echo` printed. Then choose the channel in the rules *New SSH key* and *Login
after failed attempts*. *Send test* must succeed: the program answers 204. With
the wrong key it answers 401, and the channel shows that.

### What you see

A new key is noticed when the SSH keys are collected next, every hour or with
*Collect now*. For host `web-1` the program then prints, besides a line for each
request it gets (shortened here):

```text
web-1 autostart {'host_id': '0895…', 'collected': True, 'incomplete': False, 'entries': 424, 'findings': {'critical': 0, 'high': 1, …}, …}
web-1 containers {'host_id': '0895…', 'collected': True, 'incomplete': False, 'containers': 0, 'images': 0, …}
```

## The messages

A webhook sends each message as a `POST`:

```json
{
  "version": 1,
  "event": "alerts",
  "delivery_id": "0197...",
  "sent_at": "2026-12-22T05:12:09Z",
  "text": "1 new alert in Production",
  "project": { "id": "...", "name": "Production" },
  "url": "https://platypus.example.com/projects/production/alerts/list",
  "total": 1,
  "opened": 1,
  "resolved": 0,
  "alerts": [
    {
      "id": "...",
      "event": "opened",
      "rule": "Login after failed attempts",
      "kind": "login_after_failures",
      "severity": "critical",
      "title": "root logged in from 203.0.113.200 after 37 failed logins",
      "host": { "id": "...", "name": "web-fra-01" },
      "count": 1,
      "opened_at": "2026-12-22T05:12:01Z",
      "last_seen_at": "2026-12-22T05:12:01Z",
      "url": "https://platypus.example.com/projects/production/alerts/list?host_id=..."
    }
  ]
}
```

The `event` of an alert is `opened`, `resolved`, or `taken` or `released` when somebody
[takes it or gives it back](alerts.md#who-works-on-an-alert). The message counts those two as `taken` and `released`, if there
are any. `taken_by` is the name of whoever has the alert. An alert may also have `detail`, and `resolved_at` and `resolved_reason`
when it is over. A test has `"event": "test"` and no alerts. `total` can be
larger than the list. A [channel for all projects](alerts.md#for-all-projects) has no `project` at the top: each alert, host and
event has its own. The links use `--web-url`. An alert about a
[script](scripts.md) (`script_failed`) is about no single host: `id` and `name` of its `host` are empty.

### Hosts

A message about hosts has `hosts_online`, `hosts_offline` and `hosts`, next
to alerts if there are any. Without alerts its `event` is `hosts`:

```json
{
  "version": 1,
  "event": "hosts",
  "delivery_id": "0197a1c3-0d2f-7a10-8f21-6c5d4e3b2a19",
  "sent_at": "2026-12-22T05:12:09Z",
  "text": "1 host came online in Production",
  "project": {
    "id": "0197a1b0-7e61-7f0a-b2c3-d4e5f6071829",
    "name": "Production"
  },
  "url": "https://platypus.example.com/projects/production/hosts",
  "total": 0,
  "opened": 0,
  "resolved": 0,
  "alerts": [],
  "hosts_online": 1,
  "hosts": [
    {
      "event": "online",
      "id": "0197a1c2-5b1e-7c44-9d0e-3f6a2b8c9d10",
      "name": "web-fra-01",
      "since": "2026-12-22T05:12:06Z",
      "url": "https://platypus.example.com/projects/production/hosts/0197a1c2-5b1e-7c44-9d0e-3f6a2b8c9d10",
      "details": {
        "os": "linux",
        "platform": "debian",
        "platform_version": "13.2",
        "arch": "amd64",
        "kernel_version": "6.12.57+deb13-amd64",
        "cpu_model": "AMD EPYC 9354P 32-Core Processor",
        "num_cpu": 4,
        "mem_total_bytes": 8326279168,
        "primary_ip": "10.0.5.21",
        "public_ip": "203.0.113.21",
        "public_ipv4": "203.0.113.21",
        "primary_mac": "02:42:0a:00:05:15",
        "tags": [
          {
            "key": "env",
            "value": "prod"
          },
          {
            "key": "web"
          }
        ],
        "build_version": "2.0.0",
        "first_seen_at": "2026-12-22T05:10:09Z",
        "last_seen_at": "2026-12-22T05:12:06Z",
        "offline_from": "2026-12-22T05:06:06Z",
        "restarted_at": "2026-12-22T05:11:26Z",
        "usage": {
          "at": "2026-12-22T05:12:06Z",
          "cpu_percent": 8.2,
          "load1": 0.4,
          "memory_percent": 31.5,
          "file_systems_percent": {
            "/": 41,
            "/var": 96
          }
        },
        "failed_services": [
          {
            "name": "nginx.service",
            "seen_at": "2026-12-22T05:12:06Z"
          }
        ],
        "open_alerts": [
          {
            "severity": "high",
            "count": 1,
            "taken": true
          }
        ],
        "changes": [
          {
            "field": "kernel_version",
            "before": "6.12.48+deb13-amd64",
            "now": "6.12.57+deb13-amd64"
          }
        ],
        "done_before": [
          {
            "at": "2026-12-22T05:03:06Z",
            "kind": "task",
            "task": "package_install"
          }
        ],
        "security_updates": 3
      }
    }
  ]
}
```

`since` is the last contact of a host that is offline. `changed_at` is there
when the host's state is another one by the time the message is sent.

### Details of a host

`details` is there only when *Include details of the host* is on in the channel:
in each entry of `hosts`, and in `host` of `host.pending` and `host.approved`.
The names and values are those of the host in the [API](api.md).

| Field | |
|---|---|
| `os`, `platform`, `platform_version`, `arch`, `kernel_version` | The system |
| `cpu_model`, `num_cpu`, `mem_total_bytes` | Processor and memory |
| `primary_ip`, `primary_mac` | The address in its own network |
| `public_ip`, `public_ipv4`, `public_ipv6` | The [public address](hosts.md#the-public-address) |
| `tags` | A list of `key` and `value`, without `value` for a tag that has none |
| `build_version` | The version of the agent |
| `first_seen_at`, `last_seen_at` | First and last contact |

- **What is not known is left out**, so check before you use a field. A new host
  reports its system, hardware and own address when it enrolls. Its public address
  comes when it connects, so `host.pending` does not have it. It has tags once
  somebody sets them.
- They are what the server knows when it sends the message. A change later sends
  nothing. A host that was deleted meanwhile has no `details`.
When the message is about one or two hosts that went online or offline, it also has these, as far as they are known. The message
waits two seconds for them at most:

| Field | |
|---|---|
| `offline_from`, `restarted_at` | Of a host that is back: the last contact before, and when it booted if that was since |
| `usage` | `at`, `cpu_percent`, `load1`, `memory_percent`, `swap_percent`, and `file_systems_percent` by path. For a host that is offline the last it sent |
| `oom_kills` | Processes that were ended for lack of memory, in the hour before or since the return |
| `failed_services` | `name`, `seen_at`, and `restarting` for one that starts again and again |
| `open_alerts` | `count` for each `severity`, and `taken` when somebody works on one; `taken_by` needs *Include names of people* |
| `changes` | `field`, `before` and `now` for what differs from before it went |
| `done_before` | What was done through Platypus in the 30 minutes before, three at most: `at`, `kind` (`terminal`, `desktop`, `task`, `stop`, `upgrade`), `task`, `automatic`; `user` and `script` need *Include names of people* |
| `containers` | `running`, and `read_at` |
| `security_updates` | Those that are not installed |
| `note` | The note of the host; needs *Include the note of the host* |

- They never have commands, output, environment values or secrets.

### Other events

[Other events](alerts.md#other-events) are in `events`, next to alerts and hosts if
there are any. Without those the `event` of the message is `events`, so read
the lists rather than this field:

```json
"events": [
  {
    "id": "0197...",
    "event": "bulk_task.ended",
    "at": "2026-12-22T05:11:02Z",
    "url": "https://platypus.example.com/projects/production/activity/tasks/...",
    "actor": { "type": "user", "id": "...", "name": "alice" },
    "task": { "id": "...", "kind": "exec", "result": "partial", "hosts": { "succeeded": 3, "failed": 1 } }
  }
]
```

| Field | In |
|---|---|
| `actor` | All. `type` is `user` (also with an access token), `agent` or `system`; `name` can be absent |
| `host` (`id`, `name`, [`details`](#details-of-a-host)) | `host.*`, `terminal.opened`, `plugin.*`. Absent if the host was deleted meanwhile |
| `conflict` | `host.pending`, `true` when the host looks like one that exists |
| `automatic` | `host.approved`, `true` when its token approved it |
| `task` | `bulk_task.ended`. `result` is `succeeded` (all hosts), `partial`, `failed` (none) or `cancelled`; `hosts` counts them by state |
| `plugin` (`id`, `version`, `from_version`) | `plugin.*` |
| `token` (`id`, `type`) | `enrollment_token.created`. `type` is `enrollment_token`, `install_command` or `join_key` |
| `inspection` (`id`, `run_id`, `name`, `result`, `hosts`, `hosts_failed`, `newly_failed`, `fixed`) | `inspection.ended`. `result` is `finished`, or `failed` when the run was given up before the last host. `newly_failed` and `fixed` count checks on hosts against the run before |
| `disk` (`path`, `level`, `free_bytes`, `total_bytes`) | `server.disk_low`. `path` is a directory of the server, `level` is `low` or `critical`. The event has no `project` |
| `account` | `account.*`. What happened to a user of the server, [below](#accounts-and-rights). The event has no `project` |

### Accounts and rights

Only a [channel of the server](alerts.md#accounts-and-rights) is told of these. `actor` is who did it, and `account` has what it is about:

```json
{
  "id": "0197...",
  "event": "account.wide_token",
  "at": "2026-12-22T06:30:02Z",
  "url": "https://platypus.example.com/admin/activity?entry=4182",
  "actor": { "type": "user", "id": "...", "name": "alice" },
  "account": { "activity_id": 4182, "user": "alice", "token_name": "deploy", "token_ends": "2027-03-29", "can": ["run_commands"] }
}
```

| Field | In |
|---|---|
| `activity_id` | All but `account.messages_off`. The entry in the activity log, also in `GET /api/v1/activities?id=…` |
| `user` | All but a role that changed, `required_of` and `account.messages_off`. Of an email address only the start |
| `role`, `users`, `count` | `account.new_admin`. The role, if it is not `admin`. If the role changed, up to ten users who have it, and how many there are |
| `removed`, `password_alone` | `account.protection_removed`. One or more of `second_factor`, `passkeys`, `password` (an administrator got a new one) and `second_factor_requirement`; `true` when only the password is left |
| `required_of` | `account.protection_removed` with `second_factor_requirement`, which names no `user`. Who must still have a second factor: `administrators` or `nobody` |
| `token_name`, `token_ends`, `can`, `in_projects`, `changed`, `new_secret` | `account.wide_token`. `can` has one or more of `manage_server`, `run_commands`, `change_hosts` and `read_secrets`; `in_projects` has the number of projects for each of them that is not in all projects, as in `{"run_commands": 3}`; `changed` is `true` for a token that was there before, and `new_secret` too if only its secret is new |
| `method`, `days` | `account.new_network`. How the user signed in, and for how many days the network was not seen |
| `network` (`country`, `province`, `provider`, `address`) | `account.new_network`, `account.failed_sign_ins`. What the server knows; `address` only with *Include IP addresses* |
| `failures`, `right_password`, `no_code`, `last_today` | `account.failed_sign_ins`. How many in a row; `true` when the password was right and the codes were wrong; `true` as well when no code was entered; `true` when no more are sent on this day |
| `channel`, `change`, `removed` | `account.messages_off`. The name of the channel; `deleted`, `turned_off`, `events_removed` or `address_changed`; the events that it no longer tells |

`account.messages_off` is the last message to an address, when a channel [stops telling](alerts.md#accounts-and-rights) of accounts and rights there. It cannot be turned
off, and the events that were still waiting come with it. It has no `activity_id`.

### Weekly summary

A [weekly summary](alerts.md#weekly-summary) is a message of its own with the `event` `weekly_summary`. What it says is in
`weekly_summary`:

| Field | What it has |
|---|---|
| `from`, `to`, `time_zone` | The week it is about, and the time zone of the channel |
| `hosts` | The number of hosts of the project |
| `disks_nearly_full`, `disks_filling`, `security_updates`, `offline`, `without_data` | `count`, and in `first` up to three hosts with `id` and `name`, and with `disk`, `percent` and `full_on`, `updates` or `last_seen_at`. `full_on` is the date on which the disk will be full, such as `2026-12-31`; a disk that is nearly full may have none |
| `alerts` | `opened`, `active` (not resolved yet), `by_severity` and `most_frequent` (`name`, `kind` and `count` of a rule) |

*Example of a message* in the dialog of the channel shows a whole one.

### What to rely on

**Ignore fields and events you do not know: more can be added at any time.**
`version` is raised only when a field goes away or changes its meaning.

**A message can arrive twice**, for example when the answer to the first
attempt was lost. Remember the `delivery_id` (also in `X-Platypus-Delivery`)
of the messages you have handled, for a day at least, and skip one you know.
An event also keeps its own `id` in every attempt and for every channel.

Every request has `X-Platypus-Timestamp` (Unix seconds), and
`X-Platypus-Delivery` with the `delivery_id`, which stays the same when a
message is tried again. With a signing key it also has
`X-Platypus-Signature`: `sha256=` and the hex HMAC-SHA256 of the timestamp,
a dot and the raw body. To check it in Python:

```python
expected = "sha256=" + hmac.new(key, timestamp.encode() + b"." + body, "sha256").hexdigest()
ok = hmac.compare_digest(expected, signature) and abs(time.time() - int(timestamp)) < 300
```

## Before you do more

The same program can do whatever the [API](api.md) can. Keep in mind:

- **An attacker can cause alerts, and chooses some of the text in them**: user
  names, file names, keys. Never put such text into a command.
- Blocking users, stopping services or cutting off a host because of an alert
  gives an attacker a way to shut *you* out. Let a person decide that.
- Give the token only the permissions it needs.
- Calls that work on hosts are [limited](api.md#limits): 30 at once, then 10 a
  second.
- What the program has not done when it ends is lost, since it has answered
  already. When that matters, store the message before you answer.
