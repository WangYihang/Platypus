#!/usr/bin/env python3
"""Hosts behind hosts (#595) with the real server and agents in containers.

    scripts/task build -- go
    python3 scripts/relay_nettest/run.py [--replicas] [--old DIR] [--rare] [--keep]

One server, and hosts that all enroll where they reach it. Then a and b are
taken from its network, and c from theirs too, so that c needs two others.
The times are from the change until the host answers a question. Last n, which
never reached the server, enrolls through g2 by its install command, and is
upgraded and removed, and g2 refuses to carry others.

With --replicas there are two servers with one PostgreSQL and MinIO. g2 reaches
only the second one, all others and this script only the first. With --old there
are the platypus-server and platypus-agent of an earlier release in DIR. All start with
those, and then the server is replaced, and the agents one after the other.
With --rare and --old, instead: the old server is put back while a host is cut
off, hosts move to another project, and that is deleted.
Needs Docker, Go and openssl; everything it starts has the
prefix prelay- and is removed at the end.
"""
import base64
import json
import os
import pathlib
import platform
import shutil
import sqlite3
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[2]
REPLICAS = "--replicas" in sys.argv
OLD = str(pathlib.Path(sys.argv[sys.argv.index("--old") + 1]).resolve()) if "--old" in sys.argv else ""
RARE = "--rare" in sys.argv
IMAGE = "python:3.13-slim"
CURL_IMAGE = "curlimages/curl:8.17.0"
FRONT, INNER, DEEP = NETS = ("prelay-front", "prelay-inner", "prelay-deep")
BACK = "prelay-back"
MINIO = "pgsty/minio:RELEASE.2026-08-04T00-00-00Z"  # as internal/objstore/objstoretest
CLUSTER = {
    "PLATYPUS_CLUSTER": "1", "PLATYPUS_REPLICA_SECRET": "only-for-this-test-" * 3, "PLATYPUS_CA_KEK": "00" * 32,
    "PLATYPUS_DATABASE_URL": "postgres://postgres:test@prelay-postgres:5432/postgres?sslmode=disable",
    "PLATYPUS_OBJECTS_BACKEND": "s3", "PLATYPUS_OBJECTS_S3_ENDPOINT": "http://prelay-minio:9000", "PLATYPUS_OBJECTS_S3_BUCKET": "platypus",
    "PLATYPUS_OBJECTS_S3_PATH_STYLE": "1", "PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID": "minioadmin", "PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY": "minioadmin",
}
HOSTS = {"g1": [FRONT, INNER], "g2": [FRONT, INNER], "a": [FRONT, INNER], "b": [FRONT, INNER, DEEP], "c": [FRONT, DEEP]}


