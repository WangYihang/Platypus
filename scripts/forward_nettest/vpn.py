#!/usr/bin/env python3
"""forward --vpn (#596) with the real server, agent and CLI on Linux.

    scripts/task build -- go
    sudo python3 scripts/forward_nettest/vpn.py

Three network namespaces: the client reaches only the server, which runs
outside of them, and the inner network 10.0.5.0/24 only the agent. In it is
a web server, and PostgreSQL if it is installed. Needs root and ip; everything
it starts has the prefix pvpn- and is removed at the end.
"""
import base64
import glob
import json
import os
import pathlib
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from run import ROOT, Platypus, wait  # noqa: E402

NOBODY = 65534
INNER, INNER6 = "10.0.5.20", "fd00:5::20"
IPV6 = os.path.exists("/proc/net/if_inet6")
NETWORKS = ["--vpn", "10.0.5.0/24"] + ["--vpn", "fd00:5::/64"] * IPV6
failed = []


def sh(*args, ns=None, check=True, **kw):
    r = subprocess.run([*(["ip", "netns", "exec", f"pvpn-{ns}"] if ns else []), *args], capture_output=True, text=True, **kw)
    if check and r.returncode:
        raise RuntimeError(f"{' '.join(args)}: {r.stderr or r.stdout}")
    return (r.stdout + r.stderr).strip()


def spawn(ns, *args, log, **kw):
    return subprocess.Popen(["ip", "netns", "exec", f"pvpn-{ns}", *args], stdout=log, stderr=log, start_new_session=True, **kw)


def check(what, ok, seen=""):
    print(f"{'ok    ' if ok else 'FAILED'} {what}" + (f": {seen}" if seen else ""), flush=True)
    if not ok:
        failed.append(what)


def cleanup():
    for ns in ("client", "agent", "inner"):
        for pid in sh("ip", "netns", "pids", f"pvpn-{ns}", check=False).split():
            if pid.isdigit():
                os.kill(int(pid), signal.SIGKILL)
        sh("ip", "netns", "del", f"pvpn-{ns}", check=False)
    for card in ("pvpn-c", "pvpn-a"):
        sh("ip", "link", "del", card, check=False)


def networks():
    for ns in ("client", "agent", "inner"):
        sh("ip", "netns", "add", f"pvpn-{ns}")
        sh("ip", "link", "set", "lo", "up", ns=ns)
    for card, ns, net in (("pvpn-c", "client", "10.77.1"), ("pvpn-a", "agent", "10.77.2")):
        sh("ip", "link", "add", card, "type", "veth", "peer", "eth0", "netns", f"pvpn-{ns}")
        sh("ip", "address", "add", f"{net}.1/24", "dev", card)
        sh("ip", "link", "set", card, "up")
        sh("ip", "address", "add", f"{net}.2/24", "dev", "eth0", ns=ns)
        sh("ip", "link", "set", "eth0", "up", ns=ns)
        sh("ip", "route", "add", "default", "via", f"{net}.1", ns=ns)
    sh("ip", "link", "add", "inner", "netns", "pvpn-agent", "type", "veth", "peer", "eth0", "netns", "pvpn-inner")
    for ns, card, n in (("agent", "inner", "1"), ("inner", "eth0", "20")):
        sh("ip", "address", "add", f"10.0.5.{n}/24", "dev", card, ns=ns)
        if IPV6:
            sh("ip", "address", "add", f"fd00:5::{n}/64", "dev", card, "nodad", ns=ns)
        sh("ip", "link", "set", card, "up", ns=ns)


