#!/usr/bin/env python3
"""New hosts join by themselves with a join key (#680), in containers.

    scripts/task build -- go
    python3 scripts/join_nettest/run.py [one clones refusals strangers middle cloud address moving] [--keep]

One server and one host g, which is also in a second network. All new hosts are
only in the second one, from where nothing reaches the server but through g.
They are clones of one image with the key in a file. See main() for what is
tried. Needs Docker; what it starts is called pjoin-… and removed at the end.
"""
import base64
import json
import pathlib
import random
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

HERE = pathlib.Path(__file__).resolve().parent
BUILD = HERE.parents[1] / "build"
BASE, IMAGE = "python:3.13-slim", "pjoin-image"
# Docker drops multicast in an --internal network, which stands for a cloud here.
FRONT, INNER, CLOUD = NETS = ("pjoin-front", "pjoin-inner", "pjoin-cloud")


def docker(*args, check=True):
    r = subprocess.run(["docker", *args], capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(f"docker {' '.join(args)}: {r.stderr}")
    return (r.stdout + (r.stderr if args[0] == "logs" else "")).strip()


def cleanup():
    if names := docker("ps", "-aq", "--filter", "name=^pjoin-").split():
        docker("rm", "-f", "-v", *names)
    docker("network", "rm", *NETS, check=False)
    docker("image", "rm", "-f", IMAGE, check=False)


def wait(what, f, seconds=60):
    """Waits until f returns something, and returns how long that took."""
    begin = time.time()
    while time.time() - begin < seconds:
        try:
            if f():
                return time.time() - begin
        except (OSError, KeyError, IndexError):
            pass
        time.sleep(0.1)
    raise TimeoutError(what)


def say(text):
    print("  " + text, flush=True)


class Platypus:
    def __init__(self, data):
        self.token = None
        docker("network", "create", "--subnet", "10.213.74.0/24", FRONT)  # "moving" gives an address of it away
        docker("network", "create", INNER)
        docker("network", "create", "--internal", CLOUD)
        docker("run", "-d", "--name", "pjoin-server", "--network", FRONT, "-p", "127.0.0.1::9443", "-v", f"{BUILD}:/build:ro", "-v", f"{data}:/data",
               "-e", "PLATYPUS_EXTERNAL_ADDR=server:9443", "-e", "PLATYPUS_LISTEN=0.0.0.0:9443", "-e", "PLATYPUS_DATA_DIR=/data", "-e", "PLATYPUS_DEV=1",
               BASE, "/build/platypus-server")
        self.find()
        secret = pathlib.Path(data) / "bootstrap.secret"
        wait("bootstrap secret", lambda: secret.read_text().strip())
        wait("server", lambda: self.call("GET", "/projects", refused=True))
        self.token = self.call("POST", "/auth/bootstrap", {"secret": secret.read_text().strip(), "username": "root", "password": "correct horse 42"})["session_token"]
        self.project = "/projects/" + self.call("GET", "/projects")["projects"][0]["id"]
        self.call("PUT", "/admin/settings/relay.enabled", {"value": True})
        self.call("PUT", f"{self.project}/relay_policy", {"enabled": True})
        trust = self.call("GET", "/install/trust")
        token = self.call("POST", f"{self.project}/pat-tokens", {"description": "g", "ttl_seconds": 3600, "max_uses": 1})["token"]
        docker("create", "--name", "pjoin-g", "--hostname", "g", "--network", FRONT, "--add-host", f"server:{ip('server', FRONT)}", "-v", f"{BUILD}:/build:ro",
               "-e", f"PLATYPUS_SERVER_KEY={trust['server_key']}", "-e", f"PLATYPUS_TLS_CA={base64.b64encode(trust['tls_ca_pem'].encode()).decode()}",
               BASE, "/build/platypus-agent", "--server", "server:9443", "--data-dir", "/agent", token)
        docker("network", "connect", INNER, "pjoin-g")
        docker("network", "connect", CLOUD, "pjoin-g")
        docker("start", "pjoin-g")
        g = wait("g", lambda: self.pending()) and self.pending()[0]
        self.call("POST", f"{self.project}/hosts/{g['id']}/approve")
        wait("g carries", lambda: docker("exec", "pjoin-g", "python3", "-c", "import socket; socket.create_connection(('127.0.0.1', 7420), 1)", check=False) == ""
             and "Error" not in subprocess.run(["docker", "exec", "pjoin-g", "python3", "-c", "import socket; socket.create_connection(('127.0.0.1', 7420), 1)"], capture_output=True, text=True).stderr)

    def find(self):
        self.base = "https://127.0.0.1:" + docker("port", "pjoin-server", "9443").rsplit(":", 1)[1] + "/api/v1"

    def call(self, method, path, body=None, refused=False):
        req = urllib.request.Request(self.base + path, method=method, data=None if body is None else json.dumps(body).encode())
        req.add_header("Content-Type", "application/json")
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=ssl._create_unverified_context()))
        try:
            with opener.open(req, timeout=30) as r:
                data = r.read()
        except urllib.error.HTTPError as e:
            if refused:
                return e.code
            raise RuntimeError(f"{method} {path}: {e.code} {e.read().decode()}") from None
        return json.loads(data) if data else None

    def pending(self):
        return self.call("GET", f"{self.project}/hosts/pending")["hosts"] or []

    def online(self, prefix):
        return [h for h in self.call("GET", f"{self.project}/hosts")["hosts"] or [] if h["hostname"].startswith(prefix) and h["online"]]

    def key(self, uses=50, **more):
        made = self.call("POST", f"{self.project}/join-keys", {"server_endpoint": "server:9443", "max_uses": uses, **more})
        return made["text"], made["key"]["key_id"]

    def uses(self, key_id):
        keys = self.call("GET", f"{self.project}/join-keys?include_inactive=true")["keys"]
        return next(k["uses"] for k in keys if k["key_id"] == key_id)

    def joined(self, prefix, n=1, seconds=60):
        took = wait(f"{n} of {prefix}", lambda: len(self.online(prefix)) >= n, seconds)
        hosts = self.online(prefix)
        assert len(hosts) == n and len({h["agent_id"] for h in hosts}) == n, hosts
        return took


