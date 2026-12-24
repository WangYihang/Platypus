"""The client and its examples against a real server with one agent."""

import json
import os
import subprocess
import sys
from pathlib import Path

import pytest

from platypus_client import Client, errors
from platypus_client.models import SetHostTagBody

from conftest import Server
from generate import SPEC

EXAMPLES = Path(__file__).resolve().parent.parent / "examples"


def example(server: Server, name: str, *args: str) -> str:
    env = {"PLATYPUS_URL": server.address, "PLATYPUS_TOKEN": server.token, "PLATYPUS_CA": server.ca_file, "PYTHONPATH": str(EXAMPLES.parent)}
    done = subprocess.run([sys.executable, EXAMPLES / name, *args], env={**os.environ, **env}, capture_output=True, text=True)
    assert done.returncode == 0, done.stderr
    return done.stdout


def test_examples(server: Server) -> None:
    host = (server.client.list_hosts(server.project).hosts or [])[0]
    assert host.id and host.hostname
    assert f"{host.hostname} online" in example(server, "list_hosts.py")

    server.client.set_host_tag(server.project, host.id, SetHostTagBody(key="env", value="test"))
    out = example(server, "run_command.py", server.project, "env=test", "echo", "hello from the host")
    assert out == f"== {host.hostname}: succeeded\nhello from the host\n"

    example(server, "findings.py", server.project)


def test_errors_of_the_server(server: Server) -> None:
    with pytest.raises(errors.Forbidden) as e:
        server.client.list_users()
    assert e.value.permission
    with pytest.raises(errors.NotFound):
        server.client.get_host(server.project, "nobody")
    with pytest.raises(errors.InvalidArgument):
        server.client.list_hosts(server.project, cursor="damaged")
    with pytest.raises(errors.Unauthenticated):
        Client(server.address, "pat_wrong.wrong", ca_file=server.ca_file).list_projects()


def test_refuses_an_unknown_certificate(server: Server) -> None:
    with pytest.raises(errors.ConnectionFailed, match="(?i)certificate"):
        Client(server.address, server.token, retries=0).list_projects()


def test_reads_match_the_spec(server: Server) -> None:
    """Every read that needs no more than a project and a host: an answer
    that does not fit the spec would make the client fail."""
    host = (server.client.list_hosts(server.project).hosts or [])[0]
    known = {"pid": server.project, "hid": host.id, "agent_id": host.agent_id}
    read, wrong = 0, []
    for path, methods in json.loads(SPEC.read_text())["paths"].items():
        operation = methods.get("get")
        if not operation:
            continue
        needs = [p["name"] for p in operation.get("parameters", []) if p.get("required")]
        if not set(needs) <= set(known):
            continue
        name = operation["operationId"]
        try:
            getattr(server.session, name)(**{n: known[n] for n in needs})
            read += 1
        except errors.ApiError:
            pass  # such as a host without the plugin
        except errors.PlatypusError as e:
            wrong.append(f"{name}: {e}")
    assert not wrong, "\n".join(wrong)
    assert read > 40


@pytest.mark.parametrize("folder", ["sdk/go", "internal/cmd/cli"])
def test_go(server: Server, folder: str) -> None:
    """The Go client, and platypus-cli, against the same server."""
    env = {"PLATYPUS_URL": server.address, "PLATYPUS_TOKEN": server.token, "PLATYPUS_CA": server.ca_file, "PLATYPUS_SESSION": server.session_token}
    command = ["go", "test", "-count=1", "-run", "^TestServer", "-v", "./..."]
    done = subprocess.run(command, cwd=SPEC.parent.parent / folder, env={**os.environ, **env}, capture_output=True, text=True)
    assert done.returncode == 0 and "--- PASS: TestServer" in done.stdout and "--- SKIP" not in done.stdout, done.stdout + done.stderr
