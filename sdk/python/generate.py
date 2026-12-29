"""Generates platypus_client/_generated from docs/swagger.json.

Needs Java 11 or newer. Run it with `scripts/task gen -- python`.
"""

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from collections import Counter
from pathlib import Path
from typing import Any

from packaging.version import Version

HERE = Path(__file__).resolve().parent
SPEC = HERE.parent.parent / "docs" / "swagger.json"
OUT = HERE / "platypus_client" / "_generated"

# Besides those that only a page of the web UI needs (x-web-ui); the Go client
# leaves out the same (scripts/api_types).
LEFT_OUT = {
    "open_terminal": "a WebSocket",
    "attach_terminal": "a WebSocket",
    "connect_tunnel": "a WebSocket",
    "dispatch": "bulk_exec does more",
    "list_hosts_by_tag": "list_hosts does more",
}

# Words that Python or pydantic uses, or that the generator renames otherwise.
NAMES = ["async=async_", "from=from_", "copy=copy_"]


def spec_hash() -> str:
    """What the generated code depends on: the API and this script."""
    return hashlib.sha256(SPEC.read_bytes() + Path(__file__).read_bytes()).hexdigest()


def short_names(definitions: dict[str, Any]) -> dict[str, str]:
    """internal_api.hostResponse becomes HostResponse. Where two packages
    have the same name, both get the package in front. A generic type,
    operations.ReportList-operations_AlertView, becomes ReportListAlertView.
    The web UI names them the same way (scripts/api_types)."""

    def words(name: str) -> list[str]:
        return [w[0].upper() + w[1:] for w in re.split(r"[./_]", name)]

    count = Counter(words(full)[-1].lower() for full in definitions if "-" not in full)

    def short(name: str) -> str:
        package, last = words(name)[-2:]
        return package + last if count[last.lower()] > 1 else last

    names = {full: "".join(map(short, full.split("-"))) for full in definitions}
    if len(set(names.values())) != len(names):
        sys.exit("two types of the API have the same short name")
    return names


def sent_types(spec: dict[str, Any]) -> set[str]:
    """The types that a request has in its body, with all they contain."""
    found: set[str] = set()

    def walk(node: Any) -> None:
        if isinstance(node, dict):
            name = str(node.get("$ref", "")).removeprefix("#/definitions/")
            if name in spec["definitions"] and name not in found:
                found.add(name)
                walk(spec["definitions"][name])
        for child in node.values() if isinstance(node, dict) else node if isinstance(node, list) else ():
            walk(child)

    for path in spec["paths"].values():
        for operation in path.values():
            walk(operation.get("parameters"))
    return found


def in_client(operation: dict[str, Any]) -> bool:
    return not operation.get("x-web-ui") and operation["operationId"] not in LEFT_OUT


def prepare(spec: dict[str, Any]) -> dict[str, Any]:
    spec["paths"] = {
        path: {method: o for method, o in operations.items() if in_client(o)} for path, operations in spec["paths"].items()
    }
    names = short_names(spec["definitions"])

    def walk(node: Any) -> Any:
        if isinstance(node, list):
            return [walk(n) for n in node]
        if not isinstance(node, dict):
            return node
        # The API may answer with new values at any time (docs/api.md);
        # the generated code would refuse them.
        node = {k: walk(v) for k, v in node.items() if k != "enum" or "in" in node}
        if isinstance(ref := node.get("$ref"), str):
            node["$ref"] = "#/definitions/" + names[ref.removeprefix("#/definitions/")]
        # A field of any type; the generator would take it for an object.
        for field in node.get("properties", {}).values():
            if not field.keys() & {"type", "$ref", "allOf"}:
                field["$ref"] = "#/definitions/AnyValue"
        for key in ("items", "additionalProperties"):
            if node.get(key) in ({}, True):
                node[key] = {"$ref": "#/definitions/AnyValue"}
        return node

    # An older server does not send a field that is new here, and the generated
    # code would refuse its whole answer.
    for name in spec["definitions"].keys() - sent_types(spec):
        spec["definitions"][name].pop("required", None)
    spec["paths"] = walk(spec["paths"])
    spec["definitions"] = {names[k]: walk(v) for k, v in spec["definitions"].items()}
    spec["definitions"]["AnyValue"] = {}
    # One class with every operation: their names are unique.
    for path in spec["paths"].values():
        for operation in path.values():
            operation["tags"] = ["Generated"]
            # An export is CSV unless asked for JSON: the caller gets the bytes.
            if "text/csv" in operation.get("produces", []):
                operation["responses"]["200"]["schema"] = {"type": "file"}
            # The contents of a file are bytes; the generator would take only text.
            if "application/octet-stream" in operation.get("consumes", []):
                next(p for p in operation["parameters"] if p["in"] == "body")["schema"]["format"] = "byte"
    return spec


def generate(version: str) -> None:
    with tempfile.TemporaryDirectory() as tmp:
        prepared = Path(tmp, "spec.json")
        prepared.write_text(json.dumps(prepare(json.loads(SPEC.read_text()))))
        command = [
            str(Path(sys.executable).with_name("openapi-generator-cli")), "generate",
            "-g", "python", "-i", str(prepared), "-o", tmp + "/out",
            "--global-property", "apis,models,supportingFiles,apiDocs=false,modelDocs=false,apiTests=false,modelTests=false",
            "--additional-properties",
            f"packageName=platypus_client._generated,packageVersion={version},hideGenerationTimestamp=true",
            "--name-mappings", ",".join(NAMES),
            "--parameter-name-mappings", ",".join(NAMES),
            "--schema-mappings", "AnyValue=object",
            "--operation-id-name-mappings", "exec=exec_",
        ]
        done = subprocess.run(command, capture_output=True, text=True, env={**os.environ, "TZ": "UTC"})
        if done.returncode != 0:
            sys.exit(done.stdout + done.stderr)
        shutil.rmtree(OUT, ignore_errors=True)
        shutil.copytree(Path(tmp, "out", "platypus_client", "_generated"), OUT)
    # "as X" says that the names are meant to be imported from here.
    models = OUT / "models" / "__init__.py"
    models.write_text(re.sub(r"import (\w+)$", r"import \1 as \1", models.read_text(), flags=re.M))
    (OUT / "spec_hash.py").write_text(f'SPEC_HASH = "{spec_hash()}"\n')
    print(f"generated {sum(1 for _ in OUT.rglob('*.py'))} files, version {version}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", default="0.0.0.dev0", help="version of the package, such as v2.0.0-rc.1")
    generate(str(Version(parser.parse_args().version)))
