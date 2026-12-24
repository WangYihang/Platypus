#!/usr/bin/env python3
"""The trial of #645: the real server and agent in containers, and a host
with desktops behind the agent. Prints lab.json for measure.mjs.

    docker build --network host -t rdlab-host scripts/desktop_lab
    (cd desktop/frontend && npx vite build -c vite.proto.config.ts --mode web)
    rm -rf internal/webui/dist/assets; cp -R desktop/frontend/dist-web/. internal/webui/dist/
    CGO_ENABLED=0 go build -o build/ ./cmd/platypus-server ./cmd/platypus-agent ./scripts/desktop_lab/line
    python3 scripts/desktop_lab/lab.py up      # or: down, line 50 5, line 0 0
"""
import base64
import json
import pathlib
import ssl
import subprocess
import sys
import time
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[2]
HERE = ROOT / "scripts/desktop_lab"
OUT = ROOT / "build/lab"
IMAGE = "rdlab-host"
PASSWORD = "correct horse 42"


def docker(*args, check=True):
    r = subprocess.run(["docker", *args], capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(f"docker {' '.join(args)}: {r.stderr}")
    return r.stdout.strip()


def call(base, method, path, body=None, token=None):
    req = urllib.request.Request(base + "/api/v1" + path, method=method, data=None if body is None else json.dumps(body).encode())
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=ssl._create_unverified_context()))
    with opener.open(req, timeout=30) as r:
        data = r.read()
    return json.loads(data) if data else None


def wait(what, f, seconds=60):
    end = time.time() + seconds
    while time.time() < end:
        try:
            if v := f():
                return v
        except (OSError, KeyError, IndexError, RuntimeError):
            pass
        time.sleep(0.2)
    raise TimeoutError(what)


def line(rtt="0", mbit="0"):
    docker("rm", "-f", "rdlab-line", check=False)
    docker("create", "--name", "rdlab-line", "--network", "rdlab-a", "--network-alias", "server", "-p", "127.0.0.1:19444:81", "-v", f"{ROOT}/build:/build:ro",
           IMAGE, "/build/line", "-to", "rdlab-server:9443", "-stats", ":81", "-rtt", f"{rtt}ms", "-mbit", str(mbit))
    docker("network", "connect", "rdlab-s", "rdlab-line")
    docker("start", "rdlab-line")


def down():
    docker("rm", "-f", "-v", "rdlab-host", "rdlab-line", "rdlab-server", check=False)
    docker("network", "rm", "rdlab-a", "rdlab-s", check=False)


def up():
    down()
    OUT.mkdir(parents=True, exist_ok=True)
    docker("network", "create", "rdlab-a")
    docker("network", "create", "rdlab-s")
    build = ["-v", f"{ROOT}/build:/build:ro"]
    docker("run", "-d", "--name", "rdlab-server", "--network", "rdlab-s", "-p", "127.0.0.1:19443:9443", *build,
           "-e", "PLATYPUS_EXTERNAL_ADDR=server:9443", "-e", "PLATYPUS_LISTEN=0.0.0.0:9443", "-e", "PLATYPUS_DATA_DIR=/data", "-e", "PLATYPUS_DEV=1",
           IMAGE, "sh", "-c", "mkdir -p /data && exec /build/platypus-server")
    base = "https://127.0.0.1:19443"
    secret = wait("secret", lambda: docker("exec", "rdlab-server", "cat", "/data/bootstrap.secret"))
    token = wait("server", lambda: call(base, "POST", "/auth/bootstrap", {"secret": secret, "username": "root", "password": PASSWORD}))["session_token"]
    line()
    project = call(base, "GET", "/projects", None, token)["projects"][0]
    trust = call(base, "GET", "/install/trust", None, token)
    enroll = call(base, "POST", f"/projects/{project['id']}/pat-tokens", {"description": "t", "ttl_seconds": 3600, "max_uses": 9}, token)["token"]
    docker("run", "-d", "--name", "rdlab-host", "--hostname", "desk-1", "--network", "rdlab-a", "--shm-size", "512m", *build,
           "-v", f"{HERE}:/lab:ro", "-p", "127.0.0.1:19445:5999",
           "-e", f"PLATYPUS_SERVER_KEY={trust['server_key']}", "-e", "PLATYPUS_TLS_CA=" + base64.b64encode(trust["tls_ca_pem"].encode()).decode(),
           "-e", f"PLATYPUS_INSTALL_TOKEN={enroll}", IMAGE, "sh", "-c",
           "/lab/desktops.sh; /build/line -ws -listen :5999 -to 127.0.0.1:5901 & exec /build/platypus-agent --server server:9443 --data-dir /agent")
    host = wait("host", lambda: call(base, "GET", f"/projects/{project['id']}/hosts", None, token)["hosts"][0])
    call(base, "POST", f"/projects/{project['id']}/hosts/{host['id']}/approve", None, token)
    lab = {"base": base, "token": token, "project": project, "host": host, "password": PASSWORD}
    (OUT / "lab.json").write_text(json.dumps(lab, indent=1))


if __name__ == "__main__":
    {"up": up, "down": down, "line": line}[sys.argv[1]](*sys.argv[2:])
