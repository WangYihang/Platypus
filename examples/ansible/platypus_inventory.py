#!/usr/bin/env python3
"""The hosts of a Platypus project as an Ansible inventory, in a group for each tag.

Reads PLATYPUS_SERVER, PLATYPUS_PROJECT, and PLATYPUS_TOKEN or PLATYPUS_TOKEN_FILE;
PLATYPUS_CA is the CA certificate of a server that has its own.
"""

import json
import os
import re
import ssl
import sys
import urllib.parse
import urllib.request
from collections import Counter
from pathlib import Path


def hosts():
    url = f"{os.environ['PLATYPUS_SERVER']}/api/v1/projects/{os.environ['PLATYPUS_PROJECT']}/hosts"
    token = os.environ.get("PLATYPUS_TOKEN") or Path(os.environ["PLATYPUS_TOKEN_FILE"]).read_text().strip()
    context = ssl.create_default_context(cafile=os.environ.get("PLATYPUS_CA"))
    query = {"limit": 200}
    while True:
        request = urllib.request.Request(f"{url}?{urllib.parse.urlencode(query)}", headers={"Authorization": f"Bearer {token}"})
        with urllib.request.urlopen(request, context=context, timeout=30) as answer:
            page = json.load(answer)
        yield from page["hosts"]
        if not (cursor := page.get("next_cursor")):
            return
        query["cursor"] = cursor


def inventory():
    groups, variables, tag_of = {}, {}, {}
    approved = [host for host in hosts() if host["approval_status"] == "approved"]
    names = Counter(host.get("hostname") for host in approved)
    for host in approved:
        name = host.get("hostname")
        if not name or names[name] > 1:
            print(f"left out: host {host['id']}, as its name {name!r} is not unique", file=sys.stderr)
            continue
        variables[name] = {
            "platypus_id": host["id"],
            "platypus_online": host["online"],
            "platypus_os": host.get("os"),
            "platypus_address": host.get("primary_ip"),
        }
        groups.setdefault("platypus", []).append(name)
        for tag in host.get("tags") or []:
            text = f"{tag['key']}={tag['value']}" if tag.get("value") else tag["key"]
            group = "tag_" + re.sub(r"\W", "_", text, flags=re.ASCII)
            if tag_of.setdefault(group, text) != text:
                sys.exit(f"the tags {tag_of[group]} and {text} would both be the group {group}")
            groups.setdefault(group, []).append(name)
    return {"_meta": {"hostvars": variables}, **{group: {"hosts": members} for group, members in groups.items()}}


if __name__ == "__main__":
    print(json.dumps(inventory() if "--list" in sys.argv else {}, indent=2))
