# 用 webhook 处理告警

Platypus 自己从不因为告警而改动主机：任何人只要先登录失败十次再成功登录，就能故意制造一条告警。
你可以用自己的程序、按自己的规则处理告警。这里有一个完整的程序，它会：

1. 接收 [JSON 渠道](alerts.md#种类)发来的消息；
2. 验证签名，跳过已经处理过的消息；
3. 让服务端多采集这台主机的数据，使用的令牌只能做这一件事。

有账号开始接受新的 SSH 密钥时，它马上采集自启动项和容器，不用等到每天一次的采集；出现可疑登录后，它采集 SSH 密钥。
（这样的登录之后，自启动项、容器和命令历史[不需要任何程序](alerts.md#提前采集)就会采集。）

它只需要 Python 3.9 或更新版本。我们在一台机器上，用一个服务端、一个 agent 和一个新密钥，按下面的样子运行过。

## 程序

保存为 `platypus-hook.py`：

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

## 用户和令牌

一个令牌在它所属用户的**所有**项目里都有效。所以：

1. 为这个程序单独创建一个用户，例如 `hook`，只加入那一个项目，角色是 Operator。Viewer 不能采集数据。
2. 用这个用户登录，在**账号 → 令牌**里创建一个令牌，只给 `inventory:refresh` 这一个权限。
   它不能读取采集到的内容，不能运行命令，也不能修改任何东西。

除非你另外选择，令牌 90 天后过期。它做过的事记在活动日志里，用户是 `hook`。

## 启动

```sh
export PLATYPUS_URL=https://platypus.example.com
export HOOK_KEY=$(openssl rand -hex 32); echo "$HOOK_KEY"      # for the channel, below
printf 'Token: '; read -rs PLATYPUS_TOKEN; echo; export PLATYPUS_TOKEN
python3 platypus-hook.py
```

如果服务端使用自己的证书颁发机构，还需要 `export SSL_CERT_FILE=/path/to/ca.pem`。正式使用时，请把它作为系统服务运行，
使用单独的系统用户，并把签名密钥和令牌放在只有这个用户能读的文件里。

## 创建渠道

由项目管理员在**告警 → 渠道**里添加：种类选 **JSON**，URL 填这个程序的地址，签名密钥填 `echo` 显示的内容。
然后在“新的 SSH 密钥”和“多次失败后登录成功”这两条规则里选择这个渠道。

URL 必须是 `https://` 开头的公网地址，所以要在程序前面放一个 web 服务器。如果程序在你自己的网络里，由服务端的运维人员允许它的地址。
下面是程序和服务端在同一台机器上的例子，这时也可以用 `http://127.0.0.1:8099/`：

```sh
platypus-server --allow-internal-address 127.0.0.1 …
```

在渠道上点击“发送测试”，必须成功：程序返回 204。如果密钥不对，程序返回 401，渠道上会显示。

## 运行结果

下一次采集 SSH 密钥时会发现新的密钥：每小时一次，或者点击“立即采集”。如果主机是 `web-1`，程序除了为每个收到的请求打印一行，
还会打印（这里有删减）：

```text
web-1 autostart {'host_id': '0895…', 'collected': True, 'incomplete': False, 'entries': 424, 'findings': {'critical': 0, 'high': 1, …}, …}
web-1 containers {'host_id': '0895…', 'collected': True, 'incomplete': False, 'containers': 0, 'images': 0, …}
```

## 做更多事情之前

[API](api.md) 能做的事，这个程序都可以做。请注意：

- **攻击者可以制造告警，也能决定告警里的一部分文字**：用户名、文件名、密钥。绝不要把这些文字放进命令。
- 如果因为一条告警就禁用用户、停止服务或切断一台主机，攻击者就能借此把*你*挡在外面。这些事请由人来决定。
- 只给令牌必需的权限。
- 需要在主机上执行的调用有[频率限制](api.md#限制)：可以连续调用 30 次，之后每秒 10 次。
- 程序结束时还没做完的事就丢了，因为它已经回复过服务端。如果不能丢，请先保存消息，再回复。
