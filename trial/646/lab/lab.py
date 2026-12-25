#!/usr/bin/env python3
"""Runs the trial between network namespaces with nftables NAT. Needs root.

  a - natA - [cgn] - wan - natB - b      relay is behind wan, on a slow line

IPv6 cases need a kernel that has it. JOBS says how many run at once.
usage: lab.py BINARY DELAY-BINARY [name ...]
"""
import json, os, signal, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor

BIN, DELAY = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
ENV = dict(os.environ, TRIAL_SECRET="lab")
HAS6 = os.path.exists("/proc/net/if_inet6")
R4, R6 = "198.51.100.2", "2001:db8:5::2"


def sh(cmd, check=True):
    r = subprocess.run(cmd, shell=True, capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(cmd + "\n" + r.stderr)
    return r.stdout


class Net:
    """One set of namespaces. Names start with p, so that several can run at once."""

    def __init__(self, p, a="keep", b="keep", v6="", double=False, relay="5mbit", line="100mbit", delay="10ms",
                 udp_a=True, udp_b=True, timeout=None, open6=False, open_b=False):
        self.p, self.procs = p, []
        for n in ("a", "na", "wan", "nb", "b", "r", "nc", "cgn"):
            sh(f"ip netns del {p}{n}", False)  # of a run that was killed
            sh(f"ip netns add {p}{n}")
            self.ns(n, "ip link set lo up; sysctl -qw net.ipv4.ip_forward=1")
            if HAS6:
                self.ns(n, "sysctl -qw net.ipv6.conf.all.forwarding=1 net.ipv6.conf.default.accept_dad=0")
        six_a, six_b = "a" in v6, "b" in v6
        self.wire("a", "10.0.1.2/24", "na", "10.0.1.1/24", "2001:db8:1::" if six_a else None)
        self.wire("b", "10.0.2.2/24", "nb", "10.0.2.1/24", "2001:db8:2::" if six_b else None)
        self.wire("a", "10.0.3.2/24", "nc", "10.0.3.1/24", None, up=False)  # the other network of a
        if double:
            self.wire("na", "100.64.0.2/24", "cgn", "100.64.0.1/24", None)
            self.wire("cgn", "192.0.2.2/24", "wan", "192.0.2.1/24", None, line)
            self.nat("cgn", "cgn-wan", "192.0.2.2", a)
            self.nat("na", "na-cgn", "100.64.0.2", "keep")
        else:
            self.wire("na", "192.0.2.2/24", "wan", "192.0.2.1/24", "2001:db8:3::" if six_a else None, line)
            self.nat("na", "na-wan", "192.0.2.2", a, udp_a, open6)
        self.wire("nb", "203.0.113.2/24", "wan", "203.0.113.1/24", "2001:db8:4::" if six_b else None, line)
        self.nat("nb", "nb-wan", "203.0.113.2", b, udp_b, open6, open_b)
        self.wire("nc", "192.88.98.2/24", "wan", "192.88.98.1/24", None, line)
        self.nat("nc", "nc-wan", "192.88.98.2", "keep")
        self.wire("r", R4 + "/24", "wan", "198.51.100.1/24", "2001:db8:5::" if HAS6 else None, relay)
        if six_a:
            self.ns("wan", "ip -6 route add 2001:db8:1::/64 via 2001:db8:3::2")
        if six_b:
            self.ns("wan", "ip -6 route add 2001:db8:2::/64 via 2001:db8:4::2")
        if timeout:
            for n in ("na", "nb"):
                self.ns(n, f"sysctl -qw net.netfilter.nf_conntrack_udp_timeout={timeout} net.netfilter.nf_conntrack_udp_timeout_stream={timeout}")
        if delay:
            self.spawn("wan", [DELAY, "hold", delay])
            self.wait_for("wan", "ip link show hold")
            self.ns("wan", "sysctl -qw net.ipv4.conf.all.rp_filter=0 net.ipv4.conf.default.rp_filter=0; ip link set hold up txqueuelen 10000; "
                           "sysctl -qw net.ipv4.conf.hold.rp_filter=0; "
                           "ip route add default dev hold table 9; ip rule add pref 10 iif hold lookup main")
            if HAS6:
                self.ns("wan", "ip -6 route add default dev hold table 9; ip -6 rule add pref 10 iif hold lookup main")
            for i in ("wan-na", "wan-nb", "wan-nc", "wan-r", "wan-cgn"):
                if sh(f"ip netns exec {p}wan ip link show {i}", False):
                    self.ns("wan", f"ip rule add pref 20 iif {i} lookup 9" + (f"; ip -6 rule add pref 20 iif {i} lookup 9" if HAS6 else ""))

    def ns(self, n, cmd, check=True):
        return sh(f"ip netns exec {self.p}{n} sh -ec '{cmd}'", check)

    def wait_for(self, n, cmd):
        for _ in range(100):
            if sh(f"ip netns exec {self.p}{n} {cmd}", False):
                return
            time.sleep(0.05)
        raise RuntimeError("never: " + cmd)

    def wire(self, x, ax, y, ay, six, rate=None, up=True):
        """A cable from x to y; y is the way out for x."""
        p, ix, iy = self.p, f"{x}-{y}", f"{y}-{x}"
        sh(f"ip link add {ix} netns {p}{x} type veth peer name {iy} netns {p}{y}")
        self.ns(x, f"ip addr add {ax} dev {ix}; ip link set {ix} up")
        self.ns(y, f"ip addr add {ay} dev {iy}; ip link set {iy} up")
        if up:
            self.ns(x, f"ip route add default via {ay.split('/')[0]}")
        if six:
            self.ns(x, f"ip addr add {six}2/64 dev {ix} nodad; ip -6 route add default via {six}1")
            self.ns(y, f"ip addr add {six}1/64 dev {iy} nodad")
        if rate:
            for n, i in ((x, ix), (y, iy)):
                self.ns(n, f"tc qdisc add dev {i} root tbf rate {rate} burst 64k latency 100ms")

    def nat(self, n, out, pub, kind, udp=True, open6=False, open_port=False):
        """kind: how the NAT maps UDP. Filtering is by address and port, as Linux does."""
        rules = {
            "keep": "masquerade",                              # same port for all, as home routers on Linux
            "easy": f"udp sport 5000 snat to {pub}:41000",     # another port, the same for all
            # another port for each address
            "address": f"udp sport 5000 ip daddr {R4} snat to {pub}:41001; udp sport 5000 snat to {pub}:41002",
            "random": "meta l4proto udp masquerade fully-random",  # another port for each address and port
            "count": f"meta l4proto udp snat to {pub} : numgen inc mod 2000 map {{ " +
                     ", ".join(f"{i} : {42000 + i}" for i in range(2000)) + " }",
        }
        text = f"""
table ip t {{
  chain pre {{ type nat hook prerouting priority -100;
    {f'iifname "{out}" udp dport 5000 dnat to 10.0.2.2:5000' if open_port else ''}
  }}
  chain post {{ type nat hook postrouting priority 100;
    {rules[kind].replace('; ', chr(10)).replace('udp sport', f'oifname "{out}" udp sport').replace('meta l4proto udp', f'oifname "{out}" meta l4proto udp')}
    oifname "{out}" masquerade
  }}
}}
table inet f {{
  chain through {{ type filter hook forward priority 0;
    {'' if udp else 'meta l4proto udp drop'}
    ct state established,related accept
    {f'iifname "{out}" udp dport 5000 accept' if open_port else ''}
    {'' if open6 else f'iifname "{out}" drop'}
  }}
  chain itself {{ type filter hook input priority 0; iifname "{out}" meta l4proto udp ct state new drop; }}
}}"""
        r = subprocess.run(["ip", "netns", "exec", self.p + n, "nft", "-f", "-"], input=text, text=True, capture_output=True)
        if r.returncode:
            raise RuntimeError(text + r.stderr)

    def spawn(self, n, args, **kw):
        q = subprocess.Popen(["ip", "netns", "exec", self.p + n, *args], env=ENV, text=True, **kw)
        self.procs.append(q)
        return q

    def start(self, host=(), relay=(), relay_addr=f"{R4}:7646"):
        self.logs, self.programs = {}, {}
        # The relay listens on both families only if somebody uses IPv6.
        for n, args in (("r", ["relay", "-relay", ":7646", *relay]), ("b", ["host", "-relay", relay_addr, "-port", "5000", *host])):
            self.logs[n] = open(f"/tmp/lab-{self.p}{n}.log", "w+")
            self.programs[n] = self.spawn(n, [BIN, *args], stdout=self.logs[n], stderr=subprocess.STDOUT)
            time.sleep(0.4)
        self.until("r", "host online")
        self.relay_addr = relay_addr

    def log(self, n):
        out = []
        for line in open(self.logs[n].name):
            try:
                out.append(json.loads(line))
            except ValueError:
                out.append({"event": "text", "text": line.strip()})
        return out

    def until(self, n, event, wait=8):
        end = time.time() + wait
        while time.time() < end:
            if any(e["event"] == event for e in self.log(n)):
                return
            time.sleep(0.05)
        raise RuntimeError(f"no '{event}': {self.log(n)}")

    def client(self, *args, wait=100, at=None):
        q = self.spawn("a", [BIN, "client", "-relay", self.relay_addr, "-port", "5000", *args], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        if at:
            time.sleep(at[0])
            at[1]()
        out, _ = q.communicate(timeout=wait)
        return [json.loads(l) if l.startswith("{") else {"event": "text", "text": l} for l in out.splitlines()]

    def close(self):
        for q in self.procs:
            if q.poll() is None:
                q.send_signal(signal.SIGTERM)
        for q in self.procs:
            try:
                q.wait(5)
            except subprocess.TimeoutExpired:
                q.kill()
        for n in ("a", "na", "wan", "nb", "b", "r", "nc", "cgn"):
            sh(f"ip netns del {self.p}{n}", False)


def one(events, name):
    return next((e for e in events if e["event"] == name), {})


def pair(p, label, runs=10, size=3 << 20, host=(), args=(), relay_addr=f"{R4}:7646", **net):
    """Copies a little a few times: does it go direct, and how soon?"""
    n = Net(p, **net)
    try:
        n.start(host=host, relay_addr=relay_addr)
        ready, punched, first, way, why = [], [], [], set(), set()
        for _ in range(runs):
            ev = n.client("-size", str(size), *args)
            d = one(ev, "direct")
            first.append(one(ev, "bytes come").get("ms"))
            if not one(ev, "done"):
                why.add("COPY FAILED " + json.dumps(ev[-3:]))
            if d:
                ready.append(d["ready_ms"]); punched.append(d["punched_ms"]); way.add(d["way"])
            else:
                why.add(one(ev, "no direct connection").get("why", "?"))
            time.sleep(0.3)
            for r in ("na", "nb", "cgn"):  # or the NATs remember the run before
                n.ns(r, "conntrack -D -p udp 2>/dev/null", False)
        return {"label": label, "direct": f"{len(ready)}/{runs}", "punched": punched, "ready": ready, "first_byte": first, "way": sorted(way), "why": sorted(why)}
    finally:
        n.close()


KINDS = ("keep", "easy", "address", "count", "random")
CASES = {}
for i, x in enumerate(KINDS):
    for y in KINDS[i:]:
        CASES[f"{x}+{y}"] = dict(a=x, b=y)
CASES.update({
    "many random+keep": dict(a="random", b="keep", args=("-many", "-wait", "12s", "-settle"), host=("-many", "-wait", "12s"), size=1 << 20),
    "many keep+random": dict(a="keep", b="random", args=("-many", "-wait", "12s", "-settle"), host=("-many", "-wait", "12s"), size=1 << 20),
    "open port random": dict(a="random", b="keep", open_b=True),
    "double keep+keep": dict(double=True),
    "double random+keep": dict(a="random", double=True),
    "udp blocked": dict(udp_b=False),
    "ipv6 both": dict(v6="ab", a="random", b="random", relay_addr=f"[{R6}]:7646"),
    "ipv6 both; relay ipv4": dict(v6="ab", a="random", b="random"),
    "ipv6 one": dict(v6="a", a="random", b="random"),
})

if __name__ == "__main__":
    names = sys.argv[3:] or list(CASES)
    with ThreadPoolExecutor(int(os.environ.get("JOBS", 4))) as ex:
        jobs = [ex.submit(pair, f"t{i}", name, **CASES[name]) for i, name in enumerate(names)]
        for j in jobs:
            try:
                print(json.dumps(j.result()), flush=True)
            except Exception as e:
                print("ERROR", e, flush=True)
