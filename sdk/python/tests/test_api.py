"""What every operation has, without a server: errors, retries, pages."""

import json
from pathlib import Path
from typing import Any

import pytest

from platypus_client import Client, errors
from platypus_client._generated.api.generated_api import GeneratedApi
from platypus_client._generated.spec_hash import SPEC_HASH
from platypus_client.models import BulkExecRequest

from fake import Fake, answer, fake
from generate import SPEC, spec_hash

__all__ = ["fake"]
CASES = json.loads((Path(__file__).resolve().parents[2] / "cases.json").read_text())


def test_generated_from_this_spec() -> None:
    assert spec_hash() == SPEC_HASH, "docs/swagger.json or generate.py changed: run scripts/task gen -- python"


def test_a_class_for_every_code() -> None:
    definitions = json.loads(SPEC.read_text())["definitions"]
    codes = next(v["enum"] for v in definitions.values() if v["x-go-type"].endswith("apierror.Code"))
    assert set(codes) == set(errors.BY_CODE)


def test_leaves_out_the_pages_of_the_web_ui() -> None:
    assert hasattr(GeneratedApi, "list_hosts")
    assert not [n for n in ("host_summary", "open_terminal", "dispatch") if hasattr(GeneratedApi, n)]


@pytest.mark.parametrize("address", ["http://platypus.test", "http://10.0.0.1", "platypus.test", "https://a:b@platypus.test", "https://platypus.test?x=1"])
def test_refuses_the_address(address: str) -> None:
    with pytest.raises(ValueError, match="the address must"):
        Client(address, "pat_x")


@pytest.mark.parametrize("address", ["https://platypus.test:9443/", "http://localhost:8080", "http://127.0.0.1", "http://[::1]:80"])
def test_takes_the_address(address: str) -> None:
    Client(address, "pat_x")


def test_sends_the_token(fake: Fake) -> None:
    fake.answers = [answer(200, {"hosts": [], "total": 0})]
    fake.client.api.list_hosts("p")
    assert fake.headers["Authorization"] == "Bearer pat_x"


@pytest.mark.parametrize("case", CASES, ids=lambda c: c["name"])
def test_cases(fake: Fake, case: dict[str, Any]) -> None:
    """sdk/cases.json, which every client has to pass."""
    fake.answers = list(case["answers"])
    error: errors.PlatypusError | None = None
    try:
        if case["call"] == "read":
            fake.client.api.list_hosts("p")
        else:
            fake.client.api.bulk_exec("p", BulkExecRequest(agent_ids=["a"], command="id", async_=True))
    except errors.PlatypusError as e:
        error = e
    assert (len(fake.requests), fake.pauses) == (case["calls"], case.get("pauses", []))
    assert all(r == fake.requests[0] for r in fake.requests)
    want = case.get("error")
    if want is None:
        assert error is None
    elif want.get("connection"):
        assert isinstance(error, errors.ConnectionFailed)
    elif want.get("not_platypus"):
        assert type(error) is errors.PlatypusError
    else:
        assert type(error) is errors.BY_CODE.get(want["code"], errors.ApiError)
        assert {name: getattr(error, name) for name in want} == want


def test_an_answer_that_breaks_off(fake: Fake) -> None:
    fake.answers = [answer(200, text='{"hosts"', cut=True)]
    with pytest.raises(errors.ConnectionFailed):
        fake.client.api.list_hosts("p")


def test_new_values(fake: Fake) -> None:
    fake.answers = [answer(200, {"id": "t", "state": "paused", "new": 1})]
    assert fake.client.api.bulk_task_get("p", "t").state == "paused"


def test_pages(fake: Fake) -> None:
    fake.answers = [answer(200, {"hosts": [], "next_cursor": "c+1"}), answer(200, {"hosts": []})]
    assert len(list(fake.client.api.pages(fake.client.api.list_hosts, "p", limit=1))) == 2
    path = "GET /api/v1/projects/p/hosts?"
    assert [r["do"] for r in fake.requests] == [path + "limit=1", path + "cursor=c%2B1&limit=1"]


def test_uploads_bytes(fake: Fake) -> None:
    fake.answers = [answer(200, {})]
    fake.client.api.fs_upload("p", "a", "/f", b"\x00a")
    assert fake.requests[0]["body"] == "\x00a"
