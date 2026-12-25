import type { Code } from "./api/types.gen.ts";

/** Everything that this package throws on its own. */
export class PlatypusError extends Error {
    override name = "PlatypusError";
}

/**
 * No answer: the server was not reached, its certificate was refused, or the
 * connection broke. A change may have happened.
 */
export class ConnectionFailed extends PlatypusError {
    override name = "ConnectionFailed";
}

/** Several hosts or projects have the name, or there are several projects and none was named. The message has their IDs. */
export class Ambiguous extends PlatypusError {
    override name = "Ambiguous";
}

/** A filter that says nothing, where that could reach more hosts than meant. */
export class FilterError extends PlatypusError {
    override name = "FilterError";
}

/** A terminal ended, and not because its shell did. */
export class TerminalError extends PlatypusError {
    override name = "TerminalError";
    /** Of the WebSocket: open_terminal in the API lists them. */
    readonly code: number;
    readonly reason: string;

    constructor(code: number, reason: string) {
        super(`the terminal ended: ${reason} (${code})`);
        this.code = code;
        this.reason = reason;
    }
}

/** The server refused or failed. */
export class ApiError extends PlatypusError {
    override name = "ApiError";
    readonly status: number;
    /**
     * What went wrong, for programs. Undefined if the answer did not come from
     * the API but from a proxy in front of it. For one you do not know, go by
     * status.
     */
    readonly code: Code | undefined;
    /** What the role or the token lacks, with the code forbidden. */
    readonly permission: string | undefined;
    /** The whole answer; some codes have more fields in it. */
    readonly details: Record<string, unknown>;
    /** The pause in seconds that the server asks for. */
    readonly retryAfter: number | undefined;

    constructor(status: number, details: Record<string, unknown>, message: string, retryAfter?: number) {
        const code = text(details.code);
        super(`${status} ${code ?? "not from the API"}: ${message}`);
        this.status = status;
        this.code = code;
        this.permission = text(details.permission);
        this.details = details;
        this.retryAfter = retryAfter;
    }
}

/** The host could not run the command. */
export class NotRun extends ApiError {
    override name = "NotRun";
}

const text = (value: unknown) => (typeof value === "string" && value !== "" ? value : undefined);

/** Reports whether error is a refusal of the server with this code. */
export function isCode(error: unknown, code: Code): error is ApiError {
    return error instanceof ApiError && error.code === code;
}

/** The server has no such name: the same error as if it had said so. */
export const notFound = (message: string) => new ApiError(404, { code: "not_found" }, message);

export const notPlatypus = (why: string) => new PlatypusError(`not the answer of a Platypus server of this version: ${why}`);

export function fromAnswer(status: number, body: string, retryAfter: string | undefined): ApiError {
    let details: Record<string, unknown> = {};
    try {
        const parsed: unknown = JSON.parse(body);
        if (typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)) details = { ...parsed };
    } catch {
        // from a proxy in front of the server
    }
    const seconds = retryAfter !== undefined && /^\d+$/.test(retryAfter) ? Number(retryAfter) : undefined;
    return new (details.code === "not_run" ? NotRun : ApiError)(status, details, text(details.error) ?? body.slice(0, 200), seconds);
}
