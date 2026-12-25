"""The calls of Client, without a server: sdk/calls.json, which every client
has to pass."""

import json
import subprocess
import sys
import os
from collections.abc import Callable, Iterable
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

import pytest

from platypus_client import Alert, Client, File, Host, Result, Task, errors

from fake import Fake, answer, fake, in_order

__all__ = ["fake"]
CASES = json.loads((Path(__file__).resolve().parents[2] / "calls.json").read_text())
START = datetime.fromtimestamp(0, UTC)


def host(c: Client) -> Host:
    return Host(id="h1", agent_id="a1", name="web-1", os="", address="", online=True, tags={}, last_seen=None, _client=c)


def task(c: Client) -> Task:
    return Task(id="t1", kind="exec", title="", finished=False, hosts=0, counts={}, created=START, _client=c)


def alert(id: str) -> Alert:
    return Alert(id=id, kind="", severity="", state="", host="", host_id="", title="", detail="", count=0, opened=START, last_seen=START)


def chosen(a: dict[str, Any], *names: str) -> dict[str, Any]:
    return {name: a[name] for name in names if name in a}


def upload(c: Client, a: dict[str, Any], local: Path) -> None:
    local.write_text(a["content"])
    host(c).upload(local, a["path"], **chosen(a, "replace"))


def download(c: Client, a: dict[str, Any], local: Path) -> None:
    if "exists" in a:
        local.write_text(a["exists"])
    host(c).download(a["path"], local, **chosen(a, "replace"))


FILTER = ("tags", "text", "status")
CALLS: dict[str, Callable[[Client, dict[str, Any], Path], Any]] = {
    "projects": lambda c, a, _: c.projects(),
    "hosts": lambda c, a, _: c.hosts(**chosen(a, *FILTER)),
    "host": lambda c, a, _: c.host(a["name"]),
    "exec": lambda c, a, _: c.exec(*a["command"], **chosen(a, *FILTER, "all")),
    "task": lambda c, a, _: c.task(a["id"]),
    "tasks": lambda c, a, _: c.tasks(),
    "task.results": lambda c, a, _: task(c).results(),
    "task.cancel": lambda c, a, _: task(c).cancel(),
    "task.retry": lambda c, a, _: task(c).retry(),
    "alerts": lambda c, a, _: c.alerts(**chosen(a, "state", "severity", "host")),
    "acknowledge": lambda c, a, _: c.acknowledge(*map(alert, a["ids"])),
    "problems": lambda c, a, _: c.problems(**chosen(a, "kind", "severity", "host", "tag")),
    "install_command": lambda c, a, _: c.install_command(a["os"], **chosen(a, "skip_tls_verify")),
    "host.exec": lambda c, a, _: host(c).exec(*a["command"]),
    "host.files": lambda c, a, _: host(c).files(a["path"]),
    "host.read_file": lambda c, a, _: host(c).read_file(a["path"]).decode(),
    "host.upload": upload,
    "host.download": download,
}
KINDS = {errors.Ambiguous: "ambiguous", errors.FilterError: "filter", FileExistsError: "exists"}


def kind(error: Exception) -> str:
    return error.code or "" if isinstance(error, errors.ApiError) else KINDS.get(type(error), "other")


def plain(value: Any) -> Any:
    """The value as the file has it."""
    if isinstance(value, Host | Task | Result | File) or hasattr(value, "__dataclass_fields__"):
        more = {name: getattr(value, name) for name in ("ok", "is_dir") if hasattr(value, name)}
        return {k: v for k, v in vars(value).items() if k != "_client"} | more
    return value if value is None or isinstance(value, str) else [plain(v) for v in value]


def covers(got: Any, want: Any) -> bool:
    """got has everything that want has."""
    if want is None:
        return True
    if isinstance(want, dict) and want:
        return isinstance(got, dict) and all(name in got and covers(got[name], v) for name, v in want.items())
    if isinstance(want, list):
        return isinstance(got, list) and len(got) == len(want) and all(map(covers, got, want))
    return bool(got == want)


@pytest.mark.parametrize("case", CASES, ids=lambda c: c["name"])
def test_calls(monkeypatch: pytest.MonkeyPatch, tmp_path: Path, case: dict[str, Any]) -> None:
    args = case.get("args", {})
    fake = Fake(monkeypatch, project=args.get("project", "p1"))
    fake.projects = case.get("projects", fake.projects)
    fake.answers = list(case.get("answers", []))
    local = tmp_path / "local"
    result, error, text = None, "", ""
    try:
        result = CALLS[case["call"]](fake.client, args, local)
        result = plain(result)
    except (errors.PlatypusError, OSError, ValueError) as e:
        error, text = kind(e), str(e)
    if case["call"] == "host.download":
        result = local.read_text() if local.exists() else {"missing": True}
        assert not list(tmp_path.glob("local?*"))
    assert error == case.get("error", ""), text
    assert all(part in text for part in case.get("error_has", []))
    assert covers(result, case.get("result")), result
    wanted: Iterable[dict[str, Any]] = case.get("requests", [])
    assert fake.requests == [{**r, "do": r["do"].split(" ")[0] + " " + in_order(r["do"].split(" ")[1])} for r in wanted]
    assert not fake.answers


def test_from_the_environment(monkeypatch: pytest.MonkeyPatch) -> None:
    for name in ("SERVER", "TOKEN", "PROJECT", "CA"):
        monkeypatch.delenv(f"PLATYPUS_{name}", raising=False)
    with pytest.raises(ValueError, match="PLATYPUS_SERVER"):
        Client()
    with pytest.raises(ValueError, match="PLATYPUS_SERVER"):
        Client("https://platypus.test")
    monkeypatch.setenv("PLATYPUS_SERVER", "https://platypus.test")
    monkeypatch.setenv("PLATYPUS_TOKEN", "pat_env")
    monkeypatch.setenv("PLATYPUS_PROJECT", "of-env")
    monkeypatch.setenv("PLATYPUS_CA", "/no/such/file")
    with pytest.raises(FileNotFoundError):
        Client()
    monkeypatch.setenv("PLATYPUS_CA", os.devnull)  # the public authorities are not what was asked for
    with pytest.raises(ValueError, match="no certificate"):
        Client()
    monkeypatch.delenv("PLATYPUS_CA")
    c = Client()
    assert (c.api.api_client.configuration.api_key, c._project) == ({"BearerAuth": "pat_env"}, "of-env")
    assert Client(project="mine")._project == "mine"
    assert Client("https://other.test", "pat_x")._project == "", "a token must not meet the project of another server"


def test_one_tag_is_no_list_of_letters(fake: Fake) -> None:
    fake.answers = [answer(200, {"hosts": []})]
    assert list(fake.client.hosts(tags="role=web")) == []
    assert fake.requests == [{"do": "GET /api/v1/projects/p1/hosts?limit=200&tag=role%3Dweb"}]


def test_a_result_does_not_show_the_token(fake: Fake) -> None:
    assert "client" not in repr(host(fake.client)) and "client" not in repr(task(fake.client))


def test_the_import_warns_of_nothing() -> None:
    subprocess.run([sys.executable, "-W", "error", "-c", "import platypus_client"], check=True)
