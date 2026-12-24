"""Which hosts a call is for."""

from collections.abc import Sequence
from dataclasses import dataclass

from .errors import FilterError

Tags = str | Sequence[str]


@dataclass(frozen=True)
class Filter:
    tags: Tags = ()
    text: str = ""
    status: str = ""
    all: bool = False

    @property
    def tag_list(self) -> list[str]:
        return [self.tags] if isinstance(self.tags, str) else list(self.tags)

    def check(self) -> None:
        """Refuses what the server would ignore, such as "role=" from a
        variable that is not set: it would reach more hosts than meant."""
        for tag in self.tag_list:
            key, equals, value = tag.partition("=")
            if not key.strip() or equals and not value:
                raise FilterError(f"the tag {tag!r} has no value; write role=web, or role for any value")
        if self.text and not self.text.strip():
            raise FilterError("the text is blank")

    def check_for_many(self) -> None:
        """check for a call that changes something on every host."""
        empty = not (self.tag_list or self.text or self.status)
        if empty and not self.all:
            raise FilterError("the filter is empty; use all=True if every host is meant")
        if self.all and not empty:
            raise FilterError("all=True goes with nothing else")
        self.check()

    def __str__(self) -> str:
        """How the activity log shows it."""
        parts = [f"tag:{tag}" for tag in self.tag_list]
        parts += [f"{name}:{value}" for name, value in (("text", self.text), ("status", self.status)) if value]
        return ",".join(parts) or "all"


def values(text: str) -> list[str] | None:
    """Splits at the commas."""
    return text.split(",") if text else None
