import time
from collections.abc import Callable, Iterator
from typing import Any, ParamSpec, TypeVar

import urllib3

from . import _generated, errors
from ._generated.api.generated_api import GeneratedApi
from ._generated.exceptions import ApiException
from ._generated.models import BulkTaskView

P = ParamSpec("P")
T = TypeVar("T")

# A longer pause than this is left to the caller, as ApiError.retry_after.
LONGEST_PAUSE = 60.0


class Client(GeneratedApi):
    """A Platypus server. Every operation of the API is a method with the
    name of its operationId, such as list_hosts.

    address      https://platypus.example.com
    token        a personal access token (pat_...)
    ca_file      the server's certificate authority, if it is not a public one
    timeout      seconds to wait for an answer; a command may take 5 minutes
    retries      how often to repeat a call that is safe to repeat
    """

    def __init__(
        self,
        address: str,
        token: str,
        *,
        ca_file: str | None = None,
        timeout: float = 330,
        retries: int = 3,
    ) -> None:
        if not address.startswith("https://"):
            raise ValueError("the address must start with https://: the token would be readable on the way")
        configuration = _generated.Configuration(
            host=address.rstrip("/"),
            api_key={"BearerAuth": token},
            api_key_prefix={"BearerAuth": "Bearer"},
            ssl_ca_cert=ca_file,
            retries=urllib3.Retry(0, redirect=False, status=False),  # _Transport does it
        )
        super().__init__(_Transport(configuration, timeout, retries))

    def pages(self, operation: Callable[P, T], *args: P.args, **kwargs: P.kwargs) -> Iterator[T]:
        """Every page of a list: pages(client.list_hosts, project, limit=200)."""
        while True:
            page = operation(*args, **kwargs)
            yield page
            kwargs["cursor"] = getattr(page, "next_cursor", None)
            if not kwargs["cursor"]:
                return

    def wait_for_task(
        self, project: str, task: object, *, timeout: float | None = None, interval: float = 2
    ) -> BulkTaskView:
        """Waits until a bulk task has finished and returns it. task is its id,
        or the answer to the call that started it with async_=True. After
        timeout seconds it raises TimeoutError; the task itself goes on."""
        task_id = task if isinstance(task, str) else getattr(task, "id", None)
        if not task_id:
            raise TypeError("not a bulk task: start it with async_=True")
        end = None if timeout is None else time.monotonic() + timeout
        while (state := self.bulk_task_get(project, task_id)).state != "finished":
            if end is not None and time.monotonic() + interval > end:
                raise TimeoutError(f"bulk task {task_id} is still running")
            time.sleep(interval)
        return state


class _Transport(_generated.ApiClient):
    """Retries what docs/api.md says may be tried again, and raises ApiError."""

    def __init__(self, configuration: _generated.Configuration, timeout: float, retries: int) -> None:
        super().__init__(configuration)
        self.user_agent = f"platypus-client/{_generated.__version__}"
        self.timeout, self.retries = timeout, retries

    def call_api(  # type: ignore[no-untyped-def]
        self, method, url, header_params=None, body=None, post_params=None, _request_timeout=None
    ):
        for attempt in range(self.retries + 1):
            answer, pause = None, 2.0**attempt
            try:
                answer = self.rest_client.request(  # type: ignore[no-untyped-call]
                    method, url, headers=header_params, body=body, post_params=post_params,
                    _request_timeout=_request_timeout or (10, self.timeout),
                )
            except (urllib3.exceptions.HTTPError, ApiException) as e:  # ApiException: TLS
                if method != "GET" or isinstance(e, ApiException) or attempt == self.retries:
                    raise errors.ConnectionFailed(str(e)) from e
            else:
                if answer.status not in (408, 429, 502, 503, 504) or attempt == self.retries:
                    return answer
                error = _error(answer)
                if not _again(method, error):
                    return answer
                pause = pause if error.retry_after is None else error.retry_after
                if pause > LONGEST_PAUSE:
                    return answer
            time.sleep(pause)

    def response_deserialize(self, response_data, response_types_map=None):  # type: ignore[no-untyped-def]
        if not 200 <= response_data.status <= 299:
            raise _error(response_data)
        try:
            return super().response_deserialize(response_data, response_types_map)
        except (ApiException, ValueError, TypeError, AttributeError) as e:
            raise errors.PlatypusError(f"not the answer of a Platypus server of this version: {e}") from e


def _error(answer: Any) -> errors.ApiError:
    return errors.from_answer(answer.status, answer.read(), answer.headers.get("Retry-After"))


def _again(method: str, error: errors.ApiError) -> bool:
    if isinstance(error, errors.RateLimited | errors.RequestTimeout | errors.Unavailable):
        return True  # the server did nothing
    return method == "GET" and error.code is None  # a proxy, while the server restarts
