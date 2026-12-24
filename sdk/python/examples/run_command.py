"""Runs a command on the hosts with a tag: run_command.py env=prod uptime

The token needs projects:read, hosts:read and hosts:exec."""

import sys

from platypus_client import Client

tag, command, *args = sys.argv[1:]

for r in Client().exec(command, *args, tags=[tag]).results():
    print(f"== {r.host}: {r.state}")
    print(r.stdout + r.stderr + r.error, end="")
