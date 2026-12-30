// The error of a request the server refused or could not do. Every
// answer has the shape {error, code}, some codes add fields; the codes
// are listed in docs/api.md. An older server, or a proxy
// in between, may answer without a code: then the status has to do.
// Kept out of lib/auth and lib/api, which tests mock.

import type { AgentSupervisor, SecondFactorJSON } from "./api/schema.gen";
import type { ScopeChange } from "./api/agents/plugins";
import type { UploadStatus, UploadTarget } from "./upload-parts";

/** The body of an error, as far as the UI reads it. */
interface ErrorBody {
    /** For people. It may change: compare `code`, never this. */
    error?: string;
    code?: string;
    /** forbidden: what the caller lacks. */
    permission?: string;
    /** confirmation_required: where the answer goes, if not with the request. */
    confirm_at?: string;
    /** plugin_not_installed */
    plugin_id?: string;
    /** needs_agent_upgrade, unsupported_plugin */
    missing?: string[];
    /** publisher_not_trusted, publisher_key_conflict */
    key_id?: string;
    /** scope_change_needs_approval */
    scope_change?: ScopeChange;
    /** not_found, when the server has no such route: it may be older. */
    path?: string;
    /** conflict, of an agent that cannot be stopped: what would start it again. */
    supervisor?: AgentSupervisor;
    /** upload_position: where the upload is. */
    upload?: UploadStatus;
    /** already_exists of an upload: the file that is there. */
    target?: UploadTarget;
    /** second_factor_required, and any other refusal of a code. */
    reason?: SecondFactorJSON["reason"];
    /** second_factor_required, of a user who has a passkey and no app: where it works. */
    passkey_hosts?: string[];
    server_time?: string;
    clock_difference_seconds?: number;
}

export class ApiError extends Error {
    readonly body: ErrorBody;

    constructor(
        readonly status: number,
        text = "",
        /** Seconds to wait before another try (Retry-After). */
        readonly retryAfter?: number,
    ) {
        const body = parse(text);
        super(body.error || `HTTP ${status}`);
        this.name = "ApiError";
        this.body = body;
    }

    get code(): string | undefined {
        return this.body.code;
    }
}

/** The error in an answer that is not ok. */
export async function errorOf(r: Response): Promise<ApiError> {
    return new ApiError(r.status, await r.text(), Number(r.headers?.get("Retry-After")) || undefined);
}

/** A no to a sign-in is about the person, not about a role: only the server's
 *  own sentence says what to do. Any other error stays as it is. */
export const signInRefusal = (e: unknown): unknown =>
    e instanceof ApiError && (e.status === 403 || e.status === 409) && e.body.error ? new Error(e.body.error) : e;

function parse(text: string): ErrorBody {
    try {
        const body: unknown = JSON.parse(text);
        if (body && typeof body === "object") return body;
    } catch {
        // Not JSON: a proxy or an older server.
    }
    // A page of HTML says nothing to a reader.
    return text.trimStart().startsWith("<") ? {} : { error: text.trim() };
}

/** The status the server answered with, or undefined for any other error. */
export function statusOf(e: unknown): number | undefined {
    return e instanceof ApiError ? e.status : undefined;
}

/** isForbidden is true for any 403: the caller's role is the problem. */
export function isForbidden(e: unknown): boolean {
    return statusOf(e) === 403;
}

/** The permission a 403 says the caller lacks, or null for any other error. */
export function deniedPermission(e: unknown): string | null {
    return e instanceof ApiError && e.status === 403 ? (e.body.permission ?? null) : null;
}
