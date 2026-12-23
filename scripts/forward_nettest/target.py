"""The target in the host's network: files on 80, endless bytes from 9001,
and 9002 takes as many as come."""
import hashlib
import http.server
import socket
import threading
import time

BLOCK = bytes(range(256)) * 4096  # 1 MiB


class Files(http.server.BaseHTTPRequestHandler):
    def do_GET(self):  # /N: N MiB
        n = int(self.path[1:])
        self.send_response(200)
        self.send_header("Content-Length", str(n * len(BLOCK)))
        self.end_headers()
        for _ in range(n):
            self.wfile.write(BLOCK)

    def do_POST(self):  # answers with the hash of what came
        left, h = int(self.headers["Content-Length"]), hashlib.sha256()
        while left and (b := self.rfile.read(min(left, 1 << 20))):
            h.update(b)
            left -= len(b)
        self.send_response(200)
        self.end_headers()
        self.wfile.write(h.hexdigest().encode())

    def log_message(self, *_):
        pass


def serve(port, f):
    s = socket.create_server(("", port), backlog=100)
    while True:
        threading.Thread(target=run, args=(f, s.accept()[0]), daemon=True).start()


def run(f, c):
    try:
        while f(c):
            pass
    except OSError:
        pass
    print(time.time(), "ended", flush=True)
    c.close()


threading.Thread(target=serve, args=(9001, lambda c: c.send(BLOCK)), daemon=True).start()
threading.Thread(target=serve, args=(9002, lambda c: c.recv(1 << 20)), daemon=True).start()
http.server.ThreadingHTTPServer(("", 80), Files).serve_forever()
