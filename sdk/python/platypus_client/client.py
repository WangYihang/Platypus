import copy
import os
from collections.abc import Iterator
from urllib.parse import urlsplit

from . import errors
from .alerts import Alert, Problem
from .api import Api, trust
from .filters import Filter, Tags, values
from .hosts import EXEC_TIMEOUT_MS, Host
from .models import (
    AlertAcknowledgeRequest,
    BulkExecRequest,
    BulkTaskView,
    HostResponse,
    IssueInstallRequest,
    ProjectResponse,
)
from .tasks import Task

PAGE = 200  # the most that the server gives


class Client:
    """Works with one project of one server.

    address      https://platypus.example.com
    token        a personal access token (pat_...)
    project      name or id; not needed if the token sees only one
    ca_file      the server's certificate authority, if it is not a public one
    timeout      seconds to wait for an answer; a command may take 5 minutes
    retries      how often to repeat a call that is safe to repeat

    Client() takes the first four from PLATYPUS_SERVER, PLATYPUS_TOKEN,
    PLATYPUS_PROJECT and PLATYPUS_CA. With an address it reads none of them.
    """

    api: Api
    """Every operation of the REST API."""

    def __init__(
        self,
        address: str = "",
        token: str = "",
        *,
        project: str = "",
        ca_file: str | None = None,
        timeout: float = 330,
        retries: int = 3,
    ) -> None:
        if not address and not token:
            address, token = os.environ.get("PLATYPUS_SERVER", ""), os.environ.get("PLATYPUS_TOKEN", "")
            project = project or os.environ.get("PLATYPUS_PROJECT", "")
            ca_file = ca_file or os.environ.get("PLATYPUS_CA") or None
        if not address or not token:
            raise ValueError("no server: set PLATYPUS_SERVER and PLATYPUS_TOKEN, or give an address and a token")
        if ca_file:
            trust(ca_file)  # a wrong file shows here, not at the first call
        self.api = Api(address, token, ca_file=ca_file, timeout=timeout, retries=retries)
        self._address, self._project, self._project_id = address, project, ""

    def projects(self) -> list[str]:
        """The names of the projects that the token sees."""
        return [p.name or "" for p in self.api.list_projects().projects or []]

    def project(self, name: str) -> "Client":
        """The same client for another project, by name or id. Whether there is
        one shows at the first call."""
        other = copy.copy(self)
        other._project, other._project_id = name, ""
        return other

    @property
    def project_id(self) -> str:
        """The id of the client's project, for the operations of api."""
        if not self._project_id:
            self._project_id = _pick_project(self.api.list_projects().projects or [], self._project)
        return self._project_id

    def hosts(self, *, tags: Tags = (), text: str = "", status: str = "") -> Iterator[Host]:
        """The hosts that match all that is given, ordered by name.

        tags     role=web, or role for any value; one or several
        text     a part of the name, id, address or system
        status   online, offline, pending or rejected, or several with commas
        """
        chosen = Filter(tags, text, status)
        chosen.check()
        return (Host._of(self, h) for h in self._list_hosts(chosen))

    def _list_hosts(self, chosen: Filter) -> Iterator[HostResponse]:
        for page in self.api.pages(
            self.api.list_hosts, self.project_id,
            tag=chosen.tag_list or None, q=chosen.text or None, status=values(chosen.status), limit=PAGE,
        ):
            yield from page.hosts or []

    def host(self, name: str) -> Host:
        """The host with this alias, hostname or id."""
        found = []
        for h in self._list_hosts(Filter(text=name)) if name.strip() else ():
            if name in (h.id, h.agent_id):
                return Host._of(self, h)
            if name in (h.hostname, h.primary_alias):
                found.append(Host._of(self, h))
        if not found:
            raise errors.not_found(f"no host has the name {name!r}")
        if len(found) > 1:
            raise errors.Ambiguous(f"several hosts have the name {name!r}; use the id of one: {', '.join(h.id for h in found)}")
        return found[0]

    def install_command(self, os: str, *, skip_tls_verify: bool = False) -> str:
        """A command that installs the agent on a new host: for sh on linux and
        darwin, for PowerShell on windows. It works once and for a limited time,
        and it is a secret. Someone has to approve the host then.

        With skip_tls_verify the new host does not check the server's
        certificate. A server with its own certificate authority needs that,
        unless the host trusts the authority. Whoever is in between can then
        give the host another program: only for a network that you trust."""
        tool = {"linux": "curl", "darwin": "curl", "windows": "powershell"}.get(os)
        if not tool:
            raise ValueError(f"no agent for {os!r}: want linux, darwin or windows")
        project = self.project_id
        endpoint = self.api.get_server_info().public_addr or _host_and_port(self._address)
        link = self.api.issue_install_artifact(project, IssueInstallRequest(server_endpoint=endpoint, target_os=os))
        command = ((link.install_commands if skip_tls_verify else link.install_commands_strict) or {}).get(tool)
        if not command:
            raise errors.PlatypusError(f"the server gave no command for {tool}")
        return command

    def exec(
        self, command: str, *args: str, tags: Tags = (), text: str = "", status: str = "", all: bool = False
    ) -> Task:
        """Starts a program on every host that matches (see hosts), and does not
        wait: task.results() does. Every host must be asked for with all=True.

        Hosts that wait for approval or were rejected are left out: compare with
        hosts() to see which. More than 500 hosts are an error, and none gets
        the command."""
        chosen = Filter(tags, text, status, all)
        chosen.check_for_many()
        agents = [h.agent_id for h in self._list_hosts(chosen) if h.agent_id and h.approval_status == "approved"]
        if not agents:
            raise errors.not_found(f"no host matches {chosen}")
        started: object = self.api.bulk_exec(self.project_id, BulkExecRequest(
            agent_ids=agents, command=command, args=list(args), async_=True,
            timeout_ms=EXEC_TIMEOUT_MS, selector=str(chosen),
        ))
        if not isinstance(started, BulkTaskView):  # it would be the results of a call without async_
            raise errors.PlatypusError("not the answer of a Platypus server of this version: no task")
        return Task._of(self, started)

    def task(self, id: str) -> Task:
        """A task from before."""
        return Task._of(self, self.api.bulk_task_get(self.project_id, id))

    def tasks(self) -> Iterator[Task]:
        """The tasks of the project, the newest first."""
        for page in self.api.pages(self.api.bulk_task_list, self.project_id, limit=PAGE):
            for t in page.tasks or []:
                yield Task._of(self, t)

    def alerts(self, *, state: str = "", severity: str = "", host: str = "") -> Iterator[Alert]:
        """The alerts that match all that is given, the last seen first.

        state      open, acknowledged or resolved, or several with commas
        severity   critical, high, medium, low or info, or several with commas
        host       by name or id
        """
        host_id = self.host(host).id if host else None
        for page in self.api.pages(
            self.api.list_alerts, self.project_id,
            state=state or None, severity=severity or None, host_id=host_id, limit=PAGE,
        ):
            for a in page.alerts or []:
                yield Alert._of(a)

    def acknowledge(self, *alerts: Alert) -> None:
        """Marks open alerts as seen. Without any it does nothing."""
        for i in range(0, len(alerts), PAGE):
            self.api.acknowledge_alerts(self.project_id, AlertAcknowledgeRequest(ids=[a.id for a in alerts[i : i + PAGE]]))

    def problems(self, *, kind: str = "", severity: str = "", host: str = "", tag: str = "") -> Iterator[Problem]:
        """What is broken on the hosts and nobody marked as expected, the worst
        first.

        kind       hardware, services or backups, or several with commas
        severity   critical, high, medium, low or info, or several with commas
        host       by name or id
        tag        of the host: role=web, or role for any value
        """
        if tag:
            Filter(tag).check()
        return self._problems(values(kind), values(severity), host, tag)

    def _problems(self, kind: list[str] | None, severity: list[str] | None, host: str, tag: str) -> Iterator[Problem]:
        host_id = self.host(host).id if host else None
        for page in self.api.pages(
            self.api.list_problems, self.project_id,
            host_id=host_id, kind=kind, severity=severity, tag=tag or None, limit=PAGE,
        ):
            for p in page.problems or []:
                yield Problem._of(p)


def _pick_project(all: list[ProjectResponse], name: str) -> str:
    found = [p for p in all if not name or name in (p.id, p.name, p.slug)]
    if not found:
        raise errors.not_found(f"no project has the name {name!r}" if name else "the token sees no project")
    if len(found) > 1:
        names = ", ".join(f"{p.name} ({p.id})" for p in found)
        what = f"several projects have the name {name!r}; use the id of one" if name else "there are several projects; name one"
        raise errors.Ambiguous(f"{what}: {names}")
    return found[0].id or ""


def _host_and_port(address: str) -> str:
    url = urlsplit(address)
    host = f"[{url.hostname}]" if ":" in (url.hostname or "") else url.hostname
    return f"{host}:{url.port or (443 if url.scheme == 'https' else 80)}"
