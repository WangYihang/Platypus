#!/usr/bin/env python3
"""Networks that people have, made of namespaces with nftables on one Linux.
Needs root, and for IPv6 a kernel that has it.

    a side - [its router] - [its carrier] - wan - [carrier] - [router] - other side
                                             |
                                          server, on a slow line

A side is one of SIDES. "same" says what the two share. All ways through wan
are held up by the program line, so there and back takes 2 * delay.
"""
import os, signal, subprocess, time

HAS6 = os.path.exists("/proc/net/if_inet6")
SERVER4, SERVER6 = "198.51.100.2", "2001:db8:5::2"
# How TCP, the server's way, shares lines: cubic is what most systems have, bbr
# is better on lines that lose packets. Must be in net.ipv4.tcp_allowed_congestion_control.
TCP = os.environ.get("TCP") or open("/proc/sys/net/ipv4/tcp_congestion_control").read().strip()
PORT = 5000  # the UDP port of the host, for cloud-open

# nat: how the outermost NAT maps UDP. All refuse strangers, but for "open".
SIDES = {
    "home":        dict(nat="keep"),                    # a router on Linux: the same port outside
    "home, other port": dict(nat="easy"),               # one other port for all targets
    "cgnat":       dict(nat="easy", inner="keep"),      # a router behind the NAT of the carrier
    "cgnat, hard": dict(nat="random", inner="keep"),
    "hotspot":     dict(nat="random"),                  # a phone: any port, another for each target
    "office":      dict(nat="keep", udp="none"),
    "office, 53 and 443": dict(nat="keep", udp="53, 443"),
    "cloud, closed": dict(nat="keep"),                  # 1:1, only answers get in
    "cloud, open": dict(nat="keep", open=True),         # UDP 5000 is open
    "vpn 1400":    dict(nat="keep", mtu=1400),
    "vpn 1280":    dict(nat="keep", mtu=1280),
    "vpn 1200":    dict(nat="keep", mtu=1200),
    "ipv6":        dict(nat="random", v6=True),         # and an IPv4 that does not help
}


