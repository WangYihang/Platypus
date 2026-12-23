"""Client for the REST API of a Platypus server (version 2).

    from platypus_client import Client

    client = Client("https://platypus.example.com", token)
    for page in client.pages(client.list_hosts, project, limit=200):
        for host in page.hosts or []:
            print(host.hostname)
"""

from . import errors, models
from ._generated import __version__
from .client import Client

__all__ = ["Client", "__version__", "errors", "models"]
