"""The errors of the API, one class per code (docs/api.md lists them)."""

import json
from typing import Any


class PlatypusError(Exception):
    """Everything this package raises on its own."""


class ConnectionFailed(PlatypusError):
    """No answer: the server was not reached, its certificate was refused,
    or the connection broke. A change may have happened."""


class Ambiguous(PlatypusError):
    """Several hosts or projects have the name, or there are several projects
    and none was named. The message has their ids."""


class FilterError(PlatypusError, ValueError):
    """A filter that says nothing, where that could reach more hosts than meant."""


class TerminalError(PlatypusError):
    """A terminal ended, and not because its shell did. code and reason are those
    of the WebSocket: open_terminal in the API lists them."""

    def __init__(self, code: int, reason: str) -> None:
        super().__init__(f"the terminal ended: {reason} ({code})")
        self.code, self.reason = code, reason


class ApiError(PlatypusError):
    """The server refused or failed. The classes below are for the codes; a
    code this version does not know is a plain ApiError: go by status."""

    code: str | None = None

    def __init__(self, status: int, details: dict[str, Any], message: str, retry_after: float | None = None) -> None:
        super().__init__(message)
        self.status = status
        self.code = details.get("code")
        self.details = details  # the whole answer, such as permission or active_job_id
        self.message = message  # for people: it may change in any release
        self.retry_after = retry_after  # seconds, if the server named them

    def __str__(self) -> str:
        return f"{self.status} {self.code or 'not from the API'}: {self.message}"


class InvalidArgument(ApiError): code = "invalid_argument"
class Unauthenticated(ApiError): code = "unauthenticated"
class SessionRequired(ApiError): code = "session_required"
class ConfirmationRequired(ApiError): code = "confirmation_required"
class NotFound(ApiError): code = "not_found"
class Offline(ApiError): code = "offline"
class Canceled(ApiError): code = "canceled"
class RequestTimeout(ApiError): code = "request_timeout"
class Conflict(ApiError): code = "conflict"
class ChangedMeanwhile(ApiError): code = "changed_meanwhile"
class AlreadyExists(ApiError): code = "already_exists"
class AlreadyRunning(ApiError): code = "already_running"
class NeedsAgentUpgrade(ApiError): code = "needs_agent_upgrade"
class UnsupportedPlugin(ApiError): code = "unsupported_plugin"
class PublisherNotTrusted(ApiError): code = "publisher_not_trusted"
class PublisherKeyConflict(ApiError): code = "publisher_key_conflict"
class ScopeChangeNeedsApproval(ApiError): code = "scope_change_needs_approval"
class ManifestNotSigned(ApiError): code = "manifest_not_signed"
class BuildChanged(ApiError): code = "build_changed"
class HostUserUnavailable(ApiError): code = "host_user_unavailable"
class HostPreparing(ApiError): code = "host_preparing"
class NotRun(ApiError): code = "not_run"
class WouldDelete(ApiError): code = "would_delete"
class UploadPosition(ApiError): code = "upload_position"
class Gone(ApiError): code = "gone"
class TooLarge(ApiError): code = "too_large"
class RangeNotSatisfiable(ApiError): code = "range_not_satisfiable"
class RateLimited(ApiError): code = "rate_limited"
class Internal(ApiError): code = "internal"
class Unsupported(ApiError): code = "unsupported"
class Upstream(ApiError): code = "upstream"
class PluginNotInstalled(ApiError): code = "plugin_not_installed"
class Unavailable(ApiError): code = "unavailable"
class NotConfigured(ApiError): code = "not_configured"
class Timeout(ApiError): code = "timeout"
class NoSpace(ApiError): code = "no_space"
class CannotSave(ApiError): code = "cannot_save"
class SecondFactorRequired(ApiError): code = "second_factor_required"
class SecondFactorSetupRequired(ApiError): code = "second_factor_setup_required"
class DisplayEnded(ApiError): code = "display_ended"


class Forbidden(ApiError):
    code = "forbidden"

    @property
    def permission(self) -> str | None:
        """What the role or the token lacks."""
        return self.details.get("permission")


BY_CODE = {c.code: c for c in ApiError.__subclasses__()}


def from_answer(status: int, body: bytes, retry_after: str | None) -> ApiError:
    try:
        details = json.loads(body)
    except ValueError:
        details = None
    if not isinstance(details, dict):  # from a proxy in front of the server
        details = {}
    message = details.get("error") or body[:200].decode("utf-8", "replace")
    seconds = float(retry_after) if retry_after and retry_after.isdecimal() else None
    return BY_CODE.get(details.get("code"), ApiError)(status, details, message, seconds)


def not_found(message: str) -> ApiError:
    """The server has no such name: the same error as if it had said so."""
    return NotFound(404, {"code": NotFound.code}, message)
