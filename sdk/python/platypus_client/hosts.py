import stat
from collections.abc import Iterator
from dataclasses import dataclass, field
from datetime import UTC, datetime
from os import PathLike
from typing import TYPE_CHECKING

from . import errors, models
from .download import download
from .tasks import Result
from .terminal import Terminal, open_terminal
from .upload import upload

if TYPE_CHECKING:
    from .client import Client

EXEC_TIMEOUT_MS = 5 * 60 * 1000  # the most that the server allows
MAX_READ_FILE = 16 << 20


@dataclass(frozen=True)
class File:
    """An entry of a directory."""

    name: str
    size: int
    mode: int
    """Type and permissions, for the functions of stat. 0 if the host has none."""
    modified: datetime
    link_to: str
    """Where a symbolic link leads."""

    @property
    def is_dir(self) -> bool:
        return stat.S_ISDIR(self.mode)


@dataclass(frozen=True)
class Host:
    """One host, as it was when it was asked for."""

    id: str
    agent_id: str
    """What some operations of Client.api want in place of id."""
    name: str
    """Its alias, or else its hostname."""
    os: str
    address: str
    online: bool
    tags: dict[str, str]
    """The value may be empty."""
    last_seen: datetime | None
    _client: "Client" = field(repr=False, compare=False)

    @classmethod
    def _of(cls, client: "Client", h: models.HostResponse) -> "Host":
        return cls(
            id=h.id or "", agent_id=h.agent_id or "", name=h.primary_alias or h.hostname or h.id or "",
            os=h.os or "", address=h.primary_ip or "", online=bool(h.online),
            tags={t.key or "": t.value or "" for t in h.tags or []},
            last_seen=datetime.fromisoformat(h.last_seen_at) if h.last_seen_at else None, _client=client,
        )

    def exec(self, command: str, *args: str) -> Result:
        """Runs a program and waits for it. After 5 minutes it is stopped, with
        exit code -1. There is no shell: use exec("sh", "-c", line) for one. An
        exit code other than 0 is a result, no error."""
        r = self._client.api.exec_(
            self._client.project_id, self.agent_id,
            models.V2RPCExecBody(command=command, args=list(args), timeout_ms=EXEC_TIMEOUT_MS),
        )
        if r.error:
            raise errors.NotRun(f"{self.name}: the command did not run: {r.error}")
        return Result(
            host=self.name, host_id=self.id, state="failed" if r.exit_code else "succeeded",
            exit_code=r.exit_code or 0, stdout=r.stdout or "", stderr=r.stderr or "",
            truncated=bool(r.stdout_truncated or r.stderr_truncated),
        )

    def terminal(self, columns: int, rows: int, *, shell: str = "", container: str = "") -> Terminal:
        """Starts a shell in a terminal of this size, for a program that answers
        questions or stays in a directory. For one command take exec; a person
        takes platypus-cli terminal. It returns once the shell runs, so nothing
        that is written gets lost. shell is a program such as /bin/zsh; without it
        the usual one of the host starts. container is the name or the full ID of a
        container of the host to start it in."""
        return open_terminal(self._client.api, self._client.project_id, self.agent_id, columns, rows, shell, container)

    def files(self, dir: str) -> Iterator[File]:
        """The entries of a directory."""
        api = self._client.api
        for page in api.pages(api.fs_list, self._client.project_id, self.agent_id, dir, limit=200):
            if not page.complete and not page.next_cursor:
                raise errors.PlatypusError(f"{self.name}: the agent is too old to list all of {dir}")
            for e in page.entries or []:
                yield File(
                    name=e.name or "", size=e.size or 0, mode=e.mode or 0, link_to=e.symlink_target or "",
                    modified=datetime.fromtimestamp((e.mtime_unix_nano or 0) / 1e9, UTC),
                )

    def read_file(self, path: str) -> bytes:
        """The contents of a file of at most 16 MiB."""
        data = self._client.api.fs_download(self._client.project_id, self.agent_id, path, length=MAX_READ_FILE + 1)
        if len(data) > MAX_READ_FILE:
            raise errors.PlatypusError(f"{path}: larger than 16 MiB; use download")
        return data

    def upload(self, local: str | PathLike[str], remote: str, *, replace: bool = False) -> None:
        """Copies the file local to remote, an absolute path on the host. It is
        sent in parts and goes on after a broken connection. remote appears once
        all of it is there. If there is one already, that is
        errors.AlreadyExists, unless replace is set."""
        upload(self._client.api, self._client.project_id, self.agent_id, local, remote, replace)

    def download(self, remote: str, local: str | PathLike[str], *, replace: bool = False) -> None:
        """Copies the file remote on the host to local. It goes on after a broken
        connection, unless the file changed meanwhile. local appears once all of
        it is there. If there is one already, that is a FileExistsError, unless
        replace is set; then it keeps its permissions."""
        download(self._client.api, self._client.project_id, self.agent_id, remote, local, replace)
