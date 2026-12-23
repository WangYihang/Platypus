"""Lists the hosts of every project. The token needs projects:read and hosts:read."""

import os

from platypus_client import Client

client = Client(os.environ["PLATYPUS_URL"], os.environ["PLATYPUS_TOKEN"], ca_file=os.environ.get("PLATYPUS_CA"))

for project in client.list_projects().projects or []:
    for page in client.pages(client.list_hosts, project.id, limit=200):
        for host in page.hosts or []:
            print(project.name, host.hostname, "online" if host.online else "offline")
