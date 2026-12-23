"""Prints the open security findings: findings.py <project id>. The token needs hosts:read."""

import os
import sys

from platypus_client import Client

client = Client(os.environ["PLATYPUS_URL"], os.environ["PLATYPUS_TOKEN"], ca_file=os.environ.get("PLATYPUS_CA"))

for page in client.pages(client.list_security_findings, sys.argv[1], limit=200):
    for finding in page.findings or []:
        print(finding.severity, finding.host_name, finding.title)
