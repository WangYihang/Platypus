# 使用 webhook

webhook 将事件发送给自行编写的程序，例如主机上线、新主机等待批准、出现告警。本页先说明设置方法，
再给出一个完整的程序，用于以下两种用途：

- 主机上线时，[把主机信息发到其他系统](#把主机信息发到其他系统)；
- 出现告警时，[多采集这台主机的数据](#出现告警后多采集数据)。

## 设置

你必须是项目的管理员。

1. 打开**告警 → 渠道**，点击**添加渠道**。
2. 种类选 **Webhook（JSON）**。填写名称、你的程序的 URL 和签名密钥，密钥可以用 `openssl rand -hex 32` 生成。
   程序用该密钥验证消息是否来自此服务端。
3. 选择要发送的内容。*主机上线或离线时通知*和*其他通知事件*下面的事件不需要规则。
   要接收告警，之后还要在[规则](alerts.md#渠道)中选择这个渠道。
4. 不打开*附带主机信息*时，消息中只有主机的 id、名称和 URL。打开后还会发送[主机信息](#主机信息)。
5. *消息示例*显示在当前选项下，程序将收到的消息。
6. 点击**添加渠道**，再在列表中点击**发送测试**。你的程序会收到 `"event": "test"` 的消息，必须返回 2xx。

URL 必须是 `https://` 开头的公网地址，因此需要在程序前面部署一个 Web 服务器。如果程序位于内部网络，需由服务端的运维人员允许其地址。
以下是程序与服务端在同一台机器上的示例，此时也可以使用 `http://127.0.0.1:8099/`：

```sh
platypus-server --allow-internal-address 127.0.0.1 …
```

## 程序

程序验证签名，跳过已处理过的消息，先返回响应，再处理消息。只需要 Python 3.9 或更新版本。请保存为 `platypus-hook.py`：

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

## 把主机信息发到其他系统

主机上线时，程序将其信息发送到另一个系统：`PUT <INVENTORY_URL>/<主机 id>`，内容是 JSON，包括主机名称和主机信息。
请根据目标系统的要求修改 `register`。

1. 设置目标系统的地址，并启动程序：

   ```sh
   export HOOK_KEY=$(openssl rand -hex 32); echo "$HOOK_KEY"      # the signing key
   export INVENTORY_URL=https://inventory.example.com/api/hosts
   python3 platypus-hook.py
   ```

2. [添加渠道](#设置)：填写程序的 URL 和这个签名密钥，打开*主机上线或离线时通知*和*附带主机信息*。
3. [添加一台主机](install.md#添加第一台主机)并批准它。半分钟之内，程序会打印：

   ```text
   web-fra-01 registered 200
   ```

你的系统会收到：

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

添加渠道之前已经在线的主机，下次上线时才会发送。如需立即获取其信息，请用 [API](api.md) 查询一次。

## 出现告警后多采集数据

Platypus 不会因告警而自动更改主机，因为告警可以被故意触发：先登录失败十次再成功登录，即可产生一条告警。
如需处理告警，可使用自行编写的程序和规则。

有账号开始接受新的 SSH 密钥时，该程序让服务端立即采集自启动项和容器，无需等待每天一次的采集；出现可疑登录后，则采集 SSH 密钥。
（这样的登录之后，自启动项、容器和命令历史[不需要任何程序](alerts.md#提前采集)就会采集。）

### 用户和令牌

令牌在其所属用户的**所有**项目中均有效，因此：

1. 为这个程序单独创建一个用户，例如 `hook`，只加入那一个项目，角色是 Operator。Viewer 不能采集数据。
2. 用这个用户登录，在**账号 → 令牌**中创建一个令牌，只给 `inventory:refresh` 这一个权限。
   该令牌不能读取采集到的内容，不能执行命令，也不能修改任何内容。

令牌默认 90 天后过期。使用该令牌的操作记入活动日志，用户为 `hook`。

### 启动

```sh
export PLATYPUS_URL=https://platypus.example.com
export HOOK_KEY=$(openssl rand -hex 32); echo "$HOOK_KEY"      # for the channel, below
printf 'Token: '; read -rs PLATYPUS_TOKEN; echo; export PLATYPUS_TOKEN
python3 platypus-hook.py
```

如果服务端使用自己的证书颁发机构，还需要 `export SSL_CERT_FILE=/path/to/ca.pem`。正式使用时，请把它作为系统服务运行，
使用单独的系统用户，并把签名密钥和令牌放在只有这个用户能读的文件中。

[添加渠道](#设置)：URL 填这个程序的地址，签名密钥填 `echo` 显示的内容。然后在*新的 SSH 密钥*和*多次失败后登录成功*这两条规则中选择这个渠道。
*发送测试*必须成功：程序返回 204。如果密钥不正确，程序返回 401，渠道会显示该错误。

### 运行结果

下一次采集 SSH 密钥时会发现新的密钥：每小时一次，或者点击*立即采集*。如果主机是 `web-1`，程序除了为每个收到的请求打印一行，
还会打印（这里有删减）：

```text
web-1 autostart {'host_id': '0895…', 'collected': True, 'incomplete': False, 'entries': 424, 'findings': {'critical': 0, 'high': 1, …}, …}
web-1 containers {'host_id': '0895…', 'collected': True, 'incomplete': False, 'containers': 0, 'images': 0, …}
```

## 消息的格式

webhook 用 `POST` 发送每条消息：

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

告警的 `event` 是 `opened`、`resolved`，或者[有人开始处理或放弃处理](alerts.md#谁在处理告警)时的 `taken`、`released`。
存在后两种告警时，消息中的 `taken` 和 `released` 为各自的数量。`taken_by` 是处理人的用户名。告警中还可能有 `detail`；已经结束的告警还有 `resolved_at` 和 `resolved_reason`。测试消息中是
`"event": "test"`，没有告警。`total` 可能大于列表中的条数。
[用于所有项目的渠道](alerts.md#用于所有项目的渠道)没有顶层的 `project`，每条告警、每台主机和每个事件各有自己的 `project`。链接使用 `--web-url`。
关于[脚本](scripts.md)的告警（`script_failed`）不属于任何主机，其 `host` 中的 `id` 和 `name` 为空。

### 主机

主机上线和离线的消息带有 `hosts_online`、`hosts_offline` 和 `hosts`。如果同时有告警，也在同一条消息中；
没有告警时，`event` 是 `hosts`：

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

`since` 是离线主机最后一次联系服务端的时间。如果发送时主机的状态已经变了，还会有 `changed_at`。

### 主机信息

只有渠道打开了*附带主机信息*，才有 `details`：它在 `hosts` 的每一项中，以及 `host.pending` 和 `host.approved` 的 `host` 中。
字段名和值与 [API](api.md) 中的主机相同。

| 字段 | |
|---|---|
| `os`、`platform`、`platform_version`、`arch`、`kernel_version` | 系统 |
| `cpu_model`、`num_cpu`、`mem_total_bytes` | 处理器和内存 |
| `primary_ip`、`primary_mac` | 主机在所在网络中的地址 |
| `public_ip`、`public_ipv4`、`public_ipv6` | [公网地址](hosts.md#公网地址) |
| `tags` | 标签列表，每个有 `key` 和 `value`；没有值的标签没有 `value` |
| `build_version` | agent 的版本 |
| `first_seen_at`、`last_seen_at` | 首次和最后一次联系服务端的时间 |

- **未知的字段不会出现**，使用前请先检查。新主机注册时会报告系统、硬件和自身地址；公网地址在主机连接后才可获知，
  因此 `host.pending` 中没有该字段。设置标签后才有标签字段。
- 内容为发送消息时服务端已有的信息，之后的变化不会另行通知。如果主机在此期间被删除，则没有 `details`。

消息只涉及一两台上线或离线的主机时，还包含以下字段。未知的字段不会出现，消息最多为此等待两秒：

| 字段 | |
|---|---|
| `offline_from`、`restarted_at` | 恢复在线的主机：之前最后一次联系的时间；如果之后重新启动过，还有开机时间 |
| `usage` | `at`、`cpu_percent`、`load1`、`memory_percent`、`swap_percent`，以及按路径列出的 `file_systems_percent`。离线的主机是最后一次上报的数值 |
| `oom_kills` | 因内存不足被终止的进程数，统计离线前一小时内或恢复在线之后 |
| `failed_services` | `name`、`seen_at`；反复重启的服务还有 `restarting` |
| `open_alerts` | 每个 `severity` 的数量 `count`；告警正在处理时有 `taken`；`taken_by` 需要打开*附带人员姓名* |
| `changes` | 与离线前不同的内容：`field`、`before` 和 `now` |
| `done_before` | 离线前 30 分钟内通过 Platypus 进行的操作，最多三项：`at`、`kind`（`terminal`、`desktop`、`task`、`stop`、`upgrade`）、`task`、`automatic`；`user` 和 `script` 需要打开*附带人员姓名* |
| `containers` | `running` 和 `read_at` |
| `security_updates` | 未安装的安全更新数量 |
| `note` | 主机备注，需要打开*附带主机备注* |

- 这些字段不包含命令、输出、环境变量的值和机密信息。

### 其他事件

[其他事件](alerts.md#其他事件)在 `events` 中，同一条消息中也可能有告警和主机。只有其他事件时，消息的 `event` 是 `events`。
因此，判断消息内容时请检查各个列表，不要仅依据 `event`：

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

| 字段 | 出现在 |
|---|---|
| `actor` | 所有事件。`type` 是 `user`（使用访问令牌时也是）、`agent` 或 `system`；可能没有 `name` |
| `host`（`id`、`name`、[`details`](#主机信息)） | `host.*`、`terminal.opened`、`plugin.*`。如果主机在此期间被删除，就没有这个字段 |
| `conflict` | `host.pending`，值为 `true` 表示该主机可能与某台已有主机相同 |
| `automatic` | `host.approved`，值为 `true` 表示由令牌自动批准 |
| `task` | `bulk_task.ended`。`result` 是 `succeeded`（全部主机成功）、`partial`（部分成功）、`failed`（全部失败）或 `cancelled`；`hosts` 是各种状态的主机数 |
| `plugin`（`id`、`version`、`from_version`） | `plugin.*` |
| `token`（`id`、`type`） | `enrollment_token.created`。`type` 是 `enrollment_token`、`install_command` 或 `join_key` |
| `inspection`（`id`、`run_id`、`name`、`result`、`hosts`、`hosts_failed`、`newly_failed`、`fixed`） | `inspection.ended`。`result` 是 `finished`；如果在最后一台主机完成之前中止，则为 `failed`。`newly_failed` 和 `fixed` 是与上一次运行相比，新失败和已修复的检查数，按每台主机的每个检查项计数 |
| `disk`（`path`、`level`、`free_bytes`、`total_bytes`） | `server.disk_low`。`path` 是服务端的一个目录，`level` 是 `low` 或 `critical`。这个事件没有 `project` |
| `account` | `account.*`，服务端用户的变更，见[下文](#账号和权限)。这个事件没有 `project` |

### 账号和权限

只有[服务端渠道](alerts.md#账号和权限)会收到这些事件。`actor` 是执行操作的人，`account` 是事件的内容：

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

| 字段 | 出现在 |
|---|---|
| `activity_id` | 除 `account.messages_off` 以外的所有事件。活动日志中的记录，也可以用 `GET /api/v1/activities?id=…` 查询 |
| `user` | 除角色变更、`required_of` 和 `account.messages_off` 以外的所有事件。用户名是邮箱地址时，只有开头部分 |
| `role`、`users`、`count` | `account.new_admin`。`role` 是 `admin` 以外的角色。如果变更的是角色本身，`users` 是使用该角色的用户，最多十个，`count` 是用户总数 |
| `removed`、`password_alone` | `account.protection_removed`。`removed` 包含 `second_factor`、`passkeys`、`password`（管理员的密码被更改）和 `second_factor_requirement` 中的一项或多项；`password_alone` 为 `true` 表示仅剩密码保护 |
| `required_of` | 包含 `second_factor_requirement` 的 `account.protection_removed`，此时没有 `user`。仍需使用第二步验证的用户：`administrators` 或 `nobody` |
| `token_name`、`token_ends`、`can`、`in_projects`、`changed`、`new_secret` | `account.wide_token`。`can` 包含 `manage_server`、`run_commands`、`change_hosts` 和 `read_secrets` 中的一项或多项；`in_projects` 包含其中未覆盖所有项目的各项所涉及的项目数量，例如 `{"run_commands": 3}`；`changed` 为 `true` 表示令牌原已存在；如果只更换了密钥，`new_secret` 也为 `true` |
| `method`、`days` | `account.new_network`。登录方式，以及此前多少天内未出现过该网络 |
| `network`（`country`、`province`、`provider`、`address`） | `account.new_network`、`account.failed_sign_ins`。只包含服务端能够识别的内容；`address` 仅在开启*附带 IP 地址*后提供 |
| `failures`、`right_password`、`no_code`、`last_today` | `account.failed_sign_ins`。`failures` 是连续失败的次数；`right_password` 为 `true` 表示密码正确、验证码错误；`no_code` 同时为 `true` 表示没有输入验证码；`last_today` 为 `true` 表示当天不再发送 |
| `channel`、`change`、`removed` | `account.messages_off`。渠道的名称；`deleted`、`turned_off`、`events_removed` 或 `address_changed`；不再通知的事件 |

`account.messages_off` 是渠道[不再通知](alerts.md#账号和权限)账号和权限变更时，向原地址发送的最后一条消息。它不能关闭，尚未发出的事件会一并发送，没有 `activity_id`。

### 每周摘要

[每周摘要](alerts.md#每周摘要)是一条单独的消息，它的 `event` 是 `weekly_summary`，内容在 `weekly_summary` 中：

| 字段 | 内容 |
|---|---|
| `from`、`to`、`time_zone` | 摘要涵盖的一周，以及渠道的时区 |
| `hosts` | 项目的主机数 |
| `disks_nearly_full`、`disks_filling`、`security_updates`、`offline`、`without_data` | `count` 是数量，`first` 中最多有三台主机，带有 `id` 和 `name`，并按种类带有 `disk`、`percent` 和 `full_on`，`updates`，或 `last_seen_at`。`full_on` 是磁盘预计写满的日期，例如 `2026-12-31`；即将写满的磁盘可能没有这一项 |
| `alerts` | `opened`、`active`（仍未结束）、`by_severity` 和 `most_frequent`（规则的 `name`、`kind` 和 `count`） |

渠道对话框中的*消息示例*可以显示一条完整的消息。

### 兼容性约定

**请忽略未知的字段和事件：今后可能随时增加。** 只有删除字段或改变字段含义时，`version` 才会增加。

**一条消息可能到达两次**，例如第一次发送的响应丢失。请保存已处理消息的 `delivery_id`（也在
`X-Platypus-Delivery` 中），至少保留一天，再次收到时跳过。每个事件也有自己的 `id`，无论重试多少次、发送到哪个渠道，均保持不变。

每个请求都带有 `X-Platypus-Timestamp`（Unix 时间，单位为秒）和 `X-Platypus-Delivery`，后者的值就是
`delivery_id`，重试时不变。设置了签名密钥时还有 `X-Platypus-Signature`：内容是 `sha256=` 加上十六进制的
HMAC-SHA256，计算对象是时间戳、一个点和原始请求体。用 Python 验证：

```python
expected = "sha256=" + hmac.new(key, timestamp.encode() + b"." + body, "sha256").hexdigest()
ok = hmac.compare_digest(expected, signature) and abs(time.time() - int(timestamp)) < 300
```

## 扩展程序时的注意事项

该程序可以使用 [API](api.md) 的所有功能。请注意：

- **攻击者可以制造告警，也能控制告警中的部分文字**：用户名、文件名、密钥。请勿将这些文字用于命令。
- 如果根据告警自动停用用户、停止服务或断开主机，攻击者可以借此使*管理员*无法访问。此类操作应由人工决定。
- 只给令牌必需的权限。
- 需要在主机上执行的调用有[频率限制](api.md#限制)：可以连续调用 30 次，之后每秒 10 次。
- 程序结束时尚未完成的处理会丢失，因为程序已向服务端返回响应。如果不允许丢失，请先保存消息，再返回响应。
