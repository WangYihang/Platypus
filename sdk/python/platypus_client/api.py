"""Every operation of the REST API as a method, with the errors, the retries
and the pages that docs/api.md describes."""

import ipaddress
import ssl
import time
from collections.abc import Callable, Iterator
from typing import Any, ParamSpec, TypeVar
from urllib.parse import urlsplit

import urllib3
from urllib3.util.ssl_ import create_urllib3_context

from . import _generated, errors
from ._generated.api.generated_api import GeneratedApi
from ._generated.exceptions import ApiException
from ._generated.rest import RESTResponse

P = ParamSpec("P")
T = TypeVar("T")

# A longer pause than this is left to the caller, as ApiError.retry_after.
LONGEST_PAUSE = 60.0


class Api(GeneratedApi):
    """The operations, each with the name of its operationId, such as
    list_hosts. Client.api is one; client.project_id is what most of them need.
    The names of the types in models may change in a minor version."""

    def __init__(self, address: str, token: str, *, ca_file: str | None, timeout: float, retries: int) -> None:
        address = address.rstrip("/")
        _check_address(address)
        configuration = _generated.Configuration(
            host=address,
            api_key={"BearerAuth": token},
            api_key_prefix={"BearerAuth": "Bearer"},
            ssl_ca_cert=ca_file,
            retries=urllib3.Retry(0, redirect=False, status=False),  # _Transport does it
        )
        super().__init__(_Transport(configuration, timeout, retries))

    def pages(self, operation: Callable[P, T], *args: P.args, **kwargs: P.kwargs) -> Iterator[T]:
        """Every page of a list: api.pages(api.list_hosts, project_id, limit=200)."""
        while True:
            page = operation(*args, **kwargs)
            yield page
            kwargs["cursor"] = getattr(page, "next_cursor", None)
            if not kwargs["cursor"]:
                return


def _check_address(address: str) -> None:
    """Refuses to send the token where it could be read on the way."""
    url = urlsplit(address)
    if not url.hostname or url.username is not None or url.query or url.fragment:
        raise ValueError("the address must look like https://platypus.example.com")
    if url.scheme != "https" and not (url.scheme == "http" and _is_this_computer(url.hostname)):
        raise ValueError("the address must start with https://: the token would be readable on the way")


def _is_this_computer(host: str) -> bool:
    try:
        return host == "localhost" or ipaddress.ip_address(host).is_loopback
    except ValueError:
        return False


def trust(ca_file: str | None) -> ssl.SSLContext:
    """What checks the server's certificate: this authority, or the public ones."""
    context: ssl.SSLContext = create_urllib3_context()
    if not ca_file:
        context.load_default_certs()
        return context
    try:
        context.load_verify_locations(ca_file)
    except ssl.SSLError as e:
        raise ValueError(f"{ca_file} has no certificate (PEM): {e}") from e
    return context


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
                answer = _Answer(answer.response)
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


class _Answer(RESTResponse):
    def read(self) -> bytes:  # type: ignore[override]
        try:
            return bytes(super().read())  # type: ignore[no-untyped-call]
        except urllib3.exceptions.HTTPError as e:  # it broke off
            raise errors.ConnectionFailed(str(e)) from e


def check(answer: urllib3.HTTPResponse) -> None:
    """Raises the error of a refusal, for an operation that gives the answer
    without reading it (..._without_preload_content)."""
    if not 200 <= answer.status <= 299:
        raise _error(_Answer(answer))


def _error(answer: Any) -> errors.ApiError:
    return errors.from_answer(answer.status, answer.read(), answer.headers.get("Retry-After"))


def _again(method: str, error: errors.ApiError) -> bool:
    if isinstance(error, errors.RateLimited | errors.RequestTimeout | errors.Unavailable | errors.HostPreparing):
        return True  # the server did nothing
    return method == "GET" and error.code is None  # a proxy, while the server restarts
