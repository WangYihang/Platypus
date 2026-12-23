"""What the client does with a forwarded port.

flow.py down|up ADDR       until it breaks; prints when, and how
flow.py files HOST [ARG…]  512 MiB each way with curl, then both at once
"""
import hashlib
import socket
import subprocess
import sys
import threading
import time

BLOCK = bytes(range(256)) * 4096
MIB = 512


def flow(way, addr):
    host, port = addr.rsplit(":", 1)
    c = socket.create_connection((host, int(port)))
    moved, said = 0, False
    try:
        while n := len(c.recv(1 << 20)) if way == "down" else c.send(BLOCK):
            moved += n
            if not said and moved > 4 << 20:
                print("flowing", flush=True)
                said = True
        how = "ENDED LIKE A FINISHED ONE"
    except OSError as e:
        how = f"cut ({e.strerror})"
    print(time.time(), how)


def files(host, *args):
    want = hashlib.sha256(BLOCK * MIB).hexdigest()
    curl = ["curl", "-sS", "--noproxy", "", *args]
    with open("/tmp/up", "wb") as f:
        for _ in range(MIB):
            f.write(BLOCK)

    def down():
        p = subprocess.Popen([*curl, f"http://{host}/{MIB}"], stdout=subprocess.PIPE)
        h = hashlib.sha256()
        while b := p.stdout.read(1 << 20):
            h.update(b)
        return p.wait() == 0 and h.hexdigest() == want

    def up():
        r = subprocess.run([*curl, "-H", "Expect:", "--data-binary", "@/tmp/up", f"http://{host}/"], capture_output=True, text=True)
        return r.stdout == want

    def timed(what, *fs):
        ok, start = [], time.time()
        ts = [threading.Thread(target=lambda f=f: ok.append(f())) for f in fs]
        for t in ts:
            t.start()
        for t in ts:
            t.join()
        rate = MIB * len(fs) / (time.time() - start)
        return f"{what} {'right' if ok == [True] * len(fs) else 'WRONG'}, {rate:.0f} MiB/s"

    print("; ".join([timed("download", down), timed("upload", up), timed("both", down, up)]))


if sys.argv[1] == "files":
    files(*sys.argv[2:])
else:
    flow(*sys.argv[1:])
