"""The client and its examples against a real server with one agent."""

import json
import os
import subprocess
import sys
from dataclasses import replace
from datetime import UTC, datetime, timedelta
from pathlib import Path
from typing import Any

import pytest
import urllib3

from platypus_client import Alert, Client, Host, errors
from platypus_client.models import SetHostTagBody

from conftest import Server
from generate import SPEC, in_client

EXAMPLES = Path(__file__).resolve().parent.parent / "examples"


def example(server: Server, name: str, *args: str, cwd: Path | None = None) -> str:
    env = {"PLATYPUS_SERVER": server.address, "PLATYPUS_TOKEN": server.token, "PLATYPUS_CA": server.ca_file, "PYTHONPATH": str(EXAMPLES.parent)}
    done = subprocess.run([sys.executable, EXAMPLES / name, *args], env={**os.environ, **env}, cwd=cwd, capture_output=True, text=True)
    assert done.returncode == 0, done.stderr
    return done.stdout


@pytest.fixture
def host(server: Server) -> Host:
    return next(server.client.hosts())


def test_examples(server: Server, host: Host, tmp_path: Path) -> None:
    assert f"{host.name} online" in example(server, "list_hosts.py")

    server.client.api.set_host_tag(server.client.project_id, host.id, SetHostTagBody(key="env", value="test"))
    out = example(server, "run_command.py", "env=test", "echo", "hello from the host")
    assert out == f"== {host.name}: succeeded\nhello from the host\n"

    (tmp_path / "local").write_text("a")
    assert example(server, "copy_file.py", "env=test", str(tmp_path / "local"), str(tmp_path / "remote")) == f"{host.name}\n"
    assert (tmp_path / "remote").read_text() == "a"

    example(server, "findings.py")

    server.client.api.set_host_tag(server.client.project_id, host.id, SetHostTagBody(key="role", value="web"))
    out = example(server, "guide.py", host.name, cwd=tmp_path)
    assert out.startswith("0 ") and f"{host.name} succeeded " in out and "Filesystem" in out


def test_reference(server: Server, host: Host, tmp_path: Path) -> None:
    """The code of the API reference. With the session, as a token has fewer permissions."""
    server.client.api.set_host_tag(server.client.project_id, host.id, SetHostTagBody(key="role", value="web"))
    out = example(replace(server, token=server.session_token), "reference.py", host.name, cwd=tmp_path)
    assert f"{host.name} linux" in out and "curl " in out and (tmp_path / "hosts.txt").exists()


def test_projects_and_hosts(server: Server, host: Host) -> None:
    client = server.client
    [project] = client.projects()
    assert client.project(project).host(host.name).id == client.host(host.id).id == host.id
    assert host.last_seen and abs(datetime.now(UTC) - host.last_seen) < timedelta(hours=1)
    with pytest.raises(errors.NotFound):
        client.host("nobody")
    with pytest.raises(errors.NotFound):
        client.project("nothing").host(host.id)
    assert list(client.hosts(tags=["no-such-tag"])) == []


def test_exec(host: Host) -> None:
    r = host.exec("sh", "-c", "echo out; echo err >&2; exit 3")
    assert (r.ok, r.exit_code, r.stdout, r.stderr) == (False, 3, "out\n", "err\n")
    with pytest.raises(errors.NotRun):
        host.exec("/no/such/program")


def test_tasks(server: Server, host: Host) -> None:
    task = server.client.exec("sh", "-c", "printf %020000d 0; echo err >&2; exit 3", status="online")
    [r] = task.results()
    assert (r.host_id, r.ok, r.state, r.exit_code, r.stderr) == (host.id, False, "failed", 3, "err\n")
    assert r.truncated and len(r.stdout) == 16 << 10
    task = server.client.task(task.id)
    assert task.finished and task.counts["failed"] == 1
    again = task.retry()
    again.cancel()
    assert len(list(again.results())) == 1
    assert again.id in [t.id for t in server.client.tasks()]