def docker(*args, check=True):
    r = subprocess.run(["docker", *args], capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(f"docker {' '.join(args)}: {r.stderr}")
    return r.stdout.strip()


def cleanup():
    docker("rm", "-f", "-v", "prelay-server", "prelay-server-2", "prelay-postgres", "prelay-minio", "prelay-n", *("prelay-" + h for h in HOSTS), check=False)
    docker("network", "rm", *NETS, BACK, check=False)
    docker("volume", "rm", *("prelay-" + h for h in HOSTS), check=False)


def wait(what, f, seconds=90):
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


class Releases:
    """What the server offers as agents, signed with a key of its own."""

    def __init__(self, data, keys):
        self.data = data
        self.key = pathlib.Path(keys) / "key.pem"
        subprocess.run(["openssl", "genpkey", "-algorithm", "ed25519", "-out", self.key], check=True)
        public = subprocess.run(["openssl", "pkey", "-in", self.key, "-pubout", "-outform", "DER"], check=True, capture_output=True).stdout
        self.env = {**os.environ, "CHANNEL": "stable", "RELEASES_DIR": f"{data}/releases", "AGENT_SIGNING_PRIVKEY_PEM": str(self.key),
                    "AGENT_SIGNING_PUBKEY_B64": base64.b64encode(public[-32:]).decode(),
                    "PLATFORMS": "linux/" + {"x86_64": "amd64", "aarch64": "arm64"}[platform.machine()]}

    def publish(self, version):
        subprocess.run(["bash", "scripts/release-publish.sh"], cwd=ROOT, env={**self.env, "VERSION": version}, check=True, capture_output=True)
        if REPLICAS:
            shutil.copytree(f"{self.data}/releases", f"{self.data}/2/releases", dirs_exist_ok=True)


class Platypus:
    def __init__(self, data):
        self.token, self.data = None, data
        self.at = {}  # hosts in another project than the first
        for n in NETS:
            docker("network", "create", *([] if n == FRONT else ["--internal"]), n)
        if REPLICAS:
            docker("network", "create", BACK)
            docker("run", "-d", "--name", "prelay-postgres", "--network", BACK, "-e", "POSTGRES_PASSWORD=test", "postgres:16")
            docker("run", "-d", "--name", "prelay-minio", "--network", BACK, "--entrypoint", "sh", MINIO, "-c",
                   "mkdir -p /data/platypus && exec minio server /data")
            wait("postgres", lambda: "accepting" in docker("exec", "prelay-postgres", "pg_isready", "-h", "127.0.0.1", check=False))
        programs = OLD if OLD and not RARE else f"{ROOT}/build"
        self.server("prelay-server", data, programs)
        secret = pathlib.Path(data) / "bootstrap.secret"
        wait("bootstrap secret", lambda: secret.read_text().strip())
        wait("server", self.up)
        servers = dict.fromkeys(HOSTS, "prelay-server")
        if REPLICAS:
            self.server("prelay-server-2", f"{data}/2", programs)
            servers["g2"] = "prelay-server-2"
            time.sleep(3)
        self.token = self.call("POST", "/auth/bootstrap", {"secret": secret.read_text().strip(), "username": "root", "password": "correct horse 42"})["session_token"]
        self.project = "/projects/" + self.call("GET", "/projects")["projects"][0]["id"]
        trust = self.call("GET", "/install/trust")
        enroll = self.call("POST", f"{self.project}/pat-tokens", {"description": "t", "ttl_seconds": 3600, "max_uses": 9})["token"]
        self.env = {"PLATYPUS_SERVER_KEY": trust["server_key"], "PLATYPUS_INSTALL_TOKEN": enroll,
                    "PLATYPUS_TLS_CA": base64.b64encode(trust["tls_ca_pem"].encode()).decode()}
        self.address = {h: docker("inspect", "-f", f'{{{{(index .NetworkSettings.Networks "{FRONT}").IPAddress}}}}', s) for h, s in servers.items()}
        for name in HOSTS:
            self.agent(name, programs)
        wait("hosts", lambda: len(self.hosts()) == len(HOSTS))
        hosts = self.hosts()
        self.agents = {h["hostname"]: h["agent_id"] for h in hosts}
        for h in hosts:
            self.call("POST", f"{self.project}/hosts/{h['id']}/approve")
        self.all_work()
        if OLD and not RARE:
            self.upgrade(["prelay-server"] + ["prelay-server-2"] * REPLICAS)

    def all_work(self):
        for h in HOSTS:
            wait(h, lambda h=h: self.works(h))

    def server(self, name, data, programs):
        env = {"PLATYPUS_EXTERNAL_ADDR": "server:9443", "PLATYPUS_LISTEN": "0.0.0.0:9443", "PLATYPUS_DATA_DIR": "/data", "PLATYPUS_DEV": "1"}
        if REPLICAS:
            env |= CLUSTER | {"PLATYPUS_REPLICA_ID": name, "PLATYPUS_REPLICA_ADVERTISE": f"{name}:9444"}
        docker("create", "--name", name, "--network", FRONT, "-p", "127.0.0.1::9443", "-v", f"{programs}:/build:ro", "-v", f"{data}:/data",
               *(a for k, v in env.items() for a in ("-e", f"{k}={v}")), IMAGE, "/build/platypus-server")
        if REPLICAS:
            docker("network", "connect", BACK, name)
        docker("start", name)

    def agent(self, name, programs):
        nets = HOSTS[name]
        # Its name server is in the network that it loses.
        docker("create", "--name", "prelay-" + name, "--hostname", name, "--network", nets[0], "--add-host", f"server:{self.address[name]}",
               "-v", f"{programs}:/build:ro", "-v", f"prelay-{name}:/agent", *(a for k, v in self.env.items() for a in ("-e", f"{k}={v}")),
               IMAGE, "/build/platypus-agent", "--server", "server:9443", "--data-dir", "/agent")
        for n in nets[1:]:
            docker("network", "connect", n, "prelay-" + name)
        docker("start", "prelay-" + name)

    def upgrade(self, servers):
        """From the programs in OLD to those of build, as an admin does it."""
        for s in servers:  # keeps its address, as all others keep theirs
            docker("rm", "-f", s)
            self.server(s, self.data if s == "prelay-server" else f"{self.data}/2", f"{ROOT}/build")
        wait("server", self.up)
        self.all_work()
        print("  old agents at the new server: ok", flush=True)
        self.call("PUT", "/admin/settings/relay.enabled", {"value": True})
        self.switch(True)
        for h in ("g1", "a"):
            docker("rm", "-f", "prelay-" + h)
            self.agent(h, f"{ROOT}/build")
        wait("ports", lambda: carries("g1") and carries("a"))
        self.all_work()
        assert not any(carries(h) for h in ("g2", "b", "c")), "an old agent listens"
        docker("network", "disconnect", FRONT, "prelay-a")
        print(f"  a through g1, beside old agents: {wait('a', lambda: self.works('a')):.1f} s", flush=True)
        assert all(self.works(h) for h in ("g2", "b", "c")), "an old agent is gone"

        # Back to the old server: a still goes through g1.
        for s in servers:
            docker("rm", "-f", s)
            self.server(s, self.data if s == "prelay-server" else f"{self.data}/2", OLD)
        wait("server", self.up)
        self.all_work()
        print("  new and old agents at the old server: ok", flush=True)
        docker("network", "connect", FRONT, "prelay-a")
        for s in servers:
            docker("rm", "-f", s)
            self.server(s, self.data if s == "prelay-server" else f"{self.data}/2", f"{ROOT}/build")
        wait("server", self.up)
        for h in ("g2", "b", "c"):
            docker("rm", "-f", "prelay-" + h)
            self.agent(h, f"{ROOT}/build")
        self.all_work()
        self.switch(False)
        wait("ports closed", lambda: not any(carries(h) for h in HOSTS))

    def up(self):
        port = docker("port", "prelay-server", "9443").rsplit(":", 1)[1]
        self.base = f"https://127.0.0.1:{port}/api/v1"
        try:
            self.call("GET", "/projects")
        except urllib.error.HTTPError:
            pass
        return True

    def call(self, method, path, body=None, timeout=30):
        req = urllib.request.Request(self.base + path, method=method, data=None if body is None else json.dumps(body).encode())
        req.add_header("Content-Type", "application/json")
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=ssl._create_unverified_context()))
        with opener.open(req, timeout=timeout) as r:
            data = r.read()
        return json.loads(data) if data else None

    def hosts(self):
        rows = self.call("GET", f"{self.project}/hosts")["hosts"]
        waiting = self.call("GET", f"{self.project}/hosts/pending")["hosts"]
        return list({h["id"]: h for h in [*(rows or []), *(waiting or [])]}.values())

    def works(self, name):
        """Asks a host for its hostname."""
        try:
            r = self.call("GET", f"{self.at.get(name, self.project)}/agents/{self.agents[name]}/sys", timeout=3)
        except (urllib.error.HTTPError, TimeoutError):
            return False
        return f'"{name}"' in json.dumps(r)

    def switch(self, on, project=None):
        self.call("PUT", f"{project or self.project}/relay_policy", {"enabled": on})

    def replace_server(self, programs):
        docker("rm", "-f", "prelay-server")
        self.server("prelay-server", self.data, programs)
        wait("server", self.up)


