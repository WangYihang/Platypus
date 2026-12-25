#!/usr/bin/env python3
"""Speed, processor time, a mapping that expires, a change of network, the end
of a right. usage: extra.py BINARY DELAY-BINARY [speed|cpu|idle|move|revoke ...]"""
import json, re, sys, threading, time
from lab import Net, one, sh, R4


def names(ev):
    return [(e["ms"], e["event"], e.get("way") or e.get("why") or e.get("error") or "") for e in ev]


def speed():
    """The same copy only through the relay, and with the direct way."""
    out = []
    for line in ("50mbit", "100mbit"):
        n = Net("sp", line=line)
        try:
            n.start()
            for args in (("-size", "8000000", "-off"), ("-size", "100000000",)):
                out.append(dict(one(n.client(*args), "done"), line=line, args=args))
        finally:
            n.close()
    return out


def cpu():
    """No limits and no delay: what does a gigabyte cost each side?"""
    out = []
    n = Net("cp", line=None, relay=None, delay=None)
    try:
        n.start()
        for args in (("-off",), ("-settle",)):
            for _ in range(3):
                b = host_cpu(n)
                r = one(n.client("-size", "1000000000", *args), "done")
                time.sleep(0.2)
                out.append({"args": args, "client_cpu_ms": r["cpu_ms"], "host_cpu_ms": host_cpu(n) - b, "took_ms": r["took_ms"]})
    finally:
        n.close()
    return out


def host_cpu(n):
    pid = n.programs["b"].pid  # "ip netns exec" becomes the program
    f = open(f"/proc/{pid}/stat").read().rsplit(")", 1)[1].split()
    return (int(f[11]) + int(f[12])) * 10


def idle():
    """NATs forget UDP after 10 s; the copy goes on after 25 s without a byte."""
    out = []
    for keep in ("5s", "0s"):
        n = Net("id" + keep[0], timeout=10)
        try:
            n.start(host=("-keepalive", keep))
            ev = n.client("-size", "2000000", "-settle", "-idle", "25s", "-keepalive", keep)
            out.append({"keepalive": keep, "events": names(ev), "done": [e for e in ev if e["event"] == "done"]})
        finally:
            n.close()
    return out


def move():
    """The client goes to another network in the middle; then the host does."""
    out = []
    n = Net("mv")
    try:
        n.start()
        ev = n.client("-size", "60000000", at=(2, lambda: n.ns("a", "ip link set a-na down; ip route replace default via 10.0.3.1")))
        out.append({"who": "client", "events": names(ev), "done": one(ev, "done")})
    finally:
        n.close()
    n = Net("mh")
    try:
        n.start()
        # The host gets another public address and port: its NAT is new.
        def other():
            n.ns("nb", "ip addr add 203.0.113.9/24 dev nb-wan; nft flush table ip t; "
                       "nft add rule ip t post oifname nb-wan snat to 203.0.113.9; conntrack -F 2>/dev/null; true")
        ev = n.client("-size", "60000000", at=(2, other))
        out.append({"who": "host", "events": names(ev), "done": one(ev, "done")})
    finally:
        n.close()
    return out


def revoke():
    """The relay ends the right after 2 s, and the client does not listen.
    Then the relay is killed, and the host may go on for 3 s."""
    out = []
    n = Net("rv")
    try:
        n.start(relay=("-revoke", "2s"))
        ev = n.client("-size", "60000000", "-deaf")
        t = {e["event"]: e["ms"] for e in n.log("r") if e.get("what") == "revoked"}
        out.append({"case": "revoked", "relay": [e for e in n.log("r") if e["event"] == "log"][:6],
                    "host": [e for e in n.log("b") if e["event"] in ("direct", "direct connection ended", "sent")][:4], "client": names(ev)[:6]})
    finally:
        n.close()
    n = Net("rl")
    try:
        n.start(host=("-lease", "3s"))
        q = threading.Thread(target=lambda: out.append({"client": names(safe(n))[:8]}))
        q.start()
        time.sleep(1.5)
        n.programs["r"].kill()  # the relay
        time.sleep(7)
        out.append({"case": "relay killed", "host": [e for e in n.log("b") if e["event"] != "relay lost"] + [e for e in n.log("b") if e["event"] == "relay lost"][:1]})
        n.procs[-1].kill()
        q.join(10)
    finally:
        n.close()
    return out


def safe(n):
    return n.client("-size", "200000000", "-settle", "-deaf")


if __name__ == "__main__":
    for name in sys.argv[3:] or ["speed", "cpu", "idle", "move", "revoke"]:
        for row in globals()[name]():
            print(json.dumps({"test": name, **row}), flush=True)