def ip(name, net):
    return docker("inspect", "-f", f'{{{{(index .NetworkSettings.Networks "{net}").IPAddress}}}}', "pjoin-" + name)


def image(key):
    """An image with the agent and the key, as somebody would make it."""
    docker("rm", "-f", "pjoin-template", check=False)
    docker("create", "--name", "pjoin-template", BASE, "/usr/local/bin/platypus-agent", "--join-key-file", "/etc/platypus-join-key", "--data-dir", "/agent")
    docker("cp", str(BUILD / "platypus-agent"), "pjoin-template:/usr/local/bin/platypus-agent")
    with tempfile.NamedTemporaryFile("w") as f:
        f.write(key + "\n")
        f.flush()
        docker("cp", f.name, "pjoin-template:/etc/platypus-join-key")
    docker("commit", "pjoin-template", IMAGE)


def new(name, net=INNER):
    docker("run", "-d", "--name", "pjoin-" + name, "--hostname", name, "--network", net, "--restart", "always", IMAGE)


def drop(*names):
    docker("rm", "-f", "-v", *("pjoin-" + n for n in names))


def says(name, text, seconds=30):
    wait(f"{name} says {text!r}: {docker('logs', '--tail', '5', 'pjoin-' + name)}", lambda: text in docker("logs", "pjoin-" + name), seconds)


def stranger(name, *args):
    docker("run", "-d", "--name", "pjoin-" + name, "--network", INNER, "-v", f"{HERE}:/s:ro", BASE, "python3", "-u", "/s/stranger.py", *args)
    says(name, "ready")


def saw(name):
    return [json.loads(line) for line in docker("logs", "pjoin-" + name).splitlines() if line.startswith("{")]


