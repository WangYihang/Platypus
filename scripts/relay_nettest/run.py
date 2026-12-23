#!/usr/bin/env python3
"""Hosts behind hosts (#595) with the real server and agents in containers.

    scripts/task build -- go
    python3 scripts/relay_nettest/run.py

One server, and hosts that all enroll where they reach it. Then a and b are
taken from its network, and c from theirs too, so that c needs two others.
The times are from the change until the host answers a question. Last n, which
never reached the server, enrolls through g2 by its install command, and is
upgraded and removed. Needs Docker, Go and openssl; everything it starts has the
prefix prelay- and is removed at the end.
"""
import base64
import json
import os
import pathlib
import platform
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[2]
IMAGE = "python:3.13-slim"
CURL_IMAGE = "curlimages/curl:8.17.0"
FRONT, INNER, DEEP = NETS = ("prelay-front", "prelay-inner", "prelay-deep")
HOSTS = {"g1": [FRONT, INNER], "g2": [FRONT, INNER], "a": [FRONT, INNER], "b": [FRONT, INNER, DEEP], "c": [FRONT, DEEP]}


def docker(*args, check=True):
    r = subprocess.run(["docker", *args], capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(f"docker {' '.join(args)}: {r.stderr}")
    return r.stdout.strip()


def cleanup():
    docker("rm", "-f", "-v", "prelay-server", "prelay-n", *("prelay-" + h for h in HOSTS), check=False)
    docker("network", "rm", *NETS, check=False)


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
        self.key = pathlib.Path(keys) / "key.pem"
        subprocess.run(["openssl", "genpkey", "-algorithm", "ed25519", "-out", self.key], check=True)
        public = subprocess.run(["openssl", "pkey", "-in", self.key, "-pubout", "-outform", "DER"], check=True, capture_output=True).stdout
        self.env = {**os.environ, "CHANNEL": "stable", "RELEASES_DIR": f"{data}/releases", "AGENT_SIGNING_PRIVKEY_PEM": str(self.key),
                    "AGENT_SIGNING_PUBKEY_B64": base64.b64encode(public[-32:]).decode(),
                    "PLATFORMS": "linux/" + {"x86_64": "amd64", "aarch64": "arm64"}[platform.machine()]}

    def publish(self, version):
        subprocess.run(["bash", "scripts/release-publish.sh"], cwd=ROOT, env={**self.env, "VERSION": version}, check=True, capture_output=True)


class Platypus:
    def __init__(self, data):
        self.token = None
        for n in NETS:
            docker("network", "create", *([] if n == FRONT else ["--internal"]), n)
        env = {"PLATYPUS_EXTERNAL_ADDR": "server:9443", "PLATYPUS_LISTEN": "0.0.0.0:9443", "PLATYPUS_DATA_DIR": "/data", "PLATYPUS_DEV": "1"}
        docker("run", "-d", "--name", "prelay-server", "--network", FRONT, "--network-alias", "server", "-p", "127.0.0.1::9443",
               "-v", f"{ROOT}/build:/build:ro", "-v", f"{data}:/data", *(a for k, v in env.items() for a in ("-e", f"{k}={v}")),
               IMAGE, "/build/platypus-server")
        address = docker("inspect", "-f", f'{{{{(index .NetworkSettings.Networks "{FRONT}").IPAddress}}}}', "prelay-server")
        port = docker("port", "prelay-server", "9443").rsplit(":", 1)[1]
        self.base = f"https://127.0.0.1:{port}/api/v1"
        secret = pathlib.Path(data) / "bootstrap.secret"
        wait("bootstrap secret", lambda: secret.read_text().strip())
        wait("server", self.up)
        self.token = self.call("POST", "/auth/bootstrap", {"secret": secret.read_text().strip(), "username": "root", "password": "correct horse 42"})["session_token"]
        self.project = "/projects/" + self.call("GET", "/projects")["projects"][0]["id"]
        trust = self.call("GET", "/install/trust")
        enroll = self.call("POST", f"{self.project}/pat-tokens", {"description": "t", "ttl_seconds": 3600, "max_uses": 9})["token"]
        for name, nets in HOSTS.items():
            # Its name server is in the network that it loses.
            docker("create", "--name", "prelay-" + name, "--hostname", name, "--network", nets[0], "--add-host", f"server:{address}",
                   "-v", f"{ROOT}/build:/build:ro", "-e", f"PLATYPUS_SERVER_KEY={trust['server_key']}",
                   "-e", "PLATYPUS_TLS_CA=" + base64.b64encode(trust["tls_ca_pem"].encode()).decode(), "-e", f"PLATYPUS_INSTALL_TOKEN={enroll}",
                   IMAGE, "/build/platypus-agent", "--server", "server:9443", "--data-dir", "/agent")
            for n in nets[1:]:
                docker("network", "connect", n, "prelay-" + name)
            docker("start", "prelay-" + name)
        wait("hosts", lambda: len(self.hosts()) == len(HOSTS))
        hosts = self.hosts()
        self.agents = {h["hostname"]: h["agent_id"] for h in hosts}
        for h in hosts:
            self.call("POST", f"{self.project}/hosts/{h['id']}/approve")
        for h in HOSTS:
            wait(h, lambda h=h: self.works(h))

    def up(self):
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
            r = self.call("GET", f"{self.project}/agents/{self.agents[name]}/sys", timeout=3)
        except (urllib.error.HTTPError, TimeoutError):
            return False
        return f'"{name}"' in json.dumps(r)

    def switch(self, on):
        self.call("PUT", f"{self.project}/relay_policy", {"enabled": on})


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
    time.sleep(1)
    docker("run", "-d", "--name", "prelay-n", "--hostname", "n", "--network", INNER, "--user", "root", "--entrypoint", "sleep", CURL_IMAGE, "infinity")
    link = p.call("POST", f"{p.project}/install-artifacts", {"server_endpoint": "server:9443"})
    inner = docker("inspect", "-f", f'{{{{(index .NetworkSettings.Networks "{INNER}").IPAddress}}}}', "prelay-g2")
    command = next(h["command"] for h in link["through_hosts"] if h["address"].startswith(inner + ":"))
    assert "server" not in docker("exec", "prelay-n", "cat", "/etc/hosts"), "n knows the server"
    begin = time.time()
    r = subprocess.run(["docker", "exec", "prelay-n", "sh", "-c", command], capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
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


def main():
    cleanup()
    with tempfile.TemporaryDirectory() as data, tempfile.TemporaryDirectory() as keys:
        try:
            releases = Releases(data, keys)
            releases.publish("0.1.0")
            p = Platypus(data)
            check(p)
            newcomer(p, releases)
            print("ok")
        except Exception:
            for h in ("server", *HOSTS):
                print(f"--- {h}\n" + subprocess.run(["docker", "logs", "--tail", "30", "prelay-" + h], capture_output=True, text=True).stderr[-3000:])
            raise
        finally:
            if "--keep" not in sys.argv:
                cleanup()


if __name__ == "__main__":
    main()
