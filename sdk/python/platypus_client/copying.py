"""What an upload and a download do when the connection breaks."""

import time

from . import errors

# How often a copy tries to go on without any progress. With the pauses it is
# about two minutes: a server may restart meanwhile.
TRIES = 8
MAX_PAUSE = 30
# After so many failures in a row that of the host is no longer taken for its link
# ending while the server stops.
UPSTREAM_TRIES = 6

_PASS = (
    errors.ConnectionFailed, errors.Offline, errors.Unavailable, errors.Timeout, errors.RequestTimeout,
    errors.RateLimited, errors.UploadPosition,  # at another place, if an answer was lost
)


def passes(error: errors.PlatypusError, failures: int) -> bool:
    """A later try may work, after so many failures in a row."""
    if isinstance(error, errors.Upstream):
        return failures < UPSTREAM_TRIES
    if isinstance(error, errors.ApiError) and error.code is None:
        return error.status >= 500  # a proxy, while the server restarts
    return isinstance(error, _PASS)


def pause(tries: int) -> None:
    time.sleep(min(2**tries, MAX_PAUSE))