def one(p):
    """By hand, with nothing but the key, which has no end and no limit."""
    text, key = p.key(uses=0, no_end=True, no_limit=True)
    docker("run", "-d", "--name", "pjoin-hand", "--hostname", "hand", "--network", INNER, "-v", f"{BUILD}:/build:ro", BASE,
           "/build/platypus-agent", "join", text, "--data-dir", "/agent")
    probe = f"import socket; socket.create_connection(('{ip('server', FRONT)}', 9443), 2)"
    assert docker("exec", "pjoin-hand", "python3", "-c", probe + "; print('reached')", check=False) != "reached", "the new host reaches the server"
    say(f"platypus-agent join <key>, no way to the server: online after {p.joined('hand'):.1f} s")
    docker("restart", "-t", "1", "pjoin-hand")
    time.sleep(2)
    say(f"  restarted with the same command: online after {p.joined('hand'):.1f} s")
    assert p.uses(key) == 1 and not p.pending()
    drop("hand")  # it would look for a way at the old address of g, where a stranger is later


def clones(p, n=20):
    text, key = p.key(uses=n, tags=[{"key": "role", "value": "web"}])
    image(text)
    begin = time.time()
    for r in [subprocess.Popen(["docker", "run", "-d", "--name", f"pjoin-clone{i}", "--hostname", "clone", "--network", INNER, IMAGE], stdout=subprocess.DEVNULL) for i in range(n)]:
        assert r.wait() == 0
    started = time.time() - begin
    p.joined("clone", n, 120)
    say(f"{n} clones of one image, same hostname, started within {started:.1f} s: all online after {time.time() - begin:.1f} s, {n} identities")
    rounds = sum(docker("logs", f"pjoin-clone{i}").count("has not joined yet") for i in range(n))
    assert p.uses(key) == n, p.uses(key)
    say(f"  uses {n}/{n}, failed rounds of all: {rounds}")
    new("onemore")
    says("onemore", "used for as many hosts as it allows")
    say("one more: refused, 'was used for as many hosts as it allows'")
    drop("onemore", *(f"clone{i}" for i in range(n)))


def refusals(p):
    text, key = p.key()
    image(text)
    p.call("DELETE", f"{p.project}/join-keys/{key}")
    new("revoked")
    # The hosts forgot the key, so nobody answers: the same as in an empty network.
    says("revoked", "has not joined yet")
    say("a revoked key: hosts do not answer any more")
    drop("revoked")

    text, key = p.key(ttl_seconds=60)
    image(text)
    time.sleep(61)
    new("expired")
    says("expired", "has not joined yet")
    assert p.uses(key) == 0
    say("an expired key: hosts do not answer any more")
    drop("expired")

    text, key = p.key(networks=["192.0.2.0/24"])
    image(text)
    new("elsewhere")
    says("elsewhere", "does not allow hosts from")
    say("a key for another network: refused, in words")
    drop("elsewhere")

    text, key = p.key()
    image(text)
    p.call("PUT", f"{p.project}/join_policy", {"enabled": False})
    new("off")
    says("off", "has not joined yet")
    p.call("PUT", f"{p.project}/join_policy", {"enabled": True})
    say(f"switched off, and on again: the host that kept trying is online after {p.joined('off'):.1f} s")
    drop("off")


