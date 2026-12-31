"""The programs of docs/other-languages.md, built with its commands. Not part of
the other tests, as it needs PHP, Composer, Ruby and jq: `scripts/task test -- other-languages`."""

import json
import os
import re
import shutil
import subprocess
import sys
from importlib.metadata import version
from pathlib import Path

import openapi_generator_cli
import pytest
from conftest import ROOT, Server
from platypus_client.models import SetHostTagBody

GUIDE = (ROOT / "docs" / "other-languages.md").read_text()
JAR = "openapi-generator-cli-7.28.0.jar"


def commands(heading: str) -> list[str]:
    """The sh blocks under a heading."""
    section = re.split(r"^#{1,6} ", GUIDE.split(f"# {heading}\n")[1], maxsplit=1, flags=re.M)[0]
    return re.findall(r"^```sh\n(.*?)^```$", section, flags=re.M | re.S)


def run(script: str, folder: Path, env: dict[str, str]) -> str:
    done = subprocess.run(["bash", "-euo", "pipefail", "-c", script], cwd=folder, env=env, capture_output=True, text=True)
    assert done.returncode == 0, f"{script}\n{done.stdout[-3000:]}{done.stderr[-3000:]}"
    return done.stdout


@pytest.fixture(scope="session")
def folder(server: Server, tmp_path_factory: pytest.TempPathFactory) -> Path:
    """Where the guide is followed, with the generator and the API description."""
    folder = tmp_path_factory.mktemp("guide")
    # The one that generates the Python client, so the versions are the same.
    assert JAR in GUIDE and version("openapi-generator-cli") in JAR
    (folder / JAR).symlink_to(Path(openapi_generator_cli.__file__).with_name("openapi-generator.jar"))
    shutil.copytree(ROOT / "examples" / "clients", folder, dirs_exist_ok=True)
    *_, description = commands("Prepare")
    run(description, folder, environment(server, folder))
    return folder


def environment(server: Server, folder: Path) -> dict[str, str]:
    return {
        **os.environ,
        "PLATYPUS_SERVER": server.address,
        "PLATYPUS_TOKEN": server.token,
        "PLATYPUS_PROJECT": server.client.project_id,
        "PLATYPUS_CA": server.ca_file,
        "CURL_CA_BUNDLE": server.ca_file,
        "GEM_HOME": str(folder / "gems"),
    }


@pytest.mark.parametrize("language", ["PHP", "Ruby"])
def test_lists_the_hosts(server: Server, folder: Path, language: str) -> None:
    host = next(iter(server.client.hosts()))
    env = environment(server, folder)
    *build, program = commands(language)
    assert build
    for script in build:
        run(script, folder, {k: v for k, v in env.items() if k != "CURL_CA_BUNDLE"})
    assert run(program, folder, env) == f"{host.name} online\n"


def test_ansible_inventory(server: Server, tmp_path: Path) -> None:
    host = next(iter(server.client.hosts()))
    server.client.api.set_host_tag(server.client.project_id, host.id, SetHostTagBody(key="role", value="web"))
    token = tmp_path / "token"
    token.write_text(server.token + "\n")
    env = {**environment(server, tmp_path), "PLATYPUS_TOKEN_FILE": str(token)}
    del env["PLATYPUS_TOKEN"]
    script = ROOT / "examples" / "ansible" / "platypus_inventory.py"
    done = subprocess.run([sys.executable, script, "--list"], env=env, capture_output=True, text=True, check=True)
    inventory = json.loads(done.stdout)
    assert inventory["tag_role_web"] == inventory["platypus"] == {"hosts": [host.name]}
    assert inventory["_meta"]["hostvars"][host.name]["platypus_id"] == host.id
