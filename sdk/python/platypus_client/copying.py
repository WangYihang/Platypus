"""What an upload and a download do when the connection breaks."""

import time

from . import errors

# How often a copy tries to go on without any progress. With the pauses it is
# about two minutes: a server may restart meanwhile.
TRIES = 8
MAX_PAUSE = 30

_PASS = (
    errors.ConnectionFailed, errors.Offline, errors.Unavailable, errors.Timeout, errors.RequestTimeout,
    errors.RateLimited, errors.UploadPosition,  # at another place, if an answer was lost
)


def passes(error: errors.PlatypusError) -> bool:
    """A later try may work."""
    if isinstance(error, errors.ApiError) and error.code is None:
        return error.status >= 500  # a proxy, while the server restarts
    return isinstance(error, _PASS)


def pause(tries: int) -> None:
    time.sleep(min(2**tries, MAX_PAUSE))