def strangers(p):
    text, key = p.key()
    image(text)
    # Alone with a new host: it gets nothing, and the host waits for a real one.
    docker("network", "disconnect", INNER, "pjoin-g")
    stranger("false", "false")
    new("victim")
    says("victim", "has not joined yet")
    time.sleep(8)
    packets = [bytes.fromhex(e["data"]) for e in saw("false") if e["event"] == "packet" and e["source"] == ip("victim", INNER)]
    assert packets and all(len(q) == 41 and q.startswith(b"platypus+") for q in packets), packets
    assert not [e for e in saw("false") if e["event"] == "connection"], "the new host went to the stranger"
    secret = json.loads(base64.urlsafe_b64decode(text[6:] + "=="))
    known = [secret["t"].encode(), secret["t"].split(".")[1].encode(), base64.urlsafe_b64decode(secret["k"] + "=="), p.project.split("/")[-1].encode()]
    assert not any(k in q for k in known for q in packets)
    say(f"alone with a stranger who answers falsely: not joined, no connection to it; it saw {len(packets)} questions, {len(set(packets))} different, nothing of the key in them")
    docker("network", "connect", INNER, "pjoin-g")
    say(f"  a real host appears: online after {p.joined('victim'):.1f} s, the stranger still there")

    # Now it asks g again what others asked, and gives true answers to the next one.
    for i in range(3):
        new(f"next{i}")
    say(f"three more beside it: online after {p.joined('next', 3):.1f} s")
    events = saw("false")
    true = [e for e in events if e["event"] == "true answer"]
    came = [e for e in events if e["event"] == "connection"]
    say(f"  the stranger got {len(true)} true answers for repeated questions, and {len(came)} connections")
    assert true and not came
    drop("false", "victim", *(f"next{i}" for i in range(3)))

    stranger("flood", "flood", ip("g", INNER))
    time.sleep(3)
    for i in range(5):
        new(f"wet{i}")
    say(f"while a stranger floods g: five hosts online after {p.joined('wet', 5, 120):.1f} s")
    wait("flood ends", lambda: saw("flood")[-1]["event"] == "flooded", 90)
    say(f"  {saw('flood')[-1]}")
    assert p.online("g"), "g is gone"
    say("  g stayed online; memory " + docker("stats", "--no-stream", "--format", "{{.MemUsage}}, CPU {{.CPUPerc}}", "pjoin-g"))
    drop("flood", *(f"wet{i}" for i in range(5)))


