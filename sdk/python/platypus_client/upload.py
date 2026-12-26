import base64
import os
import stat
import time
from collections.abc import Callable
from hashlib import sha256
from pathlib import Path
from typing import BinaryIO

from . import errors
from .api import Api
from .copying import TRIES, passes, pause
from .models import UploadFinishBody, UploadStartBody, UploadStatus


def upload(api: Api, project: str, agent: str, local: str | os.PathLike[str], remote: str, replace: bool) -> None:
    with open(local, "rb") as f:
        before = os.fstat(f.fileno())
        if not stat.S_ISREG(before.st_mode):
            raise errors.PlatypusError(f"{os.fspath(local)} is not a file")
        body = UploadStartBody(file_name=Path(local).name, path=remote, size=before.st_size, replace=replace)
        up = _Upload(api, project, agent, api.fs_upload_start(project, agent, body), before.st_size, replace)
        try:
            up.send(f)
            now = os.fstat(f.fileno())
            if (now.st_size, now.st_mtime_ns) != (before.st_size, before.st_mtime_ns):
                raise errors.PlatypusError(f"{os.fspath(local)} changed while it was copied")
            up.finish()
        except BaseException:  # Ctrl+C too
            up.cancel()
            raise


class _Upload:
    """One upload in parts."""

    def __init__(self, api: Api, project: str, agent: str, started: UploadStatus, size: int, replace: bool) -> None:
        if not started.transfer_id or not started.part_size:
            raise errors.PlatypusError("not the answer of a Platypus server of this version: no upload")
        self.api, self.size, self.replace = api, size, replace
        self.where = (project, agent, started.transfer_id)
        self.part_size = started.part_size
        self.at = 0  # what the host has
        self.chain = bytes(32)  # the checksum of that (fs_upload_start says how)

    def send(self, f: BinaryIO) -> None:
        while self.at < self.size:
            want = min(self.part_size, self.size - self.at)
            part = f.read(want)
            if len(part) < want:
                raise errors.PlatypusError("the file changed while it was copied")
            self._send_part(part)

    def _send_part(self, part: bytes) -> None:
        digest = sha256(part).digest()
        after, chain = self.at + len(part), sha256(self.chain + digest).digest()
        st = self._persist(
            lambda: self.api.fs_upload_part(
                *self.where, self.at, self.chain.hex(), part,
                content_digest=f"sha-256=:{base64.b64encode(digest).decode()}:",
            ),
            done=lambda st: (st.received or 0) != self.at,
        )
        if st.received != after or (st.chain or "").lower() != chain.hex():
            raise errors.PlatypusError("the host has other bytes than were sent")
        self.at, self.chain = after, chain

    def finish(self) -> None:
        """Has the host check the file and give it its name, and waits for that."""
        st = self._persist(
            lambda: self.api.fs_upload_finish(*self.where, UploadFinishBody(replace=self.replace)),
            done=lambda st: st.status != "running" or st.state != "open",
        )
        wait = 0.1
        while st.status != "done":
            if st.status != "running" or st.state == "open":
                raise errors.PlatypusError(f"the host did not take it: {st.error}")
            if st.state == "target_changed":
                raise errors.PlatypusError("the file on the host changed meanwhile")
            time.sleep(wait)
            wait = min(2 * wait, 2)
            st = self._persist(self._status, done=lambda _: True)

    def _status(self) -> UploadStatus:
        return self.api.fs_upload_status(*self.where)

    def _persist(self, step: Callable[[], UploadStatus], done: Callable[[UploadStatus], bool]) -> UploadStatus:
        """Does a step. After a failure that passes it asks where the upload is,
        and does the step again unless that says that it is done."""
        failure: errors.PlatypusError | None = None
        for tries in range(TRIES + 1):
            try:
                if failure:
                    now = self._status()
                    if done(now):
                        return now
                return step()
            except errors.PlatypusError as e:
                if not passes(e, tries + 1) or tries == TRIES:
                    raise
                failure = e
                pause(tries)
        raise AssertionError("not reached")

    def cancel(self) -> None:
        """Has the host delete what it has. If that fails too, the host does it by
        itself later."""
        project, _, id = self.where
        try:
            self.api.cancel_transfer(project, id, _request_timeout=10)
        except errors.PlatypusError:
            pass
