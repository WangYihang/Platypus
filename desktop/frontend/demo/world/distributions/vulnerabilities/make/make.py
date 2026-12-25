#!/usr/bin/env python3
"""Writes ../debian.txt, ../ubuntu.txt and ../rocky.txt: the known vulnerabilities of all versions
in the package lists of the demo, as the product finds them in the data of the distributions.

    make.py <directory for some 200 MB of downloads>

A block is "@source package=version ...", then "severity repair repair-with-Pro CVE ...", with - for none."""

import json, lzma, os, re, subprocess, sys
from pathlib import Path
from urllib.request import urlretrieve

HERE = Path(__file__).resolve().parent
LISTS, ROOT = HERE.parents[1], HERE.parents[6]
OSV, DEBIAN, UBUNTU = "https://osv-vulnerabilities.storage.googleapis.com", "https://deb.debian.org", "http://archive.ubuntu.com/ubuntu/dists"
DATA = {"debian.zip": f"{OSV}/Debian/all.zip", "rocky.zip": f"{OSV}/Rocky%20Linux/all.zip", "ubuntu.tar.xz": "https://security-metadata.canonical.com/osv/osv-all.tar.xz"}
# They say what a package was built from.
INDEXES = {
    "debian": [f"{DEBIAN}/debian/dists/bookworm/main", f"{DEBIAN}/debian-security/dists/bookworm-security/main"],
    "ubuntu": [f"{UBUNTU}/{suite}/{part}" for suite in ("noble", "noble-updates") for part in ("main", "universe")],
    "rocky": [],
}

# Rocky has no such index in one file, and these are all it takes.
ROCKY = {"glibc-common": "glibc", "grub2-common": "grub2", "kernel-core": "kernel", "libcurl": "curl", "openssh-clients": "openssh", "openssh-server": "openssh", "openssl-libs": "openssl",
         "python3": "python3.9", "python3-libs": "python3.9", "rpm-libs": "rpm", "rsync-daemon": "rsync", "sqlite-libs": "sqlite", "vim-minimal": "vim"}


def fetch(url: str, file: Path) -> Path:
    if not file.exists():
        urlretrieve(url, file)
    return file


def sources(platform: str, folder: Path) -> dict[str, list[tuple[str, str, str | None]]]:
    known: dict[str, list[tuple[str, str, str | None]]] = {}
    for i, url in enumerate(INDEXES[platform]):
        text = lzma.open(fetch(f"{url}/binary-amd64/Packages.xz", folder / f"{platform}{i}.xz"), "rt").read()
        for stanza in text.split("\n\n"):
            has = dict(line.split(": ", 1) for line in stanza.split("\n") if ": " in line and line[0] != " ")
            if name := has.get("Package"):
                source, version = re.match(r"(\S+)(?: \((.*)\))?", has.get("Source", name)).groups()
                known.setdefault(name, []).append((has["Version"], source, version))
    return known


def kernels(platform: str) -> list[tuple[str, str]]:
    ends = {"debian": "amd64", "ubuntu": "generic"}
    found = re.search(r'kernels: \["(.*?)", "(.*?)", "(.*?)", "(.*?)"\]', (LISTS / f"{platform}.ts").read_text())
    a, b, c, d = found.groups() if found else [""] * 4
    return [(f"linux-image-{a}-{ends[platform]}", b), (f"linux-image-{c}-{ends[platform]}", d)] if found else []


def installed(platform: str, folder: Path) -> list[dict[str, str]]:
    known, out = sources(platform, folder), []
    lines = [line.removesuffix(" all").split() for line in (LISTS / f"{platform}.txt").read_text().splitlines() if line and line[0] != "["]
    for name, version in [*((w[0], v.replace("!", "")) for w in lines for v in w[1:]), *kernels(platform)]:
        package = {"name": name, "value": version}
        if name.startswith("linux-image"):
            package["source"] = "linux"
        elif platform == "rocky":
            package["source"] = ROCKY.get(name, name)
        elif name in known:
            _, source, built = next((k for k in known[name] if k[0] == version), known[name][-1])
            exact = any(k[0] == version for k in known[name])
            package |= {"source": source, "source_version": (built if exact else re.sub(r"\+b\d+$", "", version)) or ""}
        out.append(package)
    return out


def blocks(found: dict[str, list[dict]]) -> str:
    same: dict[tuple, list[str]] = {}
    for package, items in sorted(found.items()):
        for item in items or []:
            rows: dict[tuple[str, str, str], list[str]] = {}
            for f in item["Found"]:
                rows.setdefault((f["Severity"] or "-", f["Fixed"] or "-", f["Pro"] or "-"), []).append(f["ID"].split("CVE-")[-1])
            same.setdefault((item["Package"], tuple((*k, *sorted(ids)) for k, ids in sorted(rows.items()))), []).append(package)
    return "".join(f"@{item} {' '.join(packages)}\n" + "".join(" ".join(row) + "\n" for row in rows) for (item, rows), packages in sorted(same.items()))


def main() -> None:
    folder = Path(sys.argv[1]).resolve()
    for file, url in DATA.items():
        fetch(url, folder / file)
    for platform in INDEXES:
        (folder / f"{platform}.json").write_text(json.dumps(installed(platform, folder)))
    overlay = folder / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(ROOT / "internal/vulnerabilities/demo_test.go"): str(HERE / "list_test.go.txt")}}))
    subprocess.run(["go", "test", "-count=1", "-overlay", overlay, "-run", "TestListForDemo", "./internal/vulnerabilities"], cwd=ROOT, env={**os.environ, "DEMO_DIR": str(folder)}, check=True)
    for platform in INDEXES:
        (HERE.parent / f"{platform}.txt").write_text(blocks(json.loads((folder / f"{platform}.found.json").read_text())))


main()
