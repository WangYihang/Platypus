"""A server and one agent, built from source."""

import base64
import os
import secrets
import socket
import subprocess
import time
from collections.abc import Callable, Iterator
from dataclasses import dataclass
from pathlib import Path
from typing import Any, TypeVar

import pytest
import urllib3

from platypus_client import Client
from platypus_client.models import IssueAccountPATRequest, V2RPCExecBody

T = TypeVar("T")
ROOT = Path(__file__).resolve().parents[3]


@dataclass
class Server:
    address: str
    ca_file: str
    token: str
    project: str
    client: Client
    session: Client  # signed in as the admin
    session_token: str


def wait(what: str, ready: Callable[[], T | None], process: "subprocess.Popen[bytes]", log: Path) -> T:
    for _ in range(120):
        if value := ready():
            return value
        if process.poll() is not None:
            break
        time.sleep(0.5)
    pytest.fail(f"{what} did not come up:\n{log.read_text()[-4000:]}")


@pytest.fixture(scope="session")
def server(tmp_path_factory: pytest.TempPathFactory) -> Iterator[Server]:
    tmp = tmp_path_factory.mktemp("platypus")
    data = tmp / "server"
    data.mkdir()
    for name in ("platypus-server", "platypus-agent"):
        subprocess.run(["go", "build", "-o", str(tmp / name), f"./cmd/{name}"], cwd=ROOT, check=True)
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        where = f"127.0.0.1:{s.getsockname()[1]}"
    password = secrets.token_hex(16)
    enrollment = "plt_" + ".".join("".join(secrets.choice("abcdefghijklmnopqrstuvwxyz234567") for _ in range(20)) for _ in range(2))
    env = {k: v for k, v in os.environ.items() if not k.startswith("PLATYPUS_")}
    server_env = {
        **env,
        "PLATYPUS_EXTERNAL_ADDR": where,
        "PLATYPUS_LISTEN": where,
        "PLATYPUS_METRICS_LISTEN": "off",
        "PLATYPUS_DATA_DIR": str(data),
        "PLATYPUS_DEV": "1",
        "PLATYPUS_BOOTSTRAP_ADMIN_USERNAME": "admin",
        "PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD": password,
        "PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN": enrollment,
        "PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_AUTO_APPROVE": "1",
    }
    log = tmp / "log"
    started = []
    with log.open("w") as out:
        try:
            started.append(subprocess.Popen([tmp / "platypus-server"], cwd=data, env=server_env, stdout=out, stderr=out))
            # The certificate authority comes from the server itself. That first
            # question is the only one without a check of the certificate.
            urllib3.disable_warnings(urllib3.exceptions.InsecureRequestWarning)
            unchecked = urllib3.PoolManager(cert_reqs="CERT_NONE", assert_hostname=False, retries=False)

            def ask(method: str, path: str, **kwargs: Any) -> Any:
                answer = unchecked.request(method, f"https://{where}/api/v1{path}", **kwargs)
                assert answer.status == 200, answer.data
                return answer.json()

            def sign_in() -> str | None:
                try:
                    login = {"username": "admin", "password": password}
                    return str(ask("POST", "/auth/login", json=login)["session_token"])
                except urllib3.exceptions.HTTPError:
                    return None

            signed_in = wait("the server", sign_in, started[0], log)
            trust = ask("GET", "/install/trust", headers={"Authorization": f"Bearer {signed_in}"})
            ca = tmp / "ca.pem"
            ca.write_text(trust["tls_ca_pem"])
            session = Client(f"https://{where}", signed_in, ca_file=str(ca))
            scopes = ["projects:read", "hosts:read", "hosts:annotate", "hosts:exec"]
            token = session.issue_pat(IssueAccountPATRequest(name="test", scopes=scopes)).token
            assert token
            client = Client(f"https://{where}", token, ca_file=str(ca))
            project = (client.list_projects().projects or [])[0].id
            assert project

            agent_env = {
                **env,
                "PLATYPUS_SERVER_KEY": trust["server_key"],
                "PLATYPUS_TLS_CA": base64.b64encode(ca.read_bytes()).decode(),
            }
            started.append(
                subprocess.Popen(
                    [tmp / "platypus-agent", "--server", where, "--data-dir", tmp / "agent", enrollment],
                    env=agent_env, stdout=out, stderr=out,
                )
            )
            # Online comes before its system plugins, which run the commands.
            def runs_commands() -> bool:
                hosts = [h for h in client.list_hosts(project).hosts or [] if h.online]
                return bool(hosts) and not client.exec_(project, str(hosts[0].agent_id), V2RPCExecBody(command="true")).error

            wait("the agent", runs_commands, started[1], log)
            yield Server(f"https://{where}", str(ca), token, project, client, session, signed_in)
        finally:
            for process in reversed(started):
                process.terminate()
                try:
                    process.wait(10)
                except subprocess.TimeoutExpired:
                    process.kill()