def test_terminal(server: Server, host: Host) -> None:
    def until(text: str) -> None:
        output = ""
        while text not in output:
            more = terminal.read()
            assert more, f"the shell ended: {output}"
            output += more

    with host.terminal(100, 30, shell="/bin/sh") as terminal:
        assert terminal.shell == "/bin/sh"
        terminal.write("PS1=; cd /tmp\r")
        terminal.write("pwd; stty size; printf 'gr\\303\\274n\\n'\r")  # the same shell, so the same folder
        until("/tmp\r\n30 100\r\ngrün\r\n")
        terminal.resize(80, 24)
        terminal.write("stty size\r")
        until("24 80\r\n")
        terminal.write("echo star''ted; sleep 60\r")
        until("started\r\n")
        terminal.write("\x03")
        terminal.write("exit 7\r")
        output = "".join(terminal)
        assert terminal.exit_code == 7, output
    with host.terminal(80, 24) as terminal:  # as in the README, with a program like sudo
        terminal.write("""exec sh -c 'stty -echo; printf "pass""word: "; read x; echo "got $x"; exit 3'\r""")
        until("password: ")
        terminal.write("secret\r")
        assert "got secret" in "".join(terminal) and terminal.exit_code == 3
    with pytest.raises(errors.TerminalError) as e:
        host.terminal(80, 24, shell="/no/such/shell")
    assert e.value.code == 4001
    with pytest.raises(errors.ConnectionFailed, match="certificate"):
        untrusted = Client(server.address, server.token)
        untrusted._project_id = server.client.project_id
        replace(host, _client=untrusted).terminal(80, 24)


def test_copies(host: Host, tmp_path: Path) -> None:  # the agent runs on this computer
    local, remote, back = tmp_path / "local", str(tmp_path / "remote"), tmp_path / "back"
    content = b"\x00\xffa\n\x07" * (2 << 20)  # two parts, and no text
    local.write_bytes(content)
    host.upload(local, remote)
    with pytest.raises(errors.AlreadyExists):
        host.upload(local, remote)
    host.upload(local, remote, replace=True)
    host.download(remote, back)
    assert back.read_bytes() == content == host.read_file(remote)
    with pytest.raises(FileExistsError):
        host.download(remote, back)
    with pytest.raises(errors.ApiError):
        host.read_file(str(tmp_path / "none"))


def test_a_download_that_replaces_keeps_link_and_permissions(host: Host, tmp_path: Path) -> None:
    remote, target, link = tmp_path / "remote", tmp_path / "target", tmp_path / "link"
    remote.write_text("new")
    target.write_text("old")
    target.chmod(0o640)
    link.symlink_to(target)
    host.download(str(remote), link, replace=True)
    assert link.is_symlink() and target.read_text() == "new" and target.stat().st_mode & 0o777 == 0o640


