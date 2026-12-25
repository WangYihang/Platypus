"""The code of docs/sdk.md: guide.py web-1

The token needs projects:read, hosts:read, hosts:exec, files:read and files:write."""

import sys

from platypus_client import Client, errors

client = Client()

host = client.host(sys.argv[1])  # its name, such as web-1
result = host.exec("uname", "-r")
print(result.exit_code, result.stdout)

task = client.exec("uptime", tags=["role=web"])
for result in task.results():
    print(result.host, result.state, result.stdout)

host.download("/etc/hosts", "hosts.txt", replace=True)
host.upload("hosts.txt", "/tmp/hosts-copy.txt", replace=True)

try:
    print(host.exec("df", "-h").stdout)
except errors.Offline:
    print(host.name, "is offline")
