"""Lists the hosts of a project. The token needs projects:read and hosts:read."""

from platypus_client import Client

client = Client()  # PLATYPUS_SERVER and PLATYPUS_TOKEN

for host in client.hosts():
    print(host.name, "online" if host.online else "offline")
