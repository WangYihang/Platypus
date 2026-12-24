"""Lists the hosts of every project. The token needs projects:read and hosts:read."""

from platypus_client import Client

client = Client()  # PLATYPUS_SERVER and PLATYPUS_TOKEN

for project in client.projects():
    for host in client.project(project).hosts():
        print(project, host.name, "online" if host.online else "offline")
