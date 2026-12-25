#!/usr/bin/env python3
"""platypus-cli cp through the networks of networks.py, with the real server and
agent. usage: product.py DIRECTORY LINE-BINARY OUT.jsonl [part of a name]

DIRECTORY has platypus-server, platypus-agent and platypus-cli. For each pair and
each way of the copy it compares cp --no-direct with cp.
"""
import base64, hashlib, json, os, re, secrets, shutil, statistics, subprocess, sys, tempfile, time
from concurrent.futures import ThreadPoolExecutor
from networks import Net, SERVER4

WHERE = SERVER4 + ":9443"
CLEAN = {k: v for k, v in os.environ.items() if not k.startswith("PLATYPUS_") and "proxy" not in k.lower()}


class Product(Net):
    def start(self):
        self.dir = tempfile.mkdtemp(prefix=f"lab-{self.p}-")
        self.log = open(self.dir + "/log", "w+")
        password = secrets.token_hex(16)
        word = lambda: "".join(secrets.choice("abcdefghijklmnopqrstuvwxyz234567") for _ in range(20))
        enroll = f"plt_{word()}.{word()}"
        os.mkdir(self.dir + "/server")
        self.run("s", "platypus-server", env=dict(
            PLATYPUS_EXTERNAL_ADDR=WHERE, PLATYPUS_LISTEN=WHERE, PLATYPUS_METRICS_LISTEN="off", PLATYPUS_DATA_DIR=self.dir + "/server", PLATYPUS_DEV="1",
            PLATYPUS_BOOTSTRAP_ADMIN_USERNAME="admin", PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD=password,
            PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN=enroll, PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_AUTO_APPROVE="1"))
        self.token = None
        self.token = self.until(lambda: self.ask("POST", "/auth/login", {"username": "admin", "password": password}).get("session_token"))
        trust = self.ask("GET", "/install/trust")
        self.ca = self.dir + "/ca.pem"
        open(self.ca, "w").write(trust["tls_ca_pem"])
        self.run("b", "platypus-agent", "--server", WHERE, "--data-dir", self.dir + "/agent", enroll,
                 env=dict(PLATYPUS_SERVER_KEY=trust["server_key"], PLATYPUS_TLS_CA=base64.b64encode(trust["tls_ca_pem"].encode()).decode()))
        self.project = self.until(lambda: self.ask("GET", "/projects").get("projects"))[0]["id"]
        self.host = self.until(lambda: [h for h in self.ask("GET", f"/projects/{self.project}/hosts").get("hosts", []) if h.get("online")])[0]
        # The plugins come over the same line as the copies.
        self.until(lambda: self.ask("GET", f"/projects/{self.project}/hosts/{self.host['id']}/preparation").get("state") in ("done", "failed"))
        self.host = self.host["hostname"]
        self.ask("PUT", "/admin/settings/direct.enabled", {"value": True})
        assert self.ask("PUT", f"/projects/{self.project}/direct_policy", {"enabled": True}) == {"server_enabled": True, "enabled": True}
        open(self.dir + "/small", "w").write("x")
        self.until(lambda: self.cp(self.dir + "/small", self.host + ":" + self.dir + "/small2").returncode == 0)

    def run(self, n, name, *args, env):
        return self.spawn(n, [f"{BIN}/{name}", *args], env={**CLEAN, **env}, cwd=self.dir, stdout=self.log, stderr=subprocess.STDOUT)

    def until(self, what):
        for _ in range(480):
            if v := what():
                return v
            time.sleep(0.25)
        raise RuntimeError(open(self.dir + "/log").read()[-600:])

    def ask(self, method, path, body=None):
        cmd = ["ip", "netns", "exec", self.p + "s", "curl", "-sk", "-m", "20", "-X", method, f"https://{WHERE}/api/v1{path}"]
        if body is not None:
            cmd += ["-H", "Content-Type: application/json", "-d", json.dumps(body)]
        if self.token:
            cmd += ["-H", "Authorization: Bearer " + self.token]
        out = subprocess.run(cmd, capture_output=True, text=True, env=CLEAN).stdout
        try:
            return json.loads(out)
        except ValueError:
            return {}

    def cp(self, *args, at=None):
        q = self.spawn("a", [BIN + "/platypus-cli", "cp", "--force", *args], stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                       env={**CLEAN, "HOME": self.dir, "PLATYPUS_SERVER": "https://" + WHERE, "PLATYPUS_TOKEN": self.token, "PLATYPUS_CA": self.ca, "PLATYPUS_PROJECT": self.project})
        if at:
            time.sleep(at[0])
            at[1](self)
        q.out, _ = q.communicate(timeout=600)
        return q

    def close(self):
        super().close()
        if getattr(self, "dir", None):
            self.log.close()
            shutil.rmtree(self.dir, True)