class Namespaces(Platypus):
    def __init__(self, data, log):  # not that of Platypus: it uses Docker
        self.data, self.log, self.token = data, log, None
        self.base = "https://10.77.1.1:19443/api/v1"
        self.start()
        secret = wait("bootstrap secret", lambda: pathlib.Path(data, "bootstrap.secret").read_text().strip())
        self.token = wait("server", lambda: self.call("POST", "/auth/bootstrap", {"secret": secret, "username": "root", "password": "correct horse 42"}))["session_token"]
        self.project = self.call("GET", "/projects")["projects"][0]["id"]
        trust = self.call("GET", "/install/trust")
        self.ca = pathlib.Path(data, "client-ca.pem")
        self.ca.write_text(trust["tls_ca_pem"])
        enroll = self.call("POST", f"/projects/{self.project}/pat-tokens", {"description": "t", "ttl_seconds": 3600, "max_uses": 9})["token"]
        spawn("agent", f"{ROOT}/build/platypus-agent", "--server", "10.77.1.1:19443", "--data-dir", f"{data}/agent", log=log, env=os.environ | {
            "PLATYPUS_SERVER_KEY": trust["server_key"], "PLATYPUS_INSTALL_TOKEN": enroll,
            "PLATYPUS_TLS_CA": base64.b64encode(trust["tls_ca_pem"].encode()).decode()})
        self.host = wait("host", lambda: self.hosts()[0]["id"])
        self.call("POST", f"/projects/{self.project}/hosts/{self.host}/approve")
        self.call("PUT", "/admin/settings/tunnels.enabled", {"value": True})
        self.policy(True, ["10.0.5.0/24:80,5432,5433", "[fd00:5::/64]:80"])
        wait("agent", self.connected)

    def start(self):
        env = os.environ | {"PLATYPUS_EXTERNAL_ADDR": "10.77.1.1:19443", "PLATYPUS_LISTEN": "0.0.0.0:19443", "PLATYPUS_DATA_DIR": self.data, "PLATYPUS_DEV": "1"}
        self.server = subprocess.Popen([f"{ROOT}/build/platypus-server"], env=env, stdout=self.log, stderr=self.log, cwd=self.data)


class CLI:
    """A running CLI in the client's namespace, started as by sudo."""

    def __init__(self, p, token, *args, sudo=True):
        self.out = tempfile.NamedTemporaryFile("r", dir=p.data)
        env = os.environ | {"PLATYPUS_TOKEN": token} | ({"SUDO_UID": str(NOBODY), "SUDO_GID": str(NOBODY)} if sudo else {})
        # exec, so that its process is the CLI and not ip.
        self.p = spawn("client", f"{ROOT}/build/platypus-cli", "forward", "--server", "https://10.77.1.1:19443", "--ca", str(p.ca),
                       "--project", p.project, "--host", p.host, *args, log=open(self.out.name, "w"), env=env)

    def text(self):
        return pathlib.Path(self.out.name).read_text()

    def find(self, pattern):
        try:
            return wait(pattern, lambda: re.search(pattern, self.text()), 30)
        except TimeoutError:
            raise TimeoutError(f"no {pattern!r} in {self.text()!r}") from None

    def ended(self):
        return self.p.wait(15)


def client(*args, **kw):
    return sh(*args, ns="client", check=False, **kw)


def curl(*args):
    return client("curl", "--noproxy", "*", "-gsS", "-m", "20", *args)


def left():
    """What of a card is there: the card, its address and its routes."""
    return client("sh", "-c", "ip -o address; ip route; ip -6 route").count("platypus")


def main():
    if not IPV6:
        print("This system has no IPv6: it is not tried.")
    cleanup()
    with tempfile.TemporaryDirectory(prefix="pvpn-") as data, open(f"{data}/log", "w") as log:
        os.chmod(data, 0o755)
        p = None
        try:
            networks()
            p = Namespaces(data, log)
            _, session, token, token_id = p.operator("op")
            inner(data, log)
            carries(p, token)
            refuses(p, token)
            ends(p, token)
            joins_the_same_network(p, token)
            loses_access(p, token, token_id, session)
        except Exception:
            print(pathlib.Path(data, "log").read_text()[-3000:], file=sys.stderr)
            raise
        finally:
            cleanup()
            if p:
                p.server.kill()
                p.server.wait()
    print(f"{len(failed)} failed")
    sys.exit(bool(failed))


def inner(data, log):
    spawn("inner", "python3", f"{ROOT}/scripts/forward_nettest/target.py", log=log)
    if found := glob.glob("/usr/lib/postgresql/*/bin"):
        db = f"{data}/db"
        os.mkdir(db)
        shutil.chown(db, "postgres")
        sh("runuser", "-u", "postgres", "--", f"{found[-1]}/initdb", "-A", "trust", db)
        pathlib.Path(db, "pg_hba.conf").write_text("host all all 0.0.0.0/0 trust\n")
        spawn("inner", "runuser", "-u", "postgres", "--", f"{found[-1]}/postgres", "-D", db, "-h", INNER, "-k", "", log=log)


