import os
import secrets
import stat
from pathlib import Path
from typing import BinaryIO

import urllib3

from . import errors
from .api import Api, check
from .copying import TRIES, passes, pause

NEW_FILE_MODE = 0o666  # less the umask


def download(api: Api, project: str, agent: str, remote: str, local: str | os.PathLike[str], replace: bool) -> None:
    target, mode = _target(local, replace)
    part = target.with_name(f"{target.name}.part-{secrets.token_hex(4)}")
    f = open(part, "xb", opener=lambda path, flags: os.open(path, flags, NEW_FILE_MODE if mode is None else mode))
    try:
        with f:
            _Download(api, project, agent, remote, f).run()
        if mode is not None:
            part.chmod(mode)  # without the umask
        _target(local, replace)  # it may have appeared meanwhile
        part.replace(target)
    except BaseException:  # Ctrl+C too
        part.unlink()
        raise


def _target(local: str | os.PathLike[str], replace: bool) -> tuple[Path, int | None]:
    """The file to write, behind a link, and its permissions if it is there."""
    path = Path(local)
    if not os.path.lexists(path):
        return path, None
    if not replace:
        raise FileExistsError(f"{path} is there already; use replace=True")
    path = path.resolve(strict=True)
    mode = path.stat().st_mode
    if not stat.S_ISREG(mode):
        raise errors.PlatypusError(f"{path} is not a file")
    return path, stat.S_IMODE(mode)


class _Download:
    """One download, over one connection after the other."""

    def __init__(self, api: Api, project: str, agent: str, remote: str, to: BinaryIO) -> None:
        self.api, self.project, self.agent, self.remote, self.to = api, project, agent, remote, to
        self.id = ""  # of the transfer
        self.at = 0  # what is written

    def run(self) -> None:
        """After a broken connection it goes on where it was. That the file is
        still the same is for the server to check."""
        tries = 0
        while True:
            before = self.at
            try:
                return self._next()
            except errors.PlatypusError as e:
                if self.at > before:
                    tries = 0
                if not self.id or not passes(e, tries + 1) or tries >= TRIES:
                    raise
            pause(tries)
            tries += 1

    def _next(self) -> None:
        """Asks for the rest and writes it."""
        answer = self._ask()
        try:
            while data := _read(answer):
                self.to.write(data)
                self.at += len(data)
        finally:
            answer.close()

    def _ask(self) -> urllib3.HTTPResponse:
        go_on = {"range": f"bytes={self.at}-", "x_transfer_id": self.id} if self.id else {}
        answer: urllib3.HTTPResponse = self.api.fs_download_without_preload_content(
            self.project, self.agent, self.remote, **go_on  # type: ignore[arg-type]
        )
        check(answer)
        id = answer.headers.get("X-Transfer-Id", "")
        if self.id and (id != self.id or answer.status != 206):
            answer.close()
            raise errors.PlatypusError(f"{self.remote}: the connection broke, and this server is too old to go on")
        self.id = id
        return answer


def _read(answer: urllib3.HTTPResponse) -> bytes:
    try:
        return answer.read1(1 << 16)
    except urllib3.exceptions.HTTPError as e:
        raise errors.ConnectionFailed(f"the connection broke: {e}") from e
