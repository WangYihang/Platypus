#!/usr/bin/env python3
"""Port forwarding (#491) with the real server, agent and CLI in containers.

    scripts/task build -- go
    python3 scripts/forward_nettest/run.py [--replicas] [CASE...]

Four containers: the client reaches only the server, the target only the
agent. With --replicas there are two servers with one PostgreSQL and MinIO:
the agent reaches the first, the client only the second, and what a case
changes it changes at the first. Each case has a download and an upload running, changes something and
measures how long the client's connections go on. Needs Docker; everything it
starts has the prefix pfwd- and is removed at the end.
"""
import base64
import json
import pathlib
import re
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[2]
IMAGE = "python:3.13"
MINIO = "pgsty/minio:RELEASE.2026-08-04T00-00-00Z"  # as internal/objstore/objstoretest
NETS = ("pfwd-front", "pfwd-agents", "pfwd-inner", "pfwd-back")
BOXES = ("pfwd-client", "pfwd-target", "pfwd-agent", "pfwd-server", "pfwd-server-2", "pfwd-postgres", "pfwd-minio")
CLUSTER = {
    "PLATYPUS_CLUSTER": "1", "PLATYPUS_REPLICA_SECRET": "only-for-this-test-" * 3, "PLATYPUS_CA_KEK": "00" * 32,
    "PLATYPUS_DATABASE_URL": "postgres://postgres:test@pfwd-postgres:5432/postgres?sslmode=disable",
    "PLATYPUS_OBJECTS_BACKEND": "s3", "PLATYPUS_OBJECTS_S3_ENDPOINT": "http://pfwd-minio:9000", "PLATYPUS_OBJECTS_S3_BUCKET": "platypus",
    "PLATYPUS_OBJECTS_S3_PATH_STYLE": "1", "PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID": "minioadmin", "PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY": "minioadmin",
}
MIB = 1 << 20


