"""Works with the hosts of a Platypus server (version 2): run commands, copy
files, read alerts.

    from platypus_client import Client

    client = Client("https://platypus.example.com", token)
    print(client.host("web-1").exec("uname", "-r").stdout)

What has no call here is a method of client.api.
"""

from . import errors, models
from ._generated import __version__
from .alerts import Alert, Problem
from .client import Client
from .hosts import File, Host
from .tasks import Result, Task
from .terminal import Terminal

__all__ = ["Alert", "Client", "File", "Host", "Problem", "Result", "Task", "Terminal", "__version__", "errors", "models"]