def carries(p, token):
    out = curl("-o", "/dev/null", "-w", "%{http_code}", "-m", "2", f"http://{INNER}/1")
    check("without --vpn the client does not reach the network", out.startswith("000"), out)
    c = CLI(p, token, *NETWORKS)
    card = c.find(r"through the network card (\S+)")[1]
    print(c.text().strip())
    status = pathlib.Path(f"/proc/{c.p.pid}/status").read_text()
    ids = re.search(r"Uid:\t(.*)\nGid:\t(.*)", status)
    check("it has given up root", set(ids[1].split() + ids[2].split()) == {str(NOBODY)} and "CapEff:\t0000000000000000" in status, ids[1])
    print(client("ip", "-o", "address", "show", card))
    print(client("ip", "route"))
    for url in [f"http://{INNER}"] + [f"http://[{INNER6}]"] * IPV6:
        check(f"web page at {url}", curl("-o", "/dev/null", "-w", "%{http_code} %{size_download}", f"{url}/1") == f"200 {1 << 20}")
    print("      " + client("python3", f"{ROOT}/scripts/forward_nettest/flow.py", "files", INNER))
    c2 = CLI(p, token, "-L", f"0:{INNER}:80")
    for what, addr in (("--vpn", INNER), ("-L", c2.find(r"Forwarding (\S+) to")[1])):
        start = time.time()
        curl("-o", "/dev/null", f"http://{addr}/200")
        print(f"      200 MiB through {what} with {200 / (time.time() - start):.0f} MiB/s")
    c2.p.kill()
    if glob.glob("/usr/lib/postgresql/*/bin"):
        wait("PostgreSQL", lambda: "42" in client("psql", "-h", INNER, "-U", "postgres", "-Atc", "select 42"), 20)
        check("PostgreSQL", True)
    out = curl("-m", "5", f"http://{INNER}:5433/")
    check("a closed port is refused", "refused" in out or "Connection reset" in out or "Couldn't connect" in out, out)
    start = time.time()
    out = curl(f"http://{INNER}:22/")
    check("a target that the project does not allow", "connect" in out and time.time() - start < 2, out)
    c.find(r"10\.0\.5\.20:22: the project does not allow")
    out = client("ping", "-c", "1", "-W", "1", INNER)
    check("ping has no answer", "100% packet loss" in out)
    out = client("python3", "-c", f"""
import socket
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.settimeout(5); s.connect(("{INNER}", 53)); s.send(b"x")
try: s.recv(1)
except ConnectionRefusedError: print("refused")""")
    check("UDP is refused at once", out == "refused", out)
    many = f"for i in $(seq 100); do curl --noproxy '*' -s -o /dev/null -w '%{{http_code}}\\n' http://{INNER}/1 & done; wait"
    check("100 connections at once", client("sh", "-c", many).split().count("200") == 100)
    c.p.send_signal(signal.SIGINT)
    check("Ctrl+C ends it, and the card is gone", c.ended() == 0 and left() == 0)
    c = CLI(p, token, *NETWORKS, sudo=False)
    c.find("network card")
    check("as root without sudo", curl("-o", "/dev/null", "-w", "%{http_code}", f"http://{INNER}/1") == "200")
    c.p.send_signal(signal.SIGINT)
    c.ended()