def docker(*args, check=True):
    r = subprocess.run(["docker", *args], capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(f"docker {' '.join(args)}: {r.stderr}")
    return r.stdout.strip()


def cleanup():
    docker("rm", "-f", "-v", *BOXES, check=False)
    docker("network", "rm", *NETS, check=False)


def wait(what, f, seconds=60):
    end = time.time() + seconds
    while time.time() < end:
        try:
            if v := f():
                return v
        except (OSError, KeyError, IndexError):
            pass
        time.sleep(0.05)
    raise TimeoutError(what)


class Platypus:
    """The containers, and the API of the (first) server as its admin."""

    def __init__(self, data, replicas):
        self.data = data
        for n in NETS:
            docker("network", "create", *(["--internal"] if n == "pfwd-inner" else []), n)
        mounts = ["-v", f"{ROOT}/build:/build:ro", "-v", f"{ROOT}/scripts/forward_nettest:/test:ro"]
        self.server("pfwd-server", "pfwd-agents", data, mounts, replicas)
        if not replicas:
            docker("network", "connect", "--alias", "server", "pfwd-front", "pfwd-server")
        self.token = None
        secret = wait("bootstrap secret", lambda: (pathlib.Path(data) / "bootstrap.secret").read_text().strip())
        wait("server", self.up)
        if replicas:
            self.server("pfwd-server-2", "pfwd-front", f"{data}/2", mounts, replicas)
        self.token = self.call("POST", "/auth/bootstrap", {"secret": secret, "username": "root", "password": "correct horse 42"})["session_token"]
        self.project = self.call("GET", "/projects")["projects"][0]["id"]
        trust = self.call("GET", "/install/trust")
        (pathlib.Path(data) / "client-ca.pem").write_text(trust["tls_ca_pem"])
        enroll = self.call("POST", f"/projects/{self.project}/pat-tokens", {"description": "t", "ttl_seconds": 3600, "max_uses": 9})["token"]
        docker("run", "-d", "--name", "pfwd-agent", "--network", "pfwd-agents", *mounts, "-e", f"PLATYPUS_SERVER_KEY={trust['server_key']}",
               "-e", "PLATYPUS_TLS_CA=" + base64.b64encode(trust["tls_ca_pem"].encode()).decode(), "-e", f"PLATYPUS_INSTALL_TOKEN={enroll}",
               IMAGE, "/build/platypus-agent", "--server", "server:9443", "--data-dir", "/agent")
        docker("network", "connect", "pfwd-inner", "pfwd-agent")
        docker("run", "-d", "--name", "pfwd-target", "--network", "pfwd-inner", "--network-alias", "db.internal", *mounts,
               IMAGE, "python3", "/test/target.py")
        docker("run", "-d", "--name", "pfwd-client", "--network", "pfwd-front", *mounts, "-v", f"{data}/client-ca.pem:/ca.pem:ro",
               IMAGE, "sleep", "infinity")
        self.host = wait("host", lambda: self.hosts()[0]["id"])
        self.call("POST", f"/projects/{self.project}/hosts/{self.host}/approve")
        self.call("PUT", "/admin/settings/tunnels.enabled", {"value": True})
        self.policy(True)
        wait("agent", self.connected)

    @staticmethod
    def server(name, network, data, mounts, replicas):
        """A server that is called "server" in network."""
        env = {"PLATYPUS_EXTERNAL_ADDR": "server:9443", "PLATYPUS_LISTEN": "0.0.0.0:9443", "PLATYPUS_DATA_DIR": "/data", "PLATYPUS_DEV": "1"}
        if replicas:
            env |= CLUSTER | {"PLATYPUS_REPLICA_ID": name, "PLATYPUS_REPLICA_ADVERTISE": f"{name}:9444"}
            pathlib.Path(data).mkdir(exist_ok=True)
        if replicas and name == "pfwd-server":
            docker("run", "-d", "--name", "pfwd-postgres", "--network", "pfwd-back", "-e", "POSTGRES_PASSWORD=test", "postgres:16")
            docker("run", "-d", "--name", "pfwd-minio", "--network", "pfwd-back", "--entrypoint", "sh", MINIO, "-c",
                   "mkdir -p /data/platypus && exec minio server /data")
            wait("postgres", lambda: "accepting" in docker("exec", "pfwd-postgres", "pg_isready", "-h", "127.0.0.1", check=False))
        docker("create", "--name", name, "--network", network, "--network-alias", "server", "-p", "127.0.0.1::9443", *mounts,
               *(a for k, v in env.items() for a in ("-e", f"{k}={v}")), "-v", f"{data}:/data", IMAGE, "/build/platypus-server")
        docker("network", "connect", "pfwd-back", name)
        docker("start", name)

    def connected(self):
        try:
            return self.call("POST", f"/projects/{self.project}/tunnels", {"host": self.host, "mode": "ports"})
        except urllib.error.HTTPError:
            return None  # not yet

    def up(self):
        port = docker("port", "pfwd-server", "9443").rsplit(":", 1)[1]
        self.base = f"https://127.0.0.1:{port}/api/v1"
        try:
            self.call("GET", "/projects")
        except urllib.error.HTTPError:
            pass
        return True

    def call(self, method, path, body=None, token=None, confirmation=""):
        req = urllib.request.Request(self.base + path, method=method, data=None if body is None else json.dumps(body).encode())
        req.add_header("Content-Type", "application/json")
        if token := token or self.token:
            req.add_header("Authorization", "Bearer " + token)
        if confirmation:
            req.add_header("X-Platypus-Confirmation", confirmation)
        ctx = ssl._create_unverified_context()
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=ctx))
        try:
            with opener.open(req, timeout=30) as r:
                data = r.read()
        except urllib.error.HTTPError as e:
            if token and e.code != 404:
                print(f"    {method} {path}: {e.code} {e.read().decode()}")
            raise
        return json.loads(data) if data else None

    def hosts(self):
        return self.call("GET", f"/projects/{self.project}/hosts")["hosts"]

    def policy(self, enabled, targets=("db.internal:80,9001,9002",)):
        self.call("PUT", f"/projects/{self.project}/tunnel_policy", {"enabled": enabled, "targets": list(targets)})

    def operator(self, name):
        """A new operator with an access token; returns the user's id and
        session, and the token with its id."""
        confirmation = self.call("POST", "/account/confirm", {"account_password": "correct horse 42"})["confirmation"]
        user = self.call("POST", "/users", {"username": name, "password": "correct horse 42", "role": "viewer"}, None, confirmation)["id"]
        self.call("POST", f"/projects/{self.project}/members", {"user_id": user, "role": "operator"}, None, confirmation)
        session = self.call("POST", "/auth/login", {"username": name, "password": "correct horse 42"})
        session, confirmation = session["session_token"], session["confirmation"]
        pat = self.call("POST", "/account/pat", {"name": "t", "scopes": ["tunnels:open"], "ttl_seconds": 3600}, session, confirmation)
        return user, session, pat["token"], pat["token_id"]


