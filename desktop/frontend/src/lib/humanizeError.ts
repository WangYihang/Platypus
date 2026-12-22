// humanizeError maps a thrown Error / rejected promise into a short
// user-facing string suitable for a toast or inline error banner.
//
// The previous default — `toast.error(\`x: \${String(e)}\`)` — surfaced
// raw HTTP shapes like "Error: 403: {\"error\":\"insufficient role\"}"
// or a JS network failure like "TypeError: Failed to fetch". Neither is
// actionable for a non-engineer. Map by the signals we have (status
// code, message shape, error type) into something the user can read
// and act on without opening DevTools.
//
// Anything that doesn't match a known shape falls through to a cleaned
// version of the underlying message — never undefined, never blank.
//
// Pure function: no DOM, no toast invocation, no React imports — call
// sites stay free to render however they like (toast.error, inline,
// alert dialog, etc.).

import { ApiError, deniedPermission } from "./apiError";

/** True if `e` looks like a fetch network failure (DNS, refused, offline). */
function isNetworkError(e: unknown): boolean {
    if (!(e instanceof Error) || e instanceof ApiError) return false;
    const msg = e.message;
    return (
        /Failed to fetch/i.test(msg) ||
        /NetworkError/i.test(msg) ||
        /ECONNREFUSED/i.test(msg) ||
        /ENOTFOUND/i.test(msg) ||
        /Load failed/i.test(msg) // Safari's fetch-failure flavour
    );
}

/**
 * humanizeError converts an arbitrary error into a short, user-facing
 * string. Returns:
 *
 *   · 401  "Session expired — please log in again."
 *   · 403  "Your role does not allow this. …", with the permission if known
 *   · 404  "That resource no longer exists. Refresh and try again."
 *   · 409  "Conflict: <server message or fallback>."
 *   · 5xx  "Server error (<code>) — try again in a moment.", unless the
 *          server's code says more (BY_CODE)
 *   · network "Cannot reach the server. Check your connection."
 *   · otherwise: the underlying message with leading "Error: "
 *     stripped, which is at least readable.
 */
// errorText coerces an unknown throw into readable text.
//
// The naive String(e) is what this whole module exists to replace, and
// it was still the last line of the fallback path: anything that
// reached it as a plain object — a parsed JSON error body, a rejected
// value that isn't an Error — rendered as the literal string
// "[object Object]" in the user's toast. That is strictly worse than
// the raw message it was meant to improve on.
//
// Order matters: prefer a message-shaped field over JSON, because an
// API body like {"error":"insufficient role"} should read as
// "insufficient role", not as its own JSON source.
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
        return "Cannot reach the server. Check your connection.";
    }

    // Plugin-gated capability: the agent rejected a stream because
    // the operator's baseline allowlist (or post-enroll opt-in)
    // never installed the plugin that owns it. Surfaces through any
    // REST that opens a wire stream — file browse, terminal, file
    // download / upload, file scan, archive, tunnel pull. Map the
    // raw "plugin_not_installed: com.platypus.sys-X" string into
    // something a non-engineer can act on.
    const missing = tryParsePluginNotInstalled(e);
    if (missing) {
        return `This action needs the "${missing}" plugin. Install it from the Plugins tab.`;
    }

    if (e instanceof ApiError) return apiErrorText(e);

    // Specific named errors from auth.ts. We can't import the classes
    // here without a circular dep, so we duck-type by error name.
    if (e instanceof Error) {
        if (e.name === "SessionExpiredError") {
            return "Session expired — please log in again.";
        }
        if (e.name === "StaleServerResponseError") {
            return "You switched servers while this request was loading. Try again.";
        }
        // Strip the "Error: " prefix that String(err) adds in some
        // browsers; trim trailing punctuation so the toast formatter
        // can append its own period.
        return capitalise(e.message.replace(/^Error:\s*/i, "").trim());
    }

    const text = errorText(e).trim();
    return text === "" ? "Something went wrong. Try again." : capitalise(text);
}

// What to tell the user by the server's code, where it says more than the
// status. The text of the others is written for people.
const BY_CODE: Record<string, (e: ApiError) => string> = {
    offline: () => "The host is offline. Try again once it is back.",
    not_configured: (e) => `This server is not set up for that: ${e.message}.`,
    upstream: (e) => capitalise(e.message),
    unsupported: (e) => capitalise(e.message),
    unavailable: (e) => `${capitalise(e.message.replace(/, try again in a moment$/, ""))}. Try again in a moment.`,
    timeout: () => "No answer in time. It may still have happened: check before you try again.",
};

function apiErrorText(e: ApiError): string {
    const byCode = e.code ? BY_CODE[e.code] : undefined;
    if (byCode) return byCode(e);
    switch (e.status) {
        case 401:
            return "Session expired — please log in again.";
        case 403:
            return forbiddenText(e);
        case 404:
            return "That resource no longer exists. Refresh and try again.";
        case 409:
            return e.body.error
                ? `Conflict: ${e.body.error}.`
                : "Conflict: this resource was changed by someone else. Refresh and retry.";
        case 429:
            return "Too many requests — slow down and try again in a moment.";
    }
    if (e.status >= 500) return `Server error (${e.status}) — try again in a moment.`;
    // Another 4xx with a text: it is written for the user.
    return e.body.error ? capitalise(e.body.error) : `Request failed (${e.status}). Try again.`;
}

// Which permission is missing tells the user what to ask an admin for.
function forbiddenText(e: ApiError): string {
    const permission = deniedPermission(e);
    return permission
        ? `Your role lacks the ${permission} permission. Ask an admin for access.`
        : "Your role does not allow this. Ask an admin for access.";
}

function capitalise(s: string): string {
    if (s.length === 0) return s;
    return s.charAt(0).toUpperCase() + s.slice(1);
}

// pluginIDDisplay strips the canonical "com.platypus." prefix so the
// user sees "sys-process-open" instead of the full reverse-DNS form.
// Unknown prefixes are returned verbatim — never lose information
// the user might need to identify the plugin in the marketplace.
function pluginIDDisplay(id: string): string {
    return id.startsWith("com.platypus.") ? id.slice("com.platypus.".length) : id;
}

/**
 * tryParsePluginNotInstalled looks for the agent-side error string
 * format "plugin_not_installed: <plugin_id>" anywhere in the error
 * text. The agent emits this when a stream type lands at
 * Registry.DispatchStream and no claim is registered, or when the
 * registered claim points at a wasm method that isn't loaded. Both
 * cases mean the operator's baseline didn't include the plugin
 * that owns the requested capability.
 *
 * Returns the human-display plugin id ("sys-file-read"), or null if
 * the error text doesn't carry the marker. The full id stays
 * available in the original message for log/copy purposes.
 */
function tryParsePluginNotInstalled(e: unknown): string | null {
    if (e instanceof ApiError && e.body.plugin_id && e.code === "plugin_not_installed") return pluginIDDisplay(e.body.plugin_id);
    const m = errorText(e).match(/plugin_not_installed:\s*([A-Za-z0-9._-]+)/);
    if (!m) return null;
    return pluginIDDisplay(m[1]);
}