def refuses(p, token):
    for what, args, code, words in (
        ("the network of the client", ["10.77.1.0/25"], 1, "overlaps 10.77.1.0/24"),
        ("one around it", ["10.0.0.0/8"], 1, "overlaps 10.77.1.0/24"),
        ("a default route", ["0.0.0.0/0"], 2, "too large"),
    ):
        c = CLI(p, token, "--vpn", *args)
        check(f"refused: {what}", c.ended() == code and words in c.text() and left() == 0, c.text().strip())
    # The server behind the default route: only its address tells.
    sh("ip", "address", "add", "10.88.0.1/32", "dev", "lo")
    try:
        c = CLI(p, token, "--vpn", "10.88.0.0/24", "--server", "https://10.88.0.1:19443")
        check("refused: the address of the server", c.ended() == 1 and "the server's address 10.88.0.1 is in 10.88.0.0/24" in c.text() and left() == 0, c.text().strip())
    finally:
        sh("ip", "address", "del", "10.88.0.1/32", "dev", "lo")
    add_card("wg0", "10.9.0.2/32")
    sh("ip", "route", "add", "10.0.0.0/16", "dev", "wg0", ns="client")
    c = CLI(p, token, *NETWORKS)
    check("refused: a network behind another VPN", c.ended() == 1 and "already reaches 10.0.5.0/24 through wg0" in c.text() and left() == 0, c.text().strip())
    client("ip", "link", "del", "wg0")


def add_card(name, address):
    """Another card of the client, with a network behind it."""
    sh("ip", "link", "add", name, "type", "veth", "peer", "name", f"{name}-peer", ns="client")
    sh("ip", "address", "add", address, "dev", name, ns="client")
    for card in (name, f"{name}-peer"):
        sh("ip", "link", "set", card, "up", ns="client")


def flowing(p, token):
    c = CLI(p, token, *NETWORKS)
    c.find("network card")
    flow = subprocess.Popen(["ip", "netns", "exec", "pvpn-client", "python3", "-c", f"""
import socket
s = socket.create_connection(("{INNER}", 80)); s.sendall(b"GET /100000 HTTP/1.0\\r\\n\\r\\n"); s.recv(1); print("flowing", flush=True)
try:
    while s.recv(1 << 20): pass
    print("finished")
except ConnectionResetError: print("reset")"""], stdout=subprocess.PIPE, text=True)
    assert flow.stdout.readline() == "flowing\n"
    return c, flow


def ends(p, token):
    c, flow = flowing(p, token)
    c.p.send_signal(signal.SIGTERM)
    out = flow.communicate(timeout=20)[0].strip()
    check("the end of the command resets an open connection", out == "reset" and c.ended() == 0 and left() == 0, out)

    c, flow = flowing(p, token)
    c.p.kill()
    c.p.wait()
    check("after kill -9 card, address and routes are gone", left() == 0)
    flow.kill()
    c, flow = flowing(p, token)
    check("and it starts again", True)

    p.policy(True, ["10.0.5.0/24:5432"])
    out = flow.communicate(timeout=20)[0].strip()
    check("targets removed: the connection is reset", out == "reset", out)
    p.policy(True, ["10.0.5.0/24:80"])

    card = c.find(r"through the network card (\S+)")[1]
    client("ip", "link", "del", card)
    check("a card that somebody removes ends the command", c.ended() == 1 and "is gone" in c.text(), c.text().splitlines()[-1])


def joins_the_same_network(p, token):
    c = CLI(p, token, *NETWORKS)
    c.find("network card")
    add_card("wlan0", "10.0.5.77/24")
    p.server.terminate()  # so that it connects again
    p.server.wait()
    p.start()
    check("the same network joined later ends it at the next connection to the server", c.ended() == 1 and "overlaps 10.0.5.0/24" in c.text() and left() == 0,
          c.text().splitlines()[-1])
    client("ip", "link", "del", "wlan0")
    wait("agent", p.connected)


def loses_access(p, token, token_id, session):
    c, flow = flowing(p, token)
    p.call("DELETE", f"/account/pat/{token_id}", None, session)
    out = flow.communicate(timeout=20)[0].strip()
    check("the token revoked", out == "reset" and c.ended() == 1 and left() == 0, c.text().splitlines()[-1])
    # Asked for one by one: each try while the agent was away has a row too.
    def rows(action, outcome):
        return p.call("GET", f"/projects/{p.project}/activities?action={action}&outcome={outcome}")["items"]
    check("the activity log has the network of --vpn", "vpn 10.0.5.0/24" in json.dumps(rows("tunnel.connect", "success")))
    check("and targets, refusals and ends", rows("tunnel.target", "success") and rows("tunnel.close", "success")
          and [a["target_label"] for a in rows("tunnel.target", "denied")] == [f"{INNER}:22"])


if __name__ == "__main__":
    main()
