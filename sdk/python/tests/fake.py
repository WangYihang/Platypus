"""A server that gives one answer after the other."""

import json
import time
from typing import Any
from urllib.parse import parse_qsl, urlencode, urlsplit

import pytest
import urllib3

from platypus_client import Client
from platypus_client._generated.rest import RESTResponse


def answer(status: int, body: Any = None, *, text: str = "", cut: bool = False, **headers: str) -> dict[str, Any]:
    named = {k.replace("_", "-"): v for k, v in headers.items()}
    return {"status": status, "body": body, "text": text, "cut": cut, "headers": named}


class Body:
    """What a connection gives: the bytes, and then its end or a break."""

    closed = False

    def __init__(self, data: bytes, cut: bool) -> None:
        self.data, self.cut = data, cut

    def read(self, amt: int | None = None) -> bytes:
        if self.cut and (amt is None or not self.data):
            raise ConnectionResetError("reset")
        amt = len(self.data) if amt is None else amt
        out, self.data = self.data[:amt], self.data[amt:]
        return out

    read1 = read

    def close(self) -> None:
        self.closed = True


class Fake:
    """Keeps the requests and the pauses. An answer is as in sdk/cases.json and
    sdk/calls.json."""

    def __init__(self, monkeypatch: pytest.MonkeyPatch, project: str = "p1") -> None:
        self.answers: list[dict[str, Any]] = []
        self.projects: list[dict[str, str]] = [{"id": "p1", "name": "prod", "slug": "prod"}]
        self.requests: list[dict[str, Any]] = []
        self.pauses: list[float] = []
        self.headers: dict[str, str] = {}
        self.client = Client("https://platypus.test/", "pat_x", project=project)
        monkeypatch.setattr(time, "sleep", self.pauses.append)
        monkeypatch.setattr(self.client.api.api_client.rest_client, "request", self.request)

    def request(self, method: str, url: str, headers: dict[str, str], body: Any = None, **_: Any) -> RESTResponse:
        self.headers = headers
        if urlsplit(url).path == "/api/v1/projects":
            return respond(answer(200, {"projects": self.projects}))
        sent: dict[str, Any] = {"do": f"{method} {in_order(url)}"}
        if some := {k: headers[k] for k in ("Range", "X-Transfer-Id") if k in headers}:
            sent["headers"] = some
        if body is not None:
            sent["body"] = body.decode() if isinstance(body, bytes) else body
        self.requests.append(sent)
        assert self.answers, f"no answer for {sent['do']}"
        a = self.answers.pop(0)
        if a.get("broken"):
            raise urllib3.exceptions.ProtocolError("reset")
        return respond(a)


def respond(a: dict[str, Any]) -> RESTResponse:
    body = a.get("body")
    raw = (a.get("text") or ("" if body is None else json.dumps(body))).encode()
    headers = {"Content-Type": "text/html" if body is None else "application/json", **a.get("headers", {})}
    if "retry_after" in a:
        headers["Retry-After"] = a["retry_after"]
    response = urllib3.HTTPResponse(Body(raw, a.get("cut", False)), headers, a["status"], preload_content=False)  # type: ignore[arg-type]
    return RESTResponse(response)


def in_order(url: str) -> str:
    """The path of a request, with its questions in one order."""
    u = urlsplit(url)
    query = urlencode(sorted(parse_qsl(u.query, keep_blank_values=True), key=lambda q: q[0]))
    return u.path + (f"?{query}" if query else "")


@pytest.fixture
def fake(monkeypatch: pytest.MonkeyPatch) -> Fake:
    return Fake(monkeypatch)
