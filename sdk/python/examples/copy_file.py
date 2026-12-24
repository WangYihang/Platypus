"""Copies a file to the hosts with a tag, and replaces it there: copy_file.py env=prod nginx.conf /etc/nginx/nginx.conf

The token needs projects:read, hosts:read and files:write."""

import sys

from platypus_client import Client

tag, local, remote = sys.argv[1:]

for host in Client().hosts(tags=[tag], status="online"):
    host.upload(local, remote, replace=True)
    print(host.name)
