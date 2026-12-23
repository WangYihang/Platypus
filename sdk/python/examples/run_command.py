"""Runs a command on the hosts with a tag: run_command.py <project id> env=prod uptime

The token needs hosts:read and hosts:exec."""

import base64
import os
import sys

from platypus_client import Client
from platypus_client.models import BulkExecRequest

client = Client(os.environ["PLATYPUS_URL"], os.environ["PLATYPUS_TOKEN"], ca_file=os.environ.get("PLATYPUS_CA"))
project, tag, command, *args = sys.argv[1:]

hosts = [h for page in client.pages(client.list_hosts, project, tag=[tag], limit=200) for h in page.hosts or []]
if not hosts:
    sys.exit(f"no host has the tag {tag}")

request = BulkExecRequest(agent_ids=[h.agent_id or "" for h in hosts], command=command, args=args, async_=True)
task = client.wait_for_task(project, client.bulk_exec(project, request))

for page in client.pages(client.bulk_task_hosts, project, task.id):
    for row in page.hosts or []:
        print(f"== {row.hostname}: {row.state}")
        result = client.bulk_task_host(project, task.id, row.seq).result
        if result:
            print(base64.b64decode(result.stdout or "").decode(errors="replace"), end="")