def carries(name):
    """Whether the host listens for others."""
    code = "import socket; socket.create_connection(('127.0.0.1', 7420), 1)"
    return subprocess.run(["docker", "exec", "prelay-" + name, "python3", "-c", code], capture_output=True).returncode == 0


def check(p):
    assert not any(carries(h) for h in HOSTS), "a host listens although it is off"
    p.call("PUT", "/admin/settings/relay.enabled", {"value": True})
    p.switch(True)
    print(f"  switched on, all listen: {wait('ports', lambda: all(carries(h) for h in HOSTS)):.1f} s", flush=True)
    time.sleep(15)  # until the hosts know of each other's
    for h in "abc":
        docker("network", "disconnect", FRONT, "prelay-" + h)
    begin = time.time()
    for h in "abc":
        wait(h, lambda h=h: p.works(h))
        print(f"  {h} without its network: {time.time() - begin:.1f} s", flush=True)
    docker("restart", "-t", "1", "prelay-a")
    print(f"  a restarted: {wait('a', lambda: p.works('a')):.1f} s", flush=True)
    docker("kill", "prelay-g1")
    time.sleep(0.5)
    begin = time.time()
    for h in "abc":
        wait(h, lambda h=h: p.works(h))
        print(f"  {h} after g1 died: {time.time() - begin:.1f} s", flush=True)
    p.switch(False)
    rest = [h for h in HOSTS if h != "g1"]
    print(f"  switched off, none listens: {wait('ports', lambda: not any(carries(h) for h in rest)):.1f} s", flush=True)
    assert p.works("g2") and not any(p.works(h) for h in "abc"), "off: the wrong hosts are there"


