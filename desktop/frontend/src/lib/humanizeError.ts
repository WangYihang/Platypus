// Turns an error into a short text for a toast or a banner, by status, code and message.
// What it does not know keeps its own message, cleaned; never empty.

import { NoAnswerError } from "./answer";
import { ApiError, deniedPermission } from "./apiError";
import { codeRefused, codeRefusedText } from "./codeRefused";
import { reasonText } from "./detailText";
import { lookOnlyRefusal } from "./lookOnly";
import { formatSeconds } from "./time";
import { t, translated } from "@/i18n";

/** True if `e` looks like a fetch network failure (DNS, refused, offline). */
function isNetworkError(e: unknown): boolean {
    if (!(e instanceof Error) || e instanceof ApiError) return false;
    const msg = e.message;
    return (
        /Failed to fetch/i.test(msg) ||
        /NetworkError/i.test(msg) ||
        /ECONNREFUSED/i.test(msg) ||
        /ENOTFOUND/i.test(msg) ||
        /Load failed/i.test(msg) || // Safari's fetch-failure flavour
        // An answer that breaks off: Chrome, Firefox, Safari.
        (e instanceof TypeError && /^(network error|Error in input stream|The network connection was lost\.?)$/i.test(msg))
    );
}

/**
 * Returns a text by status (401, 403, 404, 409, 5xx) or the server's code (BY_CODE), for a
 * failed connection, or else the message without "Error: ".
 */
// The text of anything thrown. A field with a message comes before JSON:
// {"error":"insufficient role"} reads "insufficient role". String(e) would give "[object
// Object]".
function errorText(e: unknown): string {
    if (e === null || e === undefined) return "";
    if (typeof e === "string") return e;
    if (e instanceof Error) return e.message;
    if (typeof e === "object") {
        const rec = e as Record<string, unknown>;
        for (const key of ["message", "error", "detail", "reason"]) {
            const v = rec[key];
            if (typeof v === "string" && v.trim() !== "") return v;
        }
        try {
            const json = JSON.stringify(e);
            // "{}" carries nothing a reader can act on; fall through to
            // the generic message rather than showing empty braces.
            if (json && json !== "{}") return json;
        } catch {
            // Circular or otherwise non-serialisable — fall through.
        }
        return "";
    }
    // Everything readable is handled above. What is left is a symbol
    // or a function, neither of which has a rendering a user should
    // see — a function would stringify to its own source.
    return "";
}

export function humanizeError(e: unknown): string {
    if (isNetworkError(e)) {
        return t("common:error.network");
    }

    const lookOnly = lookOnlyRefusal(e instanceof ApiError ? `${e.code} ${e.message}` : errorText(e));
    if (lookOnly) return lookOnly;

    // Plugin-gated capability: the agent rejected a stream because
    // the operator's baseline allowlist (or post-enroll opt-in)
    // never installed the plugin that owns it. Surfaces through any
    // REST that opens a wire stream — file browse, terminal, file
    // download / upload, file scan, archive, tunnel pull. Map the
    // raw "plugin_not_installed: com.platypus.sys-X" string into
    // something a non-engineer can act on.
    const missing = tryParsePluginNotInstalled(e);
    if (missing) {
        return t("common:error.pluginMissing", { plugin: missing });
    }

    if (e instanceof ApiError) return apiErrorText(e);
    if (e instanceof NoAnswerError) return e.message;

    // Specific named errors from auth.ts. We can't import the classes
    // here without a circular dep, so we duck-type by error name.
    if (e instanceof Error) {
        if (e.name === "SessionExpiredError") {
            return t("common:error.sessionExpired");
        }
        if (e.name === "TimeoutError") return t("common:error.timeout"); // AbortSignal.timeout
        if (e.name === "StaleServerResponseError") {
            return t("common:error.serverSwitched");
        }
        // Strip the "Error: " prefix that String(err) adds in some
        // browsers; trim trailing punctuation so the toast formatter
        // can append its own period.
        return said(e.message.replace(/^Error:\s*/i, "").trim());
    }

    const text = errorText(e).trim();
    return text === "" ? t("common:error.unknown") : said(text);
}

// What to tell the user by the server's code, where it says more than the
// status. The text of the others is written for people.
const BY_CODE: Record<string, (e: ApiError) => string> = {
    offline: () => t("common:error.hostOffline"),
    confirmation_required: () => t("common:confirmIdentity.wrong"),
    not_configured: (e) => t("common:error.notConfigured", { why: reasonText(e.message) }),
    upstream: (e) => said(e.message),
    unsupported: (e) => said(e.message),
    unavailable: (e) => t("common:error.unavailable", { why: said(e.message.replace(/, try again in a moment$/, "")) }),
    timeout: () => t("common:error.timeout"),
};

function apiErrorText(e: ApiError): string {
    if (codeRefused(e)) return codeRefusedText(e);
    const byCode = e.code ? BY_CODE[e.code] : undefined;
    if (byCode) return byCode(e);
    // In English the server's own text says more, such as which job it is.
    const byItsCode = e.code && translated("common:errorByCode", e.code, "");
    if (byItsCode) return byItsCode;
    switch (e.status) {
        case 401:
            return t("common:error.sessionExpired");
        case 403:
            return forbiddenText(e);
        case 404:
            return t("common:error.notFound");
        case 409:
            return e.body.error
                ? t("common:error.conflictWith", { why: reasonText(e.body.error) })
                : t("common:error.conflict");
        case 429:
            return e.retryAfter
                ? t("common:error.tooManyWait", { wait: formatSeconds(e.retryAfter) })
                : t("common:error.tooMany");
    }
    if (e.status >= 500) return t("common:error.server", { status: e.status });
    // Another 4xx with a text: it is written for the user.
    return e.body.error ? said(e.body.error) : t("common:error.request", { status: e.status });
}

// Which permission is missing tells the user what to ask an admin for.
function forbiddenText(e: ApiError): string {
    const permission = deniedPermission(e);
    return permission
        ? t("common:error.forbiddenFor", { permission })
        : t("common:error.forbidden");
}

/** What the server said, in the user's language if it has a form. A URL keeps its small letter. */
function said(sent: string): string {
    const s = reasonText(sent);
    return /^[a-z]+:\/\//.test(s) ? s : s.charAt(0).toUpperCase() + s.slice(1);
}

// pluginIDDisplay strips the canonical "com.platypus." prefix so the
// user sees "sys-process-open" instead of the full reverse-DNS form.
// Unknown prefixes are returned verbatim — never lose information
// the user might need to identify the plugin in the marketplace.
function pluginIDDisplay(id: string): string {
    return id.startsWith("com.platypus.") ? id.slice("com.platypus.".length) : id;
}

/**
 * Finds "plugin_not_installed: <id>" in the error and returns the short id, or null. The
 * agent answers that when no installed plugin serves the request.
 */
function tryParsePluginNotInstalled(e: unknown): string | null {
    if (e instanceof ApiError && e.body.plugin_id && e.code === "plugin_not_installed") return pluginIDDisplay(e.body.plugin_id);
    const m = errorText(e).match(/plugin_not_installed:\s*([A-Za-z0-9._-]+)/);
    return m?.[1] ? pluginIDDisplay(m[1]) : null;
}
