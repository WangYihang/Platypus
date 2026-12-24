from dataclasses import dataclass
from datetime import UTC, datetime

from . import models


@dataclass(frozen=True)
class Alert:
    """Something that a rule of the project noticed on a host."""

    id: str
    kind: str
    severity: str
    state: str
    host: str
    """The name it had when the alert opened."""
    host_id: str
    title: str
    detail: str
    count: int
    """How often it happened."""
    opened: datetime
    last_seen: datetime

    @classmethod
    def _of(cls, a: models.AlertView) -> "Alert":
        return cls(
            id=a.id or "", kind=a.kind or "", severity=a.severity or "", state=a.state or "",
            host=a.hostname or "", host_id=a.host_id or "", title=a.title or "", detail=a.detail or "", count=a.count or 0,
            opened=_time(a.opened_at_ms, 1000), last_seen=_time(a.last_seen_at_ms, 1000),
        )


@dataclass(frozen=True)
class Problem:
    """Something that is broken on a host now."""

    kind: str
    severity: str
    host: str
    """Empty for a problem of every host."""
    host_id: str
    title: str
    detail: str
    remedy: str
    """What to do."""
    since: datetime

    @classmethod
    def _of(cls, p: models.Problem) -> "Problem":
        return cls(
            kind=p.kind or "", severity=p.severity or "", host=p.hostname or "", host_id=p.host_id or "",
            title=p.title or "", detail=p.detail or "", remedy=p.remediation or "", since=_time(p.first_seen_unix, 1),
        )


def _time(value: int | None, per_second: int) -> datetime:
    return datetime.fromtimestamp((value or 0) / per_second, UTC)
