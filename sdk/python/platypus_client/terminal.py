import codecs
import json
import re
import threading
from collections.abc import Iterator
from typing import Any
from urllib.parse import quote, urlencode

from websockets.exceptions import ConnectionClosed, InvalidStatus, WebSocketException
from websockets.sync.client import ClientConnection, connect
from websockets.typing import Subprotocol

from . import errors
from .api import Api, trust

# The first byte of a message (open_terminal in the API).
DATA = b"0"  # both ways
SIZE = b"1"
TRANSFER = b"2"  # both ways
SHELL = b"4"

CHUNK = 128 << 10  # less than the server takes in one message
PING = 30.0  # seconds


class _Connection(ClientConnection):
    """Reads only once the request is sent. websockets reads in a thread from the
    start, and OpenSSL can lose the request if the server's session tickets are
    read at that moment."""

    def __init__(self, *args: Any, **kwargs: Any) -> None:
        self._may_read = threading.Event()
        super().__init__(*args, **kwargs)

    def recv_events(self) -> None:
        self._may_read.wait()
        super().recv_events()

    def send_data(self) -> None:
        super().send_data()
        self._may_read.set()

    def close_socket(self) -> None:
        self._may_read.set()  # without a request too, or the thread never ends
        super().close_socket()


class Terminal:
    """A shell on a host. Read what it prints with read(), or `for text in
    terminal`; the server waits while nobody does. One thread may read while
    another writes. Use it with `with`, or call close()."""

    shell: str
    """The program that started, such as /bin/bash."""
    exit_code: int | None = None
    """Set once everything is read; -1 if a signal ended the shell."""

    def __init__(self, ws: ClientConnection, columns: int, rows: int) -> None:
        self._ws = ws
        # One character may be in two messages.
        self._decoder = codecs.getincrementaldecoder("utf-8")("replace")
        try:
            self.resize(columns, rows)  # the server waits for it
            while (message := self._message())[:1] != SHELL:
                pass
        except BaseException:
            self.close()
            raise
        self.shell = message[1:].decode()

    def _message(self) -> bytes:
        try:
            message = self._ws.recv(decode=False)
        except ConnectionClosed as e:
            if e.rcvd is None or not e.rcvd_then_sent:  # nobody said why
                raise errors.ConnectionFailed(f"the connection broke: {e}") from e
            raise errors.TerminalError(e.rcvd.code, e.rcvd.reason) from e
        if not message:
            raise errors.PlatypusError("not the answer of a Platypus server of this version: an empty message")
        return message

    def read(self) -> str:
        """What came since, as soon as there is something; "" after the shell
        has ended."""
        while self.exit_code is None:
            try:
                message = self._message()
            except errors.TerminalError as e:
                exited = re.fullmatch(r"exit:(-?\d+)", e.reason)
                if e.code != 1000 or not exited:
                    raise
                self.exit_code = int(exited[1])
                return self._decoder.decode(b"", final=True)
            kind, content = message[:1], message[1:]
            if kind == TRANSFER:
                self._cancel_transfer(content)
            if kind == DATA and (text := self._decoder.decode(content)):
                return text
        return ""

    def __iter__(self) -> Iterator[str]:
        return iter(self.read, "")

    def write(self, text: str | bytes) -> None:
        r"""Types text: "\r" is Enter and "\x03" is Ctrl-C."""
        data = text.encode() if isinstance(text, str) else text
        for at in range(0, len(data), CHUNK):
            self._send(DATA + data[at : at + CHUNK])

    def resize(self, columns: int, rows: int) -> None:
        """Tells the shell another size."""
        self._send(SIZE + json.dumps({"columns": columns, "rows": rows}).encode())

    def _send(self, message: bytes) -> None:
        try:
            self._ws.send(message)
        except ConnectionClosed as e:
            raise errors.ConnectionFailed(f"the terminal has ended: {e}") from e

    def _cancel_transfer(self, question: bytes) -> None:
        """Answers sz or rz, which would wait for ever: use upload and download."""
        asked = json.loads(question)
        if asked.get("type") in ("offer", "pick"):
            self._send(TRANSFER + json.dumps({"type": "cancel", "id": asked.get("id")}).encode())

    def close(self) -> None:
        """Ends the shell if it still runs."""
        self._ws.close()

    def __enter__(self) -> "Terminal":
        return self

    def __exit__(self, *_: object) -> None:
        self.close()


def open_terminal(api: Api, project: str, agent: str, columns: int, rows: int, shell: str, container: str) -> Terminal:
    transport, configuration = api.api_client, api.api_client.configuration
    path = f"/api/v1/projects/{quote(project, safe='')}/agents/{quote(agent, safe='')}/terminal/ws"
    query = urlencode({name: value for name, value in (("container", container), ("shell", shell)) if value})
    address = configuration.host + path + (f"?{query}" if query else "")
    try:
        ws = connect(
            "ws" + address.removeprefix("http"),
            ssl=trust(configuration.ssl_ca_cert) if address.startswith("https:") else None,
            subprotocols=[Subprotocol("tty")],
            additional_headers={"Authorization": f"Bearer {configuration.api_key['BearerAuth']}"},
            user_agent_header=transport.user_agent,
            compression=None,
            open_timeout=transport.timeout,
            ping_interval=PING, ping_timeout=transport.timeout,
            close_timeout=1,  # the shell ends anyway
            create_connection=_Connection,
            legacy=True,  # a connection, not something that connects again
        )
    except InvalidStatus as e:
        r = e.response
        raise errors.from_answer(r.status_code, bytes(r.body), r.headers.get("Retry-After")) from e
    except (WebSocketException, OSError) as e:  # a certificate and a timeout too
        raise errors.ConnectionFailed(str(e)) from e
    return Terminal(ws, columns, rows)
