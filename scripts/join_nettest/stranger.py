"""A stranger in the network of new hosts: it answers questions with false
answers, says old true ones again, asks again what others asked, and floods.
What it saw goes to stdout, one JSON a line. Usage: stranger.py false | flood HOST
"""
import json
import os
import socket
import struct
import sys
import threading
import time

GROUP, PORT = "239.255.74.20", 7420


def say(**kw):
    print(json.dumps(kw), flush=True)


def listener(port=PORT):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind(("", port))
    s.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP, struct.pack("4sl", socket.inet_aton(GROUP), socket.INADDR_ANY))
    return s


def accepts():
    """Every TCP connection to this machine is one too many."""
    s = socket.create_server(("", PORT))
    while True:
        c, a = s.accept()
        c.settimeout(5)
        try:
            data = c.recv(4096)
        except OSError:
            data = b""
        say(event="connection", source=a[0], data=data.hex())
        c.close()


def false():
    threading.Thread(target=accepts, daemon=True).start()
    s = listener()
    me = socket.gethostbyname(socket.gethostname())
    old = []  # true answers, if somebody gave us some
    say(event="ready")
    while True:
        q, a = s.recvfrom(2048)
        if a[0] == me:
            continue
        say(event="packet", source=a[0], data=q.hex())
        if not q.startswith(b"platypus+"):
            continue
        port = struct.pack(">H", PORT)
        for mac in (os.urandom(16), bytes(16), q[-16:], q[9:25]):
            s.sendto(b"platypus=" + port + mac, a)
        for answer in old:
            s.sendto(answer, a)
        # The same question, to get a true answer for the next one who asks.
        t = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        t.settimeout(0.5)
        t.sendto(q, (GROUP, PORT))
        try:
            while True:
                b, who = t.recvfrom(2048)
                if b.startswith(b"platypus=") and who[0] != me:
                    old.append(b)
                    say(event="true answer", source=who[0], data=b.hex())
        except TimeoutError:
            pass


def flood(host):
    """Questions, real ones again and made up, and connections, for 60 s."""
    s = listener()
    s.settimeout(0.001)
    real, sent, got, conns, held = [], 0, 0, 0, []
    say(event="ready")
    end = time.time() + 60
    while time.time() < end:
        try:
            q, a = s.recvfrom(2048)
            if q.startswith(b"platypus+") and q not in real:
                real.append(q)
            got += q.startswith(b"platypus=")
        except TimeoutError:
            pass
        for _ in range(50):
            q = real[sent % len(real)] if real and sent % 2 else b"platypus+" + os.urandom(32)
            s.sendto(q, (host, PORT))
            sent += 1
        try:
            held.append(socket.create_connection((host, PORT), 0.05))
            conns += 1
        except OSError:
            pass
        if len(held) > 400:
            held.pop(0).close()
    say(event="flooded", sent=sent, answers=got, connections=conns, real=len(real))


if __name__ == "__main__":
    false() if sys.argv[1] == "false" else flood(sys.argv[2])
