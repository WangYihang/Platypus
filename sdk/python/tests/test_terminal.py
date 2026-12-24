"""Host.terminal, against a server that follows sdk/terminals.json, as every
client has to."""

import base64
import json
import socket
import threading
import time
from collections.abc import Callable, Iterator
from contextlib import contextmanager
from http import HTTPStatus
from pathlib import Path
from typing import Any

import pytest
from websockets.client import ClientProtocol
from websockets.exceptions import InvalidStatus
from websockets.http11 import Request, Response
from websockets.sync.server import ServerConnection, serve
from websockets.typing import Subprotocol
from websockets.uri import parse_uri

from platypus_client import Client, Host, errors
from platypus_client.terminal import _Connection

from test_calls import host as host_of

CASES = json.loads((Path(__file__).resolve().parents[2] / "terminals.json").read_text())


@contextmanager
def listening(shell: Callable[[ServerConnection], None], refuse: dict[str, Any] | None = None, timeout: float = 5) -> Iterator[Host]:
    """A host behind a server that runs shell as its end of a terminal, or refuses it."""

    def answer(ws: ServerConnection, r: Request) -> Response | None:
        assert r.path.partition("?")[0] == "/api/v1/projects/p1/agents/a1/terminal/ws"
        assert r.headers["Authorization"] == "Bearer pat_x"
        if not refuse:
            return None
        return ws.respond(HTTPStatus(refuse["status"]), json.dumps(refuse["body"]))

    with serve(shell, "127.0.0.1", 0, process_request=answer, subprotocols=[Subprotocol("tty")], close_timeout=0.1) as server:
        thread = threading.Thread(target=server.serve_forever)
        thread.start()
        client = Client(f"http://127.0.0.1:{server.socket.getsockname()[1]}", "pat_x", timeout=timeout)
        client._project_id = "p1"
        yield host_of(client)
    thread.join()


def follow(ws: ServerConnection, steps: list[dict[str, Any]]) -> None:
    def get(kind: bytes) -> bytes:
        message = ws.recv(timeout=5, decode=False)
        assert message[:1] == kind, message[:100]
        return message[1:]

    for s in steps:
        if "size" in s:
            assert json.loads(get(b"1")) == dict(zip(("columns", "rows"), s["size"]))
        if "cancel" in s:
            assert json.loads(get(b"2")) == {"type": "cancel", "id": s["cancel"]}
        if "typed" in s:
            want, got = s["typed"].encode() * s.get("times", 1), b""
            while len(got) < len(want):
                got += get(b"0")
            assert got == want
        if "say" in s:
            ws.send(s["say"].encode())
        if "say_base64" in s:
            ws.send(base64.b64decode(s["say_base64"]))
        if "close" in s:
            ws.close(s["close"], s["reason"])
        if "break" in s:
            ws.close_socket()


@pytest.mark.parametrize("case", CASES, ids=[c["name"] for c in CASES])
def test_terminal(case: dict[str, Any]) -> None:
    failed: list[BaseException] = []
    asked: list[str] = []

    def shell(ws: ServerConnection) -> None:
        try:
            assert ws.request
            asked.append(ws.request.path.partition("?")[2])
            follow(ws, case["server"])
        except BaseException as e:
            failed.append(e)

    output, error = "", None
    with listening(shell, case.get("refuse")) as host:
        try:
            with host.terminal(80, 24, **case.get("args", {})) as terminal:
                assert terminal.shell == case.get("shell", terminal.shell)
                for s in case["client"]:
                    if "write" in s:
                        terminal.write(s["write"] * s.get("times", 1))
                    if "resize" in s:
                        terminal.resize(*s["resize"])
                    while "read" in s and s["read"] not in output:
                        output += terminal.read()
                for text in terminal:
                    output += text
                assert terminal.exit_code == case["exit_code"]
                assert terminal.read() == ""
        except errors.PlatypusError as e:
            error = e
    assert not failed
    assert asked == ([] if "refuse" in case else [case.get("query", "")])
    assert output == case.get("output", "")
    match case.get("error"):
        case None:
            assert error is None, error
        case "ended":
            assert isinstance(error, errors.TerminalError)
            assert (error.code, error.reason) == (case["code"], case["reason"])
        case "connection":
            assert isinstance(error, errors.ConnectionFailed)
        case code:
            assert isinstance(error, errors.ApiError)
            assert (error.status, error.code or "") == (case["refuse"]["status"], code)


def test_a_program_that_does_not_read_stops_the_server_and_loses_nothing() -> None:
    total, size, sent = 200, 256 << 10, []

    def shell(ws: ServerConnection) -> None:
        ws.recv()
        ws.send(b"4sh")
        for _ in range(total):
            ws.send(b"0" * size)
            sent.append(1)
        ws.close(1000, "exit:0")

    with listening(shell) as host, host.terminal(80, 24) as terminal:
        time.sleep(0.3)
        assert len(sent) < total, "all of it is in the memory of the program"
        assert sum(map(len, terminal)) == total * (size - 1)


def test_close() -> None:
    ended = threading.Event()

    def shell(ws: ServerConnection) -> None:
        follow(ws, [{"size": [80, 24]}, {"say": "4sh"}])
        for _ in ws:
            pass
        ended.set()

    with listening(shell) as host:
        with host.terminal(80, 24) as terminal:
            pass
        assert ended.wait(5)
        with pytest.raises(errors.ConnectionFailed):
            terminal.write("a")
        with pytest.raises(errors.ConnectionFailed):
            terminal.read()


def test_reads_only_after_the_request() -> None:
    """Fails too when websockets no longer calls what _Connection overrides."""
    order: list[str] = []

    class Recorded(socket.socket):
        def sendall(self, *args: Any) -> None:
            time.sleep(0.05)  # the thread that reads would be first
            order.append("sent")
            super().sendall(*args)

        def recv(self, *args: Any) -> bytes:
            order.append("read")
            return super().recv(*args)

    ours, theirs = socket.socketpair()
    with theirs, Recorded(fileno=ours.detach()) as sock:
        theirs.sendall(b"HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n")  # is there before the request
        connection = _Connection(sock, ClientProtocol(parse_uri("ws://platypus.test/")))
        with pytest.raises(InvalidStatus):
            connection.handshake(timeout=5)
        connection.close_socket()
        connection.recv_events_thread.join(5)
    assert order[:2] == ["sent", "read"]


def test_closed_before_the_request() -> None:
    ours, theirs = socket.socketpair()
    with theirs:
        connection = _Connection(ours, ClientProtocol(parse_uri("ws://platypus.test/")))
        connection.close_socket()
        connection.recv_events_thread.join(5)
        assert not connection.recv_events_thread.is_alive()