def sh(cmd, check=True):
    r = subprocess.run(cmd, shell=True, capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(cmd + "\n" + r.stderr)
    return r.stdout


class Net:
    """p starts all names, so that several can run at once. a and b are of
    SIDES. same: None, "lan" (one router for both), "cgnat" (one carrier, which
    passes packets between them) or "cgnat, no hairpin"."""

    NAMES = ("a", "ra", "ca", "b", "rb", "cb", "a2", "wan", "s", "x")

    def __init__(self, p, line, a="home", b="home", same=None, server="5mbit", own="50mbit", delay="10ms",
                 jitter=None, loss=None, udp=None, forget=None):
        self.p, self.procs = p, []
        self.remove()
        for n in self.NAMES:
            sh(f"ip netns add {p}{n}")
            self.ns(n, f"ip link set lo up; sysctl -qw net.ipv4.ip_forward=1 net.ipv4.tcp_congestion_control={TCP}")
            if HAS6:
                self.ns(n, "sysctl -qw net.ipv6.conf.all.forwarding=1 net.ipv6.conf.default.accept_dad=0")
        self.outer = []  # the links into wan
        self.wire("s", SERVER4 + "/24", "wan", "198.51.100.1/24", "2001:db8:5::" if HAS6 else None, server)
        if same == "lan":
            self.lan(own)
        elif same:
            self.one_carrier(own, "no" not in same)
        else:
            self.side("a", SIDES[a], 1, "192.0.2", own)
            self.side("b", SIDES[b], 2, "203.0.113", own)
        # The other network of a, for a change in the middle.
        self.wire("a", "10.0.3.2/24", "a2", "10.0.3.1/24", None, up=False)
        self.wire("a2", "192.88.98.2/24", "wan", "192.88.98.1/24", None, own)
        self.nat("a2", "a2-wan", "192.88.98.2", {"nat": "keep"})
        if forget:
            for n in ("ra", "rb", "ca", "cb"):
                self.ns(n, f"sysctl -qw net.netfilter.nf_conntrack_udp_timeout={forget} net.netfilter.nf_conntrack_udp_timeout_stream={forget}", False)
        self.hold(line, delay, jitter, loss, udp)

    def side(self, x, k, i, net, own):
        """x: "a" or "b"."""
        r, c, six = "r" + x, "c" + x, k.get("v6")
        self.wire(x, f"10.0.{i}.2/24", r, f"10.0.{i}.1/24", f"2001:db8:{i}::" if six else None)
        if "mtu" in k:
            self.ns(x, f"ip link set {x}-{r} mtu {k['mtu']}")
            self.ns(r, f"ip link set {r}-{x} mtu {k['mtu']}")
        out = r
        if "inner" in k:
            out = c
            self.wire(r, f"100.64.{i}.2/24", c, f"100.64.{i}.1/24", None)
            self.nat(r, f"{r}-{c}", f"100.64.{i}.2", {"nat": k["inner"]})
        self.wire(out, f"{net}.2/24", "wan", f"{net}.1/24", f"2001:db8:{i}{i}::" if six else None, own)
        self.nat(out, f"{out}-wan", f"{net}.2", k, f"10.0.{i}.2")
        if six:
            self.ns("wan", f"ip -6 route add 2001:db8:{i}::/64 via 2001:db8:{i}{i}::2")

    def lan(self, own):
        """a and b on a switch, which is a bridge in x."""
        self.ns("x", "ip link add name br0 type bridge; ip link set br0 up")
        for n, i in (("a", 2), ("b", 3), ("ra", 1)):
            sh(f"ip link add {n}-x netns {self.p}{n} type veth peer name x-{n} netns {self.p}x")
            self.ns(n, f"ip addr add 10.0.1.{i}/24 dev {n}-x; ip link set {n}-x up")
            self.ns("x", f"ip link set x-{n} master br0 up")
            if i > 1:
                self.ns(n, "ip route add default via 10.0.1.1")
        self.wire("ra", "192.0.2.2/24", "wan", "192.0.2.1/24", None, own)
        self.nat("ra", "ra-wan", "192.0.2.2", SIDES["home"])

    def one_carrier(self, own, hairpin):
        for x, i in (("a", 1), ("b", 2)):
            self.wire(x, f"10.0.{i}.2/24", "r" + x, f"10.0.{i}.1/24", None)
            self.wire("r" + x, f"100.64.{i}.2/24", "ca", f"100.64.{i}.1/24", None, own)
            self.nat("r" + x, f"r{x}-ca", f"100.64.{i}.2", {"nat": "keep"})
        self.wire("ca", "192.0.2.2/24", "wan", "192.0.2.1/24", None, "1gbit")
        # The customers may not reach each other but by the public address.
        rules = "chain post { type nat hook postrouting priority 100; " \
                "ip saddr 100.64.1.2 udp sport 1024-65535 snat to 192.0.2.2:41000\n" \
                "ip saddr 100.64.2.2 udp sport 1024-65535 snat to 192.0.2.2:42000\n oifname \"ca-wan\" masquerade\n }\n"
        if hairpin:
            rules += "chain pre { type nat hook prerouting priority -100; " \
                     "ip daddr 192.0.2.2 udp dport 41000 dnat to 100.64.1.2:5000\n" \
                     "ip daddr 192.0.2.2 udp dport 42000 dnat to 100.64.2.2:5000\n }\n"
        drop = "" if hairpin else 'iifname {"ca-ra", "ca-rb"} oifname {"ca-ra", "ca-rb"} drop'
        self.nft("ca", f"""table ip t {{ {rules} }}
table inet f {{ chain through {{ type filter hook forward priority 0;
  ct state established,related accept
  ct original ip daddr 100.64.0.0/16 drop
  {drop}
  iifname "ca-wan" drop
 }}
}}
""")

    def nat(self, n, out, pub, k, inside=None):
        """Filters by address and port, as Linux does."""
        rule = {
            "keep": f'oifname "{out}" masquerade',
            "easy": f'oifname "{out}" udp sport {PORT} snat to {pub}:41000\noifname "{out}" masquerade',
            "random": f'oifname "{out}" meta l4proto udp masquerade fully-random\noifname "{out}" masquerade',
        }[k["nat"]]
        udp = {None: "", "none": "meta l4proto udp drop"}.get(k.get("udp"), f'oifname "{out}" udp dport != {{ {k.get("udp")} }} drop')
        opened = k.get("open")
        self.nft(n, f"""
table ip t {{
  chain pre {{ type nat hook prerouting priority -100;
    {f'iifname "{out}" udp dport {PORT} dnat to {inside}:{PORT}' if opened else ''}
  }}
  chain post {{ type nat hook postrouting priority 100;
    {rule}
  }}
}}
table inet f {{
  chain through {{ type filter hook forward priority 0;
    {udp}
    ct state established,related accept
    {f'iifname "{out}" udp dport {PORT} accept' if opened else ''}
    iifname "{out}" drop
  }}
  chain itself {{ type filter hook input priority 0;
    meta l4proto ipv6-icmp accept
    iifname "{out}" meta l4proto udp ct state new drop
  }}
}}""")

    def nft(self, n, text):
        r = subprocess.run(["ip", "netns", "exec", self.p + n, "nft", "-f", "-"], input=text, text=True, capture_output=True)
        if r.returncode:
            raise RuntimeError(text + r.stderr)

    def new_port(self, x="b"):
        """The NAT forgets all, and gives a port that it never gave before."""
        n = "r" + x
        self.ns(n, f'nft insert rule ip t post oifname "{n}-wan" udp sport {PORT} snat to :47000; conntrack -F', False)

    def other_network(self):
        self.ns("a", "ip link set a-ra down; ip route replace default via 10.0.3.1")

    def hold(self, line, delay, jitter, loss, udp):
        args = [line, "-delay", delay]
        for name, v in (("-jitter", jitter), ("-loss", loss), ("-udp", udp)):
            if v is not None:
                args += [name, str(v)]
        self.spawn("wan", args)
        self.wait_for("wan", "ip link show hold")
        self.ns("wan", "sysctl -qw net.ipv4.conf.all.rp_filter=0 net.ipv4.conf.default.rp_filter=0; ip link set hold up txqueuelen 10000; "
                       "sysctl -qw net.ipv4.conf.hold.rp_filter=0; "
                       "ip route add default dev hold table 9; ip rule add pref 10 iif hold lookup main")
        if HAS6:
            self.ns("wan", "ip -6 route add default dev hold table 9; ip -6 rule add pref 10 iif hold lookup main")
        for i in self.outer:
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
        if y == "wan":
            self.outer.append(iy)

    def spawn(self, n, args, **kw):
        q = subprocess.Popen(["ip", "netns", "exec", self.p + n, *args], text=True, **kw)
        self.procs.append(q)
        return q

    def forget(self):
        for n in ("ra", "rb", "ca", "cb", "a2"):
            self.ns(n, "conntrack -D -p udp 2>/dev/null", False)

    def remove(self):
        for n in self.NAMES:
            sh(f"ip netns del {self.p}{n}", False)

    def close(self):
        for q in self.procs:
            if q.poll() is None:
                q.send_signal(signal.SIGTERM)
        for q in self.procs:
            try:
                q.wait(5)
            except subprocess.TimeoutExpired:
                q.kill()
        self.remove()