def middle(p, n=12):
    """The agent is killed at any moment of joining, three times, and goes on."""
    text, key = p.key()
    image(text)
    names = [f"mid{i}" for i in range(n)]
    for name in names:
        docker("create", "--name", "pjoin-" + name, "--hostname", name, "--network", INNER, IMAGE)
    for _ in range(3):
        for name in names:
            docker("start", "pjoin-" + name)
        procs = [subprocess.Popen(["sh", "-c", f"sleep {random.uniform(0.05, 0.6):.2f}; docker kill pjoin-{name}"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) for name in names]
        for r in procs:
            r.wait()
    had = p.uses(key)
    for name in names:
        docker("start", "pjoin-" + name)
    took = p.joined("mid", n, 120)
    say(f"{n} hosts killed three times while they joined: all online after {took:.1f} s; {had} had enrolled before, {p.uses(key)} uses in all")
    drop(*names)


def cloud(p):
    text, _ = p.key()
    image(text)
    new("cloud", CLOUD)
    says("cloud", "has not joined yet")
    say("a network that drops multicast: nobody found; it says: " + next(json.loads(x)["check"] for x in docker("logs", "pjoin-cloud").splitlines() if x.startswith("{") and "has not joined yet" in x)
        if '"check"' in docker("logs", "pjoin-cloud") else "a network that drops multicast: nobody found")
    drop("cloud")
    text, _ = p.key(hosts=[ip("g", CLOUD)])
    image(text)
    new("cloud", CLOUD)
    say(f"  with the address of g in the key: online after {p.joined('cloud'):.1f} s")
    drop("cloud")

    text, _ = p.key(include_server=True, server_endpoint="server:9443")
    image(text)
    docker("run", "-d", "--name", "pjoin-direct", "--hostname", "direct", "--network", FRONT, "--add-host", f"server:{ip('server', FRONT)}", IMAGE)
    say(f"  with the server's address, from where it is reached: online after {p.joined('direct'):.1f} s")
    drop("direct")


def address(p):
    """The server's address changes after the image was made, and the command
    is run again on a host that has an agent."""
    known = "/admin/settings/server.addresses"
    p.call("PUT", known, {"value": ["server:9443", "old.example:9443"]})
    text, key = p.key(include_server=True, server_endpoint="old.example:9443")
    p.call("PUT", known, {"value": ["server:9443"]})
    image(text)
    new("moved")
    say(f"an image with an address that the server no longer has: online through g after {p.joined('moved'):.1f} s")
    has = lambda: docker("exec", "pjoin-moved", "cat", "/agent/servers", check=False).split()
    wait("the address now", lambda: "server:9443" in has())
    say(f"  it knows {has()}")
    r = subprocess.run(["docker", "exec", "pjoin-moved", "/usr/local/bin/platypus-agent", "join", p.key()[0]], capture_output=True, text=True, timeout=60)
    assert r.returncode == 0 and "Nothing was changed" in r.stderr, r  # its data is not in root's default directory
    r = subprocess.run(["docker", "exec", "-u", "1000", "-e", "HOME=/tmp", "pjoin-moved", "/usr/local/bin/platypus-agent", "join", text], capture_output=True, text=True, timeout=60)
    assert r.returncode == 1 and "already has an agent, of root" in r.stderr, r
    p.joined("moved")
    assert p.uses(key) == 1, p.uses(key)
    say("  'join' again there, as root and as an ordinary user: not enrolled again, in words")
    drop("moved")

    text, key = p.key()
    p.call("DELETE", f"{p.project}/join-keys/{key}")
    image(text)
    new("late")
    says("late", "has not joined yet")
    r = subprocess.run(["docker", "exec", "pjoin-late", "/usr/local/bin/platypus-agent", "join", p.key()[0]], capture_output=True, text=True, timeout=60)
    assert r.returncode == 0 and "it has joined" in r.stderr, r
    p.joined("late")
    say("  'join' with a good key beside an agent that tries with a revoked one: that one takes it and joins")
    drop("late")


def moving(p):
    """The server gets another address while g runs; the old one leads nowhere."""
    old, was = ip("server", FRONT), docker("inspect", "-f", "{{.State.StartedAt}}", "pjoin-g")
    # Docker's own name for the server follows it.
    p.call("PUT", "/admin/settings/server.addresses", {"value": ["pjoin-server:9443"]})
    knows = lambda: docker("exec", "pjoin-g", "cat", "/agent/servers", check=False).split()
    wait("g is told", lambda: "pjoin-server:9443" in knows())
    docker("network", "disconnect", FRONT, "pjoin-server")
    docker("run", "-d", "--name", "pjoin-other", "--network", FRONT, "--ip", old, BASE, "sleep", "infinity")
    docker("network", "connect", FRONT, "pjoin-server")
    p.find()
    assert ip("server", FRONT) != old
    wait("g uses the new address", lambda: p.online("g") and knows()[0] == "pjoin-server:9443", 180)
    text, _ = p.key(server_endpoint="pjoin-server:9443")
    image(text)
    new("after")
    say(f"the server moved from {old} to {ip('server', FRONT)} while g ran: a new host is online through g after {p.joined('after'):.1f} s")
    assert docker("inspect", "-f", "{{.State.StartedAt}}", "pjoin-g") == was, "g was started again"
    drop("after", "other")


def main():
    every = (one, clones, refusals, strangers, middle, cloud, address, moving)
    parts = [f for f in every if f.__name__ in sys.argv[1:]] or every
    cleanup()
    with tempfile.TemporaryDirectory() as data:
        try:
            p = Platypus(data)
            assert p.call("POST", f"{p.project}/join-keys", {"server_endpoint": "server:9443"}, refused=True) == 409, "a key although it is off"
            p.call("PUT", f"{p.project}/join_policy", {"enabled": True})
            for part in parts:
                part(p)
            log = docker("logs", "pjoin-server") + docker("logs", "pjoin-g")
            assert "pjoin_" not in log and "panic" not in log
            print("ok")
        except Exception:
            for name in docker("ps", "-a", "--filter", "name=^pjoin-", "--format", "{{.Names}}").split():
                print(f"--- {name}\n" + docker("logs", "--tail", "12", name)[-2500:])
            raise
        finally:
            if "--keep" not in sys.argv:
                cleanup()


if __name__ == "__main__":
    main()
