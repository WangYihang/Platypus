#!/usr/bin/env python3
"""Which pairs of networks go direct, how soon, and does the try ever cost
anything? usage: run.py BINARY LINE-BINARY OUT.jsonl reach|speed|bad [part of a name]

  reach  all pairs, a few short copies: direct or not, and ready when
  speed  the usual pairs, with the server on 5 and on 100 Mbit/s: a copy only
         through the server, and copies that may go direct
  bad    one easy pair on bad lines, the same way
"""
import json, os, statistics, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor
from networks import HAS6, Net, SERVER4, SERVER6, SIDES

ENV = dict(os.environ, TRIAL_SECRET="lab")


class Trial(Net):
    def start(self, host=(), server=SERVER4):
        self.server, self.logs = f"[{server}]:7646" if ":" in server else server + ":7646", {}
        for n, args in (("s", ["relay", "-relay", ":7646"]), ("b", ["host", "-relay", self.server, "-port", "5000", *host])):
            self.logs[n] = open(f"/tmp/lab-{self.p}{n}.log", "w+")
            self.spawn(n, [BIN, *args], stdout=self.logs[n], stderr=subprocess.STDOUT, env=ENV)
            time.sleep(0.4)
        for _ in range(160):
            if "host online" in open(self.logs["s"].name).read():
                return
            time.sleep(0.05)
        raise RuntimeError("the host does not come online")

    def client(self, *args, wait=400, at=None):
        q = self.spawn("a", [BIN, "client", "-relay", self.server, "-port", "5000", *args], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=ENV)
        if at:
            time.sleep(at[0])
            at[1](self)
        out, _ = q.communicate(timeout=wait)
        self.forget()
        return [json.loads(l) if l.startswith("{") else {"event": "text", "text": l} for l in out.splitlines()]


def one(events, name):
    return next((e for e in events if e["event"] == name), {})


def reach(p, name, runs=6, **net):
    n = Trial(p, LINE, **net)
    try:
        n.start()
        ready, why, failed = [], set(), 0
        for _ in range(runs):
            ev = n.client("-size", "300000", "-settle")
            d = one(ev, "direct")
            failed += not one(ev, "done")
            if d:
                ready.append(d["ready_ms"])
                why.add(d["way"])
            else:
                why.add(one(ev, "no direct connection").get("why", "?"))
        return {"name": name, "direct": len(ready), "runs": runs, "ready": ready, "how": sorted(why), "failed": failed}
    finally:
        n.close()


def copies(p, name, size, runs=3, at=None, args=(), **net):
    """Alternates copies through the server with copies that may go direct."""
    n = Trial(p, LINE, **net)
    try:
        n.start()
        took, stories, failed = {"off": [], "try": []}, [], 0
        for _ in range(runs):
            for kind in took:
                ev = n.client("-size", str(size), *(("-off",) if kind == "off" else args), at=at and at[kind == "try"])
                d = one(ev, "done")
                failed += not d or d["bytes"] != size
                if d:
                    took[kind].append(d["took_ms"])
                if kind == "try":
                    stories.append({"direct_part": round(d.get("direct_bytes", 0) / size, 2), "after_ms": d.get("direct_after_ms"), "changes": d.get("changes")})
                if at:  # the net is not as it was
                    n.close()
                    n.__init__(p, LINE, **net)
                    n.start()
        off, on = (statistics.median(took[k]) for k in ("off", "try"))
        return {"name": name, "size": size, "server_ms": took["off"], "try_ms": took["try"], "ratio": round(on / off, 3), "copies": stories, "failed": failed}
    finally:
        n.close()