def newcomer(p, releases):
    """A host that has only the inner network enrolls through g2."""
    p.switch(True)
    wait("ports", lambda: carries("g2"))
    begin = time.time()
    for h in "abc":
        wait(h, lambda h=h: p.works(h), 300)
    print(f"  switched on again, a, b and c are back: {time.time() - begin:.1f} s", flush=True)
    docker("run", "-d", "--name", "prelay-n", "--hostname", "n", "--network", INNER, "--user", "root", "--entrypoint", "sleep", CURL_IMAGE, "infinity")
    link = p.call("POST", f"{p.project}/install-artifacts", {"server_endpoint": "server:9443"})
    inner = docker("inspect", "-f", f'{{{{(index .NetworkSettings.Networks "{INNER}").IPAddress}}}}', "prelay-g2")
    command = next(h["command"] for h in link["through_hosts"] if h["address"].startswith(inner + ":"))
    assert "server" not in docker("exec", "prelay-n", "cat", "/etc/hosts"), "n knows the server"
    begin = time.time()
    r = subprocess.run(["docker", "exec", "prelay-n", "sh", "-c", command], capture_output=True, text=True)
    assert r.returncode == 0 and "curl:" not in r.stderr, r.stderr
    n = {}

    def there():
        n.update(next((h for h in p.hosts() if h["hostname"] == "n"), {}))
        return n
    wait("n enrolled", there)
    print(f"  n enrolled through g2: {time.time() - begin:.1f} s", flush=True)
    p.agents["n"] = n["agent_id"]
    time.sleep(2)
    assert not p.works("n"), "n works before it was approved"
    p.call("POST", f"{p.project}/hosts/{n['id']}/approve")
    print(f"  n after it was approved: {wait('n', lambda: p.works('n')):.1f} s", flush=True)

    releases.publish("0.2.0")
    begin = time.time()
    r = p.call("POST", f"{p.project}/agents/{n['agent_id']}/upgrade", {}, timeout=200)
    assert r["status"] == "exited", r
    wait("n upgraded", lambda: there()["build_version"] == "v0.2.0" and p.works("n"))
    print(f"  n upgraded: {time.time() - begin:.1f} s", flush=True)

    # An archived host is back as soon as its agent is, a rejected one never.
    p.call("DELETE", f"{p.project}/hosts/{n['id']}")
    print(f"  n archived, and back: {wait('n back', lambda: p.works('n') and there()):.1f} s", flush=True)
    p.call("POST", f"{p.project}/hosts/{n['id']}/reject")
    for _ in range(15):
        assert not p.works("n"), "n is still there after it was rejected"
        time.sleep(1)
    print("  n rejected, and gone", flush=True)


def refusing(p):
    """g2, the only gateway left, is started again with --no-relay."""
    docker("rm", "-f", "prelay-g2")
    p.env["PLATYPUS_AGENT_NO_RELAY"] = "true"
    p.agent("g2", f"{ROOT}/build")
    wait("g2", lambda: p.works("g2"))
    g2 = next(h["id"] for h in p.hosts() if h["hostname"] == "g2")
    assert p.call("GET", f"{p.project}/relay_policy")["refusing_hosts"] == [g2]
    for _ in range(15):
        assert not carries("g2") and not any(p.works(h) for h in "abc"), "a host is there by one that refuses"
        time.sleep(1)
    print("  g2 refuses, and nobody goes through it", flush=True)


def move(p, name, project, token):
    """Enrolls a host again in another project. It keeps the list it had."""
    docker("rm", "-f", "prelay-" + name)
    docker("run", "--rm", "-v", f"prelay-{name}:/agent", IMAGE, "sh", "-c", "find /agent -type f ! -name relay-hosts.json -delete; find /agent -type l -delete")
    p.env["PLATYPUS_INSTALL_TOKEN"], old = token, p.env["PLATYPUS_INSTALL_TOKEN"]
    p.agent(name, f"{ROOT}/build")
    p.env["PLATYPUS_INSTALL_TOKEN"] = old

    def there():
        return next((h for h in p.call("GET", f"{project}/hosts/pending")["hosts"] or [] if h["hostname"] == name), None)
    wait(name + " enrolled again", there)
    h = there()
    p.call("POST", f"{project}/hosts/{h['id']}/approve")
    p.agents[name], p.at[name] = h["agent_id"], project
    wait(name + " in the other project", lambda: p.works(name))


def logs(name, tail, since="0"):
    r = subprocess.run(["docker", "logs", "--tail", tail, "--since", since, name], capture_output=True, text=True)
    return r.stdout + r.stderr


def stays(p, seconds, there, away):
    for _ in range(seconds):
        assert all(p.works(h) for h in there), f"one of {there} is gone"
        assert not any(p.works(h) for h in away), f"one of {away} is there"
        time.sleep(1)