class Client:
    """A running CLI, with everything that it says and when. It signs in with
    an access token, or with a code of the web UI."""

    def __init__(self, p, *args, token="", code=""):
        self.lines = []
        sign_in = [] if code else ["--project", p.project, "--host", p.host]
        self.p = subprocess.Popen(
            ["docker", "exec", "-i", "-e", f"PLATYPUS_TOKEN={token}", "pfwd-client", "/build/platypus-cli", "forward", "--server", "https://server:9443",
             "--ca", "/ca.pem", *sign_in, *args],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        self.p.stdin.write(code + "\n")
        self.p.stdin.flush()
        threading.Thread(target=self.read, daemon=True).start()

    def read(self):
        for line in self.p.stdout:
            self.lines.append((time.time(), line.strip()))

    def find(self, pattern, after=0.0, seconds=90):
        def look():
            return next(((at, m) for at, line in self.lines if at > after and (m := re.search(pattern, line))), None)
        try:
            return wait(pattern, look, seconds)
        except TimeoutError:
            raise TimeoutError(f"no {pattern!r} in {self.lines}") from None

    def stop(self):
        docker("exec", "pfwd-client", "pkill", "-INT", "platypus-cli", check=False)
        self.p.wait(20)


class Flows:
    """A download and an upload through the CLI. ended() says when and how
    the client saw their end."""

    def __init__(self, down, up):
        self.p = [subprocess.Popen(["docker", "exec", "pfwd-client", "python3", "/test/flow.py", way, addr], stdout=subprocess.PIPE, text=True)
                  for way, addr in (("down", down), ("up", up))]
        for p in self.p:
            assert p.stdout.readline().strip() == "flowing"

    def ended(self, since, seconds=120):
        out = []
        for way, p in zip(("download", "upload"), self.p):
            try:
                text, _ = p.communicate(timeout=seconds)
                at, how = text.split(maxsplit=1)
                out.append(f"{way} {how.strip()} after {float(at) - since:.3f} s")
            except subprocess.TimeoutExpired:
                p.kill()
                out.append(f"{way} STILL OPEN after {seconds} s")
        return "; ".join(out)


def start(p, **sign_in):
    c = Client(p, "-L", "0:db.internal:9001", "-L", "0:db.internal:9002", **sign_in)
    down = c.find(r"Forwarding (\S+) to \S+9001")[1][1]
    up = c.find(r"Forwarding (\S+) to \S+9002")[1][1]
    return c, down, up


def case_transfer(p, name):
    """Large files, compared by their hash, alone and in both directions."""
    _, _, token, _ = p.operator(name)
    c = Client(p, "-L", "0:db.internal:80", "-D", "0", token=token)
    addr = c.find(r"Forwarding (\S+) to")[1][1]
    proxy = c.find(r"SOCKS proxy at (\S+)")[1][1]
    direct = docker("exec", "pfwd-client", "curl", "-sS", "-m", "3", "http://db.internal/1", check=False)
    print(f"    the client reaches the target directly: {bool(direct)}")
    for what, args in (("-L", [addr]), ("SOCKS", [addr.replace(addr, "db.internal"), "--proxy", proxy])):
        print(f"    {what}: " + docker("exec", "pfwd-client", "python3", "/test/flow.py", "files", *args))
    print("    SOCKS, wrong password: " + str(subprocess.run(
        ["docker", "exec", "pfwd-client", "curl", "-sS", "--proxy", re.sub(r":[^:@]+@", ":x@", proxy), "http://db.internal/1"],
        capture_output=True, text=True).stderr.strip()))
    c.stop()


def withdrawn(act, by_code=False):
    def case(p, name):
        user, session, token, token_id = p.operator(name)
        sign_in = {"token": token}
        if by_code:
            t = p.call("POST", f"/projects/{p.project}/tunnels", {"host": p.host, "mode": "ports"}, session)
            sign_in = {"code": f"{t['id']}.{t['code']}"}
        c, down, up = start(p, **sign_in)
        flows = Flows(down, up)
        time.sleep(1)
        since = time.time()
        act(p, user, session, token_id)
        print(f"    the change took {time.time() - since:.3f} s; " + flows.ended(since))
        try:
            code = c.p.wait(5)
            print(f"    CLI exit {code}: {c.lines[-1][1]}")
        except subprocess.TimeoutExpired:
            print(f"    CLI goes on; it said: {[line for _, line in c.lines[2:]]}")
            c.stop()
        p.policy(True)
    return case


def broken(cut, mend):
    """Something is cut off for a while; the same CLI must work afterwards."""
    def case(p, name):
        _, _, token, _ = p.operator(name)
        c, down, up = start(p, token=token)
        flows = Flows(down, up)
        time.sleep(1)
        since = time.time()
        cut()
        print("    " + flows.ended(since))
        back = time.time()
        mend()
        try:
            at, _ = c.find("Connected again", after=since)
            Flows(down, up)
            print(f"    works again {at - back:.1f} s after it was mended")
        except TimeoutError as e:
            print(f"    NOT AGAIN: {e}")
        print(f"    CLI: {[f'{at - since:.1f} s: {line}' for at, line in c.lines[2:]]}")
        c.stop()
    return case


def case_silent(p, name):
    """The client's line is dead when its access ends: the target must not
    wait for that."""
    _, session, token, token_id = p.operator(name)
    c, down, up = start(p, token=token)
    flows = Flows(down, up)
    net("disconnect", "pfwd-front", "pfwd-client")()
    time.sleep(3)
    since = time.time()
    p.call("DELETE", f"/account/pat/{token_id}", None, session)

    def ended():
        at = [float(line.split()[0]) - since for line in docker("logs", "pfwd-target").splitlines() if line.endswith("ended")]
        return at if len([t for t in at if t > 0]) >= 2 else None
    print(f"    at the target after {[f'{t:.3f} s' for t in wait('end at the target', ended) if t > 0]}")
    print("    at the client: " + flows.ended(since))
    net("connect", "pfwd-front", "pfwd-client")()
    print(f"    CLI exit {c.p.wait(60)}: {c.lines[-1][1]}")


def end_tunnel(p, *_):
    for t in p.call("GET", f"/projects/{p.project}/tunnels")["tunnels"]:
        p.call("DELETE", f"/projects/{p.project}/tunnels/{t['id']}")


def net(action, network, box):
    return lambda: docker("network", action, *(["--alias", "server"] if box == "pfwd-server" and action == "connect" else []), network, box)


def nothing():
    pass


CASES = {
    "transfer": case_transfer,
    "token revoked": withdrawn(lambda p, _, session, token: p.call("DELETE", f"/account/pat/{token}", None, session)),
    "ended by an admin": withdrawn(end_tunnel),
    "opened with a code, ended by an admin": withdrawn(end_tunnel, by_code=True),
    "opened with a code, signed out": withdrawn(lambda p, _, session, *__: p.call("POST", "/auth/logout", None, session), by_code=True),
    "role without the permission": withdrawn(lambda p, user, *_: p.call("POST", f"/projects/{p.project}/members", {"user_id": user, "role": "viewer"})),
    "removed from the project": withdrawn(lambda p, user, *_: p.call("DELETE", f"/projects/{p.project}/members/{user}")),
    "user deleted": withdrawn(lambda p, user, *_: p.call("DELETE", f"/users/{user}")),
    "turned off in the project": withdrawn(lambda p, *_: p.policy(False)),
    "targets removed": withdrawn(lambda p, *_: p.policy(True, ["db.internal:80"])),
    "token revoked while the client is cut off": case_silent,
    "agent restarts": broken(lambda: docker("restart", "-t", "1", "pfwd-agent"), nothing),
    "agent killed": broken(lambda: docker("kill", "pfwd-agent"), lambda: docker("start", "pfwd-agent")),
    "server restarts": broken(lambda: docker("restart", "-t", "30", "pfwd-server"), nothing),
    "host cut off from the server": broken(net("disconnect", "pfwd-agents", "pfwd-agent"), net("connect", "pfwd-agents", "pfwd-agent")),
    "host hangs": broken(lambda: docker("pause", "pfwd-agent"), lambda: docker("unpause", "pfwd-agent")),
    "client cut off from the server": broken(net("disconnect", "pfwd-front", "pfwd-client"), net("connect", "pfwd-front", "pfwd-client")),
}


def main():
    replicas = "--replicas" in sys.argv
    names = [a for a in sys.argv[1:] if a != "--replicas"] or list(CASES)
    cleanup()
    with tempfile.TemporaryDirectory(prefix="pfwd-") as data:
        try:
            p = Platypus(data, replicas)
            for i, name in enumerate(names):
                print(name, flush=True)
                try:
                    wait("server", p.up)  # a restart changes its port
                    CASES[name](p, f"op{i}")
                except Exception as e:  # noqa: BLE001 - the next case may work
                    print(f"    FAILED: {e!r}")
                sys.stdout.flush()
        except Exception:
            for box in ("pfwd-server", "pfwd-server-2", "pfwd-agent"):
                subprocess.run(["docker", "logs", "--tail", "20", box], stdout=sys.stderr)
            raise
        finally:
            cleanup()


if __name__ == "__main__":
    main()