def sha(path):
    with open(path, "rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def compare(p, name, way, size, runs=2, at=None, **net):
    n = Product(p, LINE, **net)
    try:
        n.start()
        took, failed, said = {"off": [], "try": []}, [], []
        for i in range(runs):
            for kind in ("off", "try") if i % 2 == 0 else ("try", "off"):
                here, there = n.dir + "/here", n.dir + "/there"
                source, target = (there, here) if way == "download" else (here, there)
                with open(source, "wb") as f:
                    f.write(os.urandom(size))
                a = n.host + ":" + there
                began = time.time()
                q = n.cp(*(["--no-direct"] if kind == "off" else []), *((a, here) if way == "download" else (here, a)), at=at)
                took[kind].append(round(time.time() - began, 1))
                if q.returncode or sha(here) != sha(there):
                    failed.append((q.out or "other bytes")[-300:])
                n.forget()
                if at:
                    n.ns("rb", "nft flush chain inet f through", False)
        rows = n.ask("GET", f"/projects/{n.project}/transfers").get("items") or []
        direct = "file.direct" in json.dumps(n.ask("GET", f"/projects/{n.project}/activities?limit=50"))
        off, on = (statistics.median(took[k]) for k in ("off", "try"))
        return {"name": f"{name}, {way}", "size": size, "server_s": took["off"], "try_s": took["try"], "ratio": round(on / off, 3),
                "direct": direct, "states": sorted({r["status"] for r in rows}), "failed": failed}
    finally:
        n.close()


ENDS = (8, lambda n: n.ns("rb", "nft insert rule inet f through meta l4proto udp drop"))
PAIRS = [("home > home", {}), ("cgnat > home", dict(a="cgnat")), ("home > cloud, closed", dict(b="cloud, closed")), ("hotspot > home", dict(a="hotspot")),
         ("office > home", dict(a="office")), ("vpn 1280 > home", dict(a="vpn 1280")), ("same: lan", dict(same="lan")),
         ("loss 1 %, 50 ms", dict(loss=1, delay="25ms")), ("upload of the host as slow as the server", dict(own="5mbit"))]


if __name__ == "__main__":
    BIN, LINE, out = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2]), sys.argv[3]
    part = sys.argv[4] if len(sys.argv) > 4 else ""
    cases = [(f"{n}, {w}", n, w, dict(k, size=size)) for n, k in PAIRS for w, size in (("download", 15_000_000), ("upload", 40_000_000))]
    cases += [(f"UDP ends in the middle, {w}", "UDP ends in the middle", w, dict(size=40_000_000, at=(s, ENDS[1]))) for w, s in (("download", 4), ("upload", 17))]
    cases = [c for c in cases if part in c[0]]
    with ThreadPoolExecutor(int(os.environ.get("JOBS", 3))) as ex, open(out, "a") as f:
        for label, j in [(c[0], ex.submit(compare, f"p{i}", c[1], c[2], **c[3])) for i, c in enumerate(cases)]:
            try:
                row = j.result()
            except Exception as e:
                row = {"name": label, "error": repr(e)[-900:]}
            print(json.dumps(row), file=f, flush=True)
            print(json.dumps(row), flush=True)