def reach_cases():
    left = ["home", "home, other port", "cgnat", "cgnat, hard", "hotspot", "office", "office, 53 and 443", "vpn 1400", "vpn 1280", "vpn 1200"]
    right = ["home", "home, other port", "cgnat", "cgnat, hard", "office", "cloud, closed", "cloud, open"]
    cases = [(f"{a} > {b}", dict(a=a, b=b)) for a in left for b in right]
    cases += [("hotspot > hotspot", dict(a="hotspot", b="hotspot"))]
    cases += [(f"same: {s}", dict(same=s)) for s in ("lan", "cgnat", "cgnat, no hairpin")]
    if HAS6:
        cases = [("ipv6 > ipv6", dict(a="ipv6", b="ipv6")), ("ipv6 > hotspot", dict(a="ipv6", b="hotspot")), ("ipv6 > cloud, open", dict(a="ipv6", b="cloud, open"))]
    return [(n, reach, k) for n, k in cases]


USUAL = [("home > home", {}), ("cgnat > home", dict(a="cgnat")), ("home > cgnat", dict(b="cgnat")), ("cgnat > cgnat", dict(a="cgnat", b="cgnat")),
         ("home > cloud, closed", dict(b="cloud, closed")), ("hotspot > cloud, open", dict(a="hotspot", b="cloud, open")),
         ("hotspot > home", dict(a="hotspot")), ("office > home", dict(a="office")), ("vpn 1280 > home", dict(a="vpn 1280")),
         ("vpn 1200 > home", dict(a="vpn 1200")), ("same: lan", dict(same="lan")), ("same: cgnat", dict(same="cgnat")),
         ("same: cgnat, no hairpin", dict(same="cgnat, no hairpin"))]
if HAS6:
    USUAL = [("ipv6 > ipv6", dict(a="ipv6", b="ipv6"))]


def speed_cases():
    return [(f"{n}, server {r}", copies, dict(k, server=f"{r}mbit", size=size)) for r, size in ((5, 12_000_000), (100, 100_000_000)) for n, k in USUAL]


def bad_cases():
    lines = [("loss 1 %, 50 ms", dict(loss=1, delay="25ms")), ("loss 3 %, 50 ms", dict(loss=3, delay="25ms")), ("loss 1 %, 200 ms", dict(loss=1, delay="100ms")),
             ("loss 0, 200 ms", dict(delay="100ms")), ("jitter 30 ms, loss 1 %, 100 ms", dict(jitter="30ms", loss=1, delay="50ms")),
             ("udp at 2 Mbit/s", dict(udp=2)), ("udp at 20 Mbit/s", dict(udp=20)), ("upload of the host as slow as the server", dict(own="5mbit"))]
    out = [(f"{n}, server {r}", copies, dict(k, server=f"{r}mbit", size=size)) for r, size in ((5, 12_000_000), (100, 60_000_000)) for n, k in lines]
    out.append(("NAT forgets after 30 s", copies, dict(forget=30, size=30_000_000, server="5mbit")))
    same = lambda f, s: ((s, f), (s, f))
    for r, size, s in ((5, 30_000_000, 6), (100, 200_000_000, 6)):
        out.append((f"new port in the middle, server {r}", copies, dict(at=same(lambda n: n.new_port(), s), server=f"{r}mbit", size=size)))
        out.append((f"UDP ends in the middle, server {r}", copies, dict(at=same(lambda n: n.ns("rb", "nft insert rule inet f through meta l4proto udp drop"), s), server=f"{r}mbit", size=size)))
        out.append((f"other network in the middle, server {r}", copies, dict(at=same(lambda n: n.other_network(), s), server=f"{r}mbit", size=size)))
    return out


if __name__ == "__main__":
    BIN, LINE, out, what = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2]), sys.argv[3], sys.argv[4]
    part = sys.argv[5] if len(sys.argv) > 5 else ""
    cases = [c for c in {"reach": reach_cases, "speed": speed_cases, "bad": bad_cases}[what]() if part in c[0]]
    with ThreadPoolExecutor(int(os.environ.get("JOBS", 3 if what == "reach" else 1))) as ex, open(out, "a") as f:
        jobs = [(name, ex.submit(fn, f"{what[0]}{i}", name, **k)) for i, (name, fn, k) in enumerate(cases)]
        for name, j in jobs:
            try:
                row = j.result()
            except Exception as e:
                row = {"name": name, "error": str(e)[-300:]}
            print(json.dumps(row), file=f, flush=True)
            print(json.dumps(row), flush=True)
