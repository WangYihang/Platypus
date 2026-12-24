"""Prints the open security findings. The token needs projects:read and hosts:read.

They have no call of their own: client.api has every operation of the REST API."""

from platypus_client import Client

client = Client()

for page in client.api.pages(client.api.list_security_findings, client.project_id, limit=200):
    for finding in page.findings or []:
        print(finding.severity, finding.host_name, finding.title)
