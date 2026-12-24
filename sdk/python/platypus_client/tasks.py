import base64
import time
from collections.abc import Iterator
from dataclasses import dataclass, field
from datetime import UTC, datetime
from typing import TYPE_CHECKING

from . import models

if TYPE_CHECKING:
    from .client import Client

OUTCOMES = "succeeded,failed,offline,cancelled,unknown"
INTERVAL = 1.0  # seconds between two questions about a task


@dataclass(frozen=True)
class Result:
    """What came of a command on one host."""

    host: str
    host_id: str
    state: str
    """succeeded or failed. In a task also offline or cancelled, where nothing
    was sent, and unknown, where the command may have run."""
    exit_code: int = 0
    stdout: str = ""
    """Text: a byte that is none is lost. Use Host.download for a file."""
    stderr: str = ""
    truncated: bool = False
    """The output was longer. A task keeps 16 KiB of each."""
    error: str = ""
    """Why it did not run, or what else went wrong."""

    @property
    def ok(self) -> bool:
        """It ran and ended with 0."""
        return self.state == "succeeded"


@dataclass(frozen=True)
class Task:
    """Something that the server does on many hosts, as it was when it was
    asked for. It goes on without this program."""

    id: str
    kind: str
    """exec, agent_upgrade, plugin_install or plugin_upgrade"""
    title: str
    finished: bool
    """Every host has its outcome."""
    hosts: int
    counts: dict[str, int]
    """The hosts in each state (Result.state)."""
    created: datetime
    _client: "Client" = field(repr=False, compare=False)

    @classmethod
    def _of(cls, client: "Client", t: models.BulkTaskView) -> "Task":
        return cls(
            id=t.id or "", kind=t.kind or "", title=t.title or "", finished=t.state == "finished", hosts=t.hosts or 0,
            counts=t.counts or {}, created=datetime.fromtimestamp((t.created_at_ms or 0) / 1000, UTC), _client=client,
        )

    def results(self) -> Iterator[Result]:
        """Waits for the task and gives the result of each host as soon as it is
        there, until all are. Called again, it gives all of them again."""
        seen = set()
        while True:
            # Asked before the hosts, so that none is missed at the end.
            finished = self._client.task(self.id).finished
            for row in self._rows():
                if row.seq not in seen:
                    seen.add(row.seq)
                    yield self._result(row)
            if finished:
                return
            time.sleep(INTERVAL)

    def _rows(self) -> Iterator[models.BulkTaskHostView]:
        api = self._client.api
        for page in api.pages(api.bulk_task_hosts, self._client.project_id, self.id, state=OUTCOMES, limit=200):
            yield from page.hosts or []

    def _result(self, row: models.BulkTaskHostView) -> Result:
        """Asks for the whole output of a host that ran a command: the list has
        only its start."""
        out = None
        if self.kind == "exec" and row.state in ("succeeded", "failed"):
            out = self._client.api.bulk_task_host(self._client.project_id, self.id, row.seq or 0).result
        return Result(
            host=row.hostname or "", host_id=row.host_id or "", state=row.state or "",
            exit_code=row.exit_code or 0, error=row.error or "",
            stdout=_text(out.stdout) if out else "", stderr=_text(out.stderr) if out else "",
            truncated=bool(out and (out.stdout_truncated or out.stderr_truncated)),
        )

    def cancel(self) -> None:
        """Stops the task for the hosts that have not started. A command that
        runs already goes on."""
        self._client.api.bulk_task_cancel(self._client.project_id, self.id)

    def retry(self) -> "Task":
        """Starts a new task for the hosts that failed or were offline. This one
        must have finished."""
        return Task._of(self._client, self._client.api.bulk_task_retry(self._client.project_id, self.id))


def _text(encoded: str | None) -> str:
    return base64.b64decode(encoded or "").decode(errors="replace")