def test_copies_go_on(server: Server, host: Host, tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    """The answer to the first part of an upload is lost, and the first answer
    to a download breaks off after 1 MiB."""
    pool = server.client.api.api_client.rest_client.pool_manager
    real, lost = pool.request, []

    def request(method: str, url: str, **kwargs: Any) -> Any:
        answer = real(method, url, **kwargs)
        kind = "upload" if method == "PUT" else "download" if "/fs/read" in url else None
        if kind is None or kind in lost:
            return answer
        lost.append(kind)
        if kind == "upload":
            answer.close()
            raise urllib3.exceptions.ProtocolError("reset")
        read, left = answer.read1, [1 << 20]

        def breaks_off(amt: int) -> bytes:
            if not left[0]:
                raise urllib3.exceptions.ProtocolError("reset")
            data: bytes = read(min(amt, left[0]))
            left[0] -= len(data)
            return data

        answer.read1 = breaks_off
        return answer

    monkeypatch.setattr(pool, "request", request)
    local, remote, back = tmp_path / "local", str(tmp_path / "remote"), tmp_path / "back"
    local.write_bytes(b"0123456789" * (1 << 20))
    host.upload(local, remote)
    host.download(remote, back)
    assert back.read_bytes() == local.read_bytes() and lost == ["upload", "download"]
    transfers = server.session.api.list_transfers(server.client.project_id, direction="download", q=str(tmp_path)).items or []
    assert [(t.status, t.bytes_transferred) for t in transfers] == [("done", 10 << 20)]


def test_small_files_and_directories(host: Host, tmp_path: Path) -> None:
    (tmp_path / "empty").touch()
    host.upload(tmp_path / "empty", str(tmp_path / "copy"))
    assert host.read_file(str(tmp_path / "copy")) == b""
    many = tmp_path / "many"
    many.mkdir(0o700)
    for i in range(205):  # two pages
        (many / str(i)).touch()
    assert len(list(host.files(str(many)))) == 205
    files = {f.name: f for f in host.files(str(tmp_path))}
    assert set(files) == {"copy", "empty", "many"} and files["many"].is_dir and not files["copy"].is_dir
    assert abs(datetime.now(UTC) - files["many"].modified) < timedelta(hours=1)


def test_alerts_and_problems(server: Server, host: Host) -> None:
    client = server.session
    list(client.alerts(state="open", severity="critical,high", host=host.name))
    with pytest.raises(errors.InvalidArgument):
        list(client.alerts(state="nonsense"))
    never = datetime.fromtimestamp(0, UTC)
    nothing = Alert(id="nothing", kind="", severity="", state="", host="", host_id="", title="", detail="", count=0, opened=never, last_seen=never)
    with pytest.raises(errors.NotFound):  # there is no alert on a fresh server
        client.acknowledge(nothing)
    list(client.problems(kind="services,backups", severity="high", host=host.name, tag="env"))


def test_install_command(server: Server) -> None:
    strict = server.session.install_command("linux")
    assert "curl " in strict and "--cacert" in strict and " -k " not in strict
    assert " -k " in server.session.install_command("linux", skip_tls_verify=True)


def test_errors_of_the_server(server: Server) -> None:
    api, project = server.client.api, server.client.project_id
    with pytest.raises(errors.Forbidden) as e:
        api.list_users()
    assert e.value.permission
    with pytest.raises(errors.NotFound):
        api.get_host(project, "nobody")
    with pytest.raises(errors.InvalidArgument):
        api.list_hosts(project, cursor="damaged")
    with pytest.raises(errors.Unauthenticated):
        Client(server.address, "pat_wrong.wrong", ca_file=server.ca_file).projects()


def test_refuses_an_unknown_certificate(server: Server) -> None:
    with pytest.raises(errors.ConnectionFailed, match="(?i)certificate"):
        Client(server.address, server.token, retries=0).projects()


def test_reads_match_the_spec(server: Server) -> None:
    """Every read that needs no more than a project and a host: an answer
    that does not fit the spec would make the client fail."""
    host = next(server.client.hosts())
    known = {"pid": server.client.project_id, "hid": host.id, "agent_id": host.agent_id}
    read, wrong = 0, []
    for path, methods in json.loads(SPEC.read_text())["paths"].items():
        operation = methods.get("get")
        if not operation or not in_client(operation):
            continue
        needs = [p["name"] for p in operation.get("parameters", []) if p.get("required")]
        if not set(needs) <= set(known):
            continue
        name = operation["operationId"]
        try:
            getattr(server.session.api, name)(**{n: known[n] for n in needs})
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
    env = {"PLATYPUS_URL": server.address, "PLATYPUS_TOKEN": server.token, "PLATYPUS_CA": server.ca_file, "PLATYPUS_SESSION": server.session_token, "PLATYPUS_PASSWORD": server.password}
    command = ["go", "test", "-count=1", "-run", "^TestServer", "-v", "./..."]
    done = subprocess.run(command, cwd=SPEC.parent.parent / folder, env={**os.environ, **env}, capture_output=True, text=True)
    assert done.returncode == 0 and "--- PASS: TestServer" in done.stdout and "--- SKIP" not in done.stdout, done.stdout + done.stderr


def test_typescript(server: Server) -> None:
    """The TypeScript client against the same server. Node runs it as it is."""
    env = {"PLATYPUS_URL": server.address, "PLATYPUS_CA": server.ca_file, "PLATYPUS_SESSION": server.session_token}
    command = ["node", "--test", "--test-reporter=tap", "tests/server.test.ts"]
    done = subprocess.run(command, cwd=SPEC.parent.parent / "sdk/typescript", env={**os.environ, **env}, capture_output=True, text=True)
    assert done.returncode == 0 and "\n# skipped 0\n" in done.stdout, done.stdout + done.stderr
