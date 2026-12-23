"""What the hand-written layer does without a server."""

import json
import re
import time
from typing import Any

import pytest
import urllib3

from platypus_client import Client, errors
from platypus_client._generated.rest import RESTResponse
from platypus_client._generated.spec_hash import SPEC_HASH
from platypus_client.models import BulkExecRequest

from generate import SPEC, spec_hash


def answer(status: int, body: Any = None, **headers: str) -> Any:
    raw = body if isinstance(body, bytes) else json.dumps(body).encode()
    kind = "text/html" if isinstance(body, bytes) else "application/json"
    return status, raw, {"Content-Type": kind, **{k.replace("_", "-"): v for k, v in headers.items()}}


class Fake:
    """Gives one answer after the other, and keeps the calls and the pauses."""

    def __init__(self, monkeypatch: pytest.MonkeyPatch) -> None:
        self.answers: list[Any] = []
        self.calls: list[tuple[str, str]] = []
        self.pauses: list[float] = []
        self.client = Client("https://platypus.test/", "pat_x")
        monkeypatch.setattr(time, "sleep", self.pauses.append)
        monkeypatch.setattr(self.client.api_client.rest_client, "request", self.request)

    def request(self, method: str, url: str, **kwargs: Any) -> RESTResponse:
        self.calls.append((method, url))
        self.headers = kwargs["headers"]
        a = self.answers.pop(0)
        if isinstance(a, Exception):
            raise a
        status, body, headers = a
        response = RESTResponse(urllib3.HTTPResponse(body, headers, status, preload_content=False))
        return response


@pytest.fixture
def fake(monkeypatch: pytest.MonkeyPatch) -> Fake:
    return Fake(monkeypatch)


HOSTS = {"hosts": [], "total": 0}
COMMAND = BulkExecRequest(agent_ids=["a"], command="id", async_=True)


def problem(status: int, code: str, **more: str) -> Any:
    return answer(status, {"error": "text", "code": code}, **more)


def test_generated_from_this_spec() -> None:
    assert spec_hash() == SPEC_HASH, "docs/swagger.json or generate.py changed: run scripts/task gen -- python"


def test_a_class_for_every_code() -> None:
    definitions = json.loads(SPEC.read_text())["definitions"]
    codes = next(v["enum"] for k, v in definitions.items() if k.endswith("apierror.Code"))
    assert set(codes) == set(errors.BY_CODE)


def test_address_must_be_https() -> None:
    with pytest.raises(ValueError, match="https"):
        Client("http://platypus.test", "pat_x")


def test_sends_the_token(fake: Fake) -> None:
    fake.answers = [answer(200, HOSTS)]
    fake.client.list_hosts("p")
    assert fake.headers["Authorization"] == "Bearer pat_x"
    assert fake.calls == [("GET", "https://platypus.test/api/v1/projects/p/hosts")]


def test_error_by_code(fake: Fake) -> None:
    fake.answers = [answer(403, {"error": "no", "code": "forbidden", "permission": "hosts:read"})]
    with pytest.raises(errors.Forbidden) as e:
        fake.client.list_hosts("p")
    assert (e.value.status, e.value.permission) == (403, "hosts:read")


def test_unknown_code_and_proxy_page(fake: Fake) -> None:
    fake.answers = [problem(409, "of_the_future"), answer(404, b"<html>nginx")]
    with pytest.raises(errors.ApiError) as e:
        fake.client.list_hosts("p")
    assert type(e.value) is errors.ApiError and e.value.code == "of_the_future"
    with pytest.raises(errors.ApiError) as e:
        fake.client.list_hosts("p")
    assert e.value.code is None and e.value.status == 404


def test_answer_of_something_else(fake: Fake) -> None:
    fake.answers = [answer(200, b"<html>sign in")]
    with pytest.raises(errors.PlatypusError, match="not the answer"):
        fake.client.list_hosts("p")


def test_new_values_and_null_lists(fake: Fake) -> None:
    fake.answers = [answer(200, {"id": "t", "state": "paused", "new": 1}), answer(200, {"hosts": None})]
    assert fake.client.bulk_task_get("p", "t").state == "paused"
    assert fake.client.list_hosts("p").hosts is None


@pytest.mark.parametrize("code,status", [("rate_limited", 429), ("unavailable", 503), ("request_timeout", 408)])
def test_waits_and_repeats_also_a_change(fake: Fake, code: str, status: int) -> None:
    fake.answers = [problem(status, code, Retry_After="7"), problem(status, code), answer(202, {"id": "t"})]
    fake.client.bulk_exec("p", COMMAND)
    assert fake.pauses == [7, 2] and len(fake.calls) == 3


def test_gives_up(fake: Fake) -> None:
    fake.answers = [problem(429, "rate_limited", Retry_After="1")] * 4
    with pytest.raises(errors.RateLimited) as e:
        fake.client.list_hosts("p")
    assert len(fake.calls) == 4 and e.value.retry_after == 1


def test_leaves_a_long_pause_to_the_caller(fake: Fake) -> None:
    fake.answers = [problem(429, "rate_limited", Retry_After="900")]
    with pytest.raises(errors.RateLimited):
        fake.client.list_hosts("p")
    assert fake.pauses == []


@pytest.mark.parametrize("code,status", [("canceled", 408), ("no_space", 507), ("not_configured", 503), ("timeout", 504), ("upstream", 502)])
def test_does_not_repeat(fake: Fake, code: str, status: int) -> None:
    fake.answers = [problem(status, code, Retry_After="1")]
    with pytest.raises(errors.BY_CODE[code]):
        fake.client.list_hosts("p")
    assert len(fake.calls) == 1


@pytest.mark.parametrize("trouble", [urllib3.exceptions.ProtocolError("reset"), answer(502, b"<html>bad gateway")])
def test_broken_connection_repeats_only_reads(fake: Fake, trouble: Any) -> None:
    fake.answers = [trouble, answer(200, HOSTS), trouble]
    fake.client.list_hosts("p")
    with pytest.raises((errors.ConnectionFailed, errors.ApiError)):
        fake.client.bulk_exec("p", COMMAND)
    assert [m for m, _ in fake.calls] == ["GET", "GET", "POST"]


def test_pages(fake: Fake) -> None:
    fake.answers = [answer(200, {**HOSTS, "next_cursor": "c+1"}), answer(200, HOSTS)]
    assert len(list(fake.client.pages(fake.client.list_hosts, "p", limit=1))) == 2
    assert [re.sub(r".*\?", "", u) for _, u in fake.calls] == ["limit=1", "limit=1&cursor=c%2B1"]


def test_wait_for_task(fake: Fake) -> None:
    fake.answers = [answer(200, {"id": "t", "state": s}) for s in ("running", "finished", "running")]
    assert fake.client.wait_for_task("p", "t").state == "finished"
    assert fake.pauses == [2]
    with pytest.raises(TimeoutError):
        fake.client.wait_for_task("p", "t", timeout=1)
    with pytest.raises(TypeError, match="async_"):
        fake.client.wait_for_task("p", None)