def rare(p):
    p.call("PUT", "/admin/settings/relay.enabled", {"value": True})
    p.switch(True)
    wait("ports", lambda: all(carries(h) for h in HOSTS))
    time.sleep(15)

    # The old server is put back while a is cut off by the switch, and then the new one.
    docker("network", "disconnect", FRONT, "prelay-a")
    wait("a behind another", lambda: p.works("a"))
    p.switch(False)
    wait("a cut off", lambda: not p.works("a"))
    wait("ports closed", lambda: not any(carries(h) for h in HOSTS))
    p.replace_server(OLD)
    for h in ("g1", "g2", "b", "c"):
        wait(h, lambda h=h: p.works(h))
    stays(p, 15, ["g1", "g2", "b", "c"], ["a"])
    p.replace_server(f"{ROOT}/build")
    p.switch(True)
    print(f"  switched off, old server, new one, switched on, a is back: {wait('a', lambda: p.works('a'), 300):.1f} s", flush=True)

    # And while it is on: the hosts go on with the list they have.
    docker("stop", "prelay-server")
    docker("restart", "-t", "1", "prelay-a")
    time.sleep(40)
    p.replace_server(OLD)
    print(f"  on, 40 s without a server, then the old one, a is back: {wait('a', lambda: p.works('a')):.1f} s", flush=True)
    p.replace_server(f"{ROOT}/build")
    for h in HOSTS:
        wait(h, lambda h=h: p.works(h))

    # a moves to another project: no host of the first one carries it, though
    # it knows them. It does so when a host in its network has moved too.
    docker("network", "connect", FRONT, "prelay-a")
    other = "/projects/" + p.call("POST", "/projects", {"name": "other", "slug": "other"})["id"]
    p.switch(True, other)
    token = p.call("POST", f"{other}/pat-tokens", {"description": "t", "ttl_seconds": 3600, "max_uses": 9})["token"]
    move(p, "a", other, token)
    docker("network", "disconnect", FRONT, "prelay-a")
    time.sleep(12)
    stays(p, 20, ["g1", "g2", "b", "c"], ["a"])
    print("  a moved, and no host of the first project carries it", flush=True)
    docker("network", "connect", FRONT, "prelay-a")
    wait("a", lambda: p.works("a"))
    move(p, "b", other, token)
    time.sleep(15)  # until a knows of b; Docker lets no search through
    docker("network", "disconnect", FRONT, "prelay-a")
    time.sleep(1)
    print(f"  b moved too, and carries a: {wait('a', lambda: p.works('a')):.1f} s", flush=True)

    # The other project is deleted, with a behind b.
    db = sqlite3.connect(next(pathlib.Path(p.data).rglob("platypus.db")), timeout=20)
    db.execute("PRAGMA foreign_keys = OFF")  # only the rows that say that it is there
    with db:
        db.execute("DELETE FROM hosts WHERE project_id = ?", [other.rsplit("/", 1)[1]])
        db.execute("DELETE FROM projects WHERE id = ?", [other.rsplit("/", 1)[1]])
    db.close()
    # The server ends their links, so b carries nobody. It is not told that this
    # is off, and its port stays open.
    print(f"  the other project deleted, a is cut off: {wait('a', lambda: 'relay: no way' in logs('prelay-a', '1')):.1f} s", flush=True)
    begin = str(int(time.time()))
    time.sleep(30)
    said = [x for x in logs("prelay-server", "all", begin).splitlines() if '"relay: ' in x and '"service":"platypus-server"' in x]
    assert not said, "\n".join(said[-10:])
    assert "link established" not in logs("prelay-a", "all", begin) + logs("prelay-b", "all", begin)
    assert all(p.works(h) for h in ("g1", "g2", "c"))
    print("  and the server is quiet about it, the other hosts are there", flush=True)


def main():
    cleanup()
    with tempfile.TemporaryDirectory() as data, tempfile.TemporaryDirectory() as keys:
        try:
            (pathlib.Path(data) / "2").mkdir()
            releases = Releases(data, keys)
            releases.publish("0.1.0")
            p = Platypus(data)
            if RARE:
                rare(p)
            else:
                check(p)
                newcomer(p, releases)
                refusing(p)
            print("ok")
        except Exception:
            for h in ("server", *["server-2"] * REPLICAS, *HOSTS):
                print(f"--- {h}\n" + subprocess.run(["docker", "logs", "--tail", "30", "prelay-" + h], capture_output=True, text=True).stderr[-3000:])
            raise
        finally:
            if "--keep" not in sys.argv:
                cleanup()


if __name__ == "__main__":
    main()
