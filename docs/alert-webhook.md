# Act on alerts with a webhook

Platypus itself never changes a host because of an alert: whoever fails ten
logins and then gets in can cause one, on purpose. Your own program can act on
alerts, with your own rules. This page has a complete one. It

1. receives the message of a [JSON channel](alerts.md#kinds),
2. checks the signature, and skips what it had already,
3. has the server collect more from the host, with a token that can do only
   that.

When an account accepts a new SSH key, it collects autostart and containers at
once and not at the next daily turn; after a suspicious login, the SSH keys.
(Autostart, containers and command history are collected after such a login
[without any program](alerts.md#collected-sooner).)

It needs Python 3.9 or newer and nothing else. We ran it as shown, on one
machine with a server, an agent and a new key.

## The program

Save it as `platypus-hook.py`:

```python
import hashlib, hmac, json, os, queue, threading, time
import urllib.error, urllib.parse, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

SERVER = os.environ["PLATYPUS_URL"]
TOKEN = os.environ["PLATYPUS_TOKEN"]
KEY = os.environ["HOOK_KEY"].encode()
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
    for alert in message.get("alerts", []):
        if alert["event"] == "opened":
            for kind in COLLECT.get(alert["kind"], []):
                collect(message["project"]["id"], alert["host"], kind)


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

## A user and a token

A token works in **all** projects of its user. So:

1. Make a user for the program, for example `hook`, and add it to the one
   project, as operator. Viewers may not collect.
2. Sign in as that user and create a token under **Account → Tokens** with the
   single permission `inventory:refresh`. It cannot read what was collected,
   run commands or change anything.

The token ends after 90 days unless you choose otherwise. What it does is in
the activity log under the user `hook`.

## Start it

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

## Create the channel

As a project admin, under **Alerts → Channels**: kind **JSON**, the URL of the
program, and as signing key what `echo` printed. Then choose the channel in the
rules *New SSH key* and *Login after failed attempts*.

The URL is `https://` and public, through a web server in front of the program.
For a program in your own network the operator of the server allows its address,
here for one on the same machine; then `http://127.0.0.1:8099/` works too:

```sh
platypus-server --allow-internal-address 127.0.0.1 …
```

*Send test* on the channel must succeed: the program answers 204. With the
wrong key it answers 401, and the channel shows that.

## What you see

A new key is noticed when the SSH keys are collected next, every hour or with
*Collect now*. For host `web-1` the program then prints, besides a line for each
request it gets (shortened here):

```text
web-1 autostart {'host_id': '0895…', 'collected': True, 'incomplete': False, 'entries': 424, 'findings': {'critical': 0, 'high': 1, …}, …}
web-1 containers {'host_id': '0895…', 'collected': True, 'incomplete': False, 'containers': 0, 'images': 0, …}
```

## The messages

A JSON channel sends each message as a `POST`:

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

An alert may also have `detail`, and `resolved_at` and `resolved_reason`
when it is over. A test has `"event": "test"` and no alerts. `total` can be
larger than the list. The links use `--web-url`.

A message about hosts has `hosts_online`, `hosts_offline` and `hosts`, next
to alerts if there are any. Without alerts its `event` is `hosts`:

```json
"hosts_offline": 1,
"hosts": [
  {
    "event": "offline",
    "id": "...",
    "name": "web-fra-01",
    "since": "2026-12-22T05:11:02Z",
    "url": "https://platypus.example.com/projects/production/hosts/..."
  }
]
```

`since` is the last contact of a host that is offline. `changed_at` is there
when the host's state is another one by the time the message is sent.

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
| `host` (`id`, `name`) | `host.*`, `terminal.opened`, `plugin.*`. Absent if the host was deleted meanwhile |
| `conflict` | `host.pending`, `true` when the host looks like one that exists |
| `automatic` | `host.approved`, `true` when its token approved it |
| `task` | `bulk_task.ended`. `result` is `succeeded` (all hosts), `partial`, `failed` (none) or `cancelled`; `hosts` counts them by state |
| `plugin` (`id`, `version`, `from_version`) | `plugin.*` |
| `token` (`id`, `type`) | `enrollment_token.created`. `type` is `enrollment_token` or `install_command` |
| `inspection` (`id`, `run_id`, `name`, `result`, `hosts`, `hosts_failed`, `newly_failed`, `fixed`) | `inspection.ended`. `result` is `finished`, or `failed` when the run was given up before the last host. `newly_failed` and `fixed` count checks on hosts against the run before |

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
