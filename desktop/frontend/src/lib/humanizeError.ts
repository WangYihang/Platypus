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

import { deniedPermission } from "./deniedPermission";

/** Parsed shape of an HTTP rejection. */
interface ParsedHTTP {
    status: number;
    body: string;
    /** Best-effort `error` string pulled from the JSON body. */
    serverMessage?: string;
    /** The stable `code` of the JSON body. */
    code?: string;
}

/**
 * tryParseHTTP recognises errors thrown by lib/auth.ts::authFetch
 * (and the few hand-rolled `${r.status}: ${body}` throws still in
 * lib/api.ts). Returns null if the error is not in that shape.
 */
function tryParseHTTP(e: unknown): ParsedHTTP | null {
    if (!(e instanceof Error)) return null;
    // Match leading "<digits>: <rest>". Status comes first, body is
    // whatever followed it.
    const m = e.message.match(/^(\d{3}):\s*(.*)$/s);
    if (!m) return null;
    const status = Number(m[1]);
    const body = m[2] ?? "";
    let serverMessage: string | undefined;
    let code: string | undefined;
    try {
        const parsed = JSON.parse(body);
        if (parsed && typeof parsed === "object" && typeof parsed.error === "string") {
            serverMessage = parsed.error;
            if (typeof parsed.code === "string") code = parsed.code;
        }
    } catch {
        // Body wasn't JSON; that's fine.
    }
    return { status, body, serverMessage, code };
}

/** The text for people in the body of a failed request, or the body. */
export function serverText(body: string): string {
    return tryParseHTTP(new Error(`500: ${body}`))?.serverMessage ?? body;
}

/** True if `e` looks like a fetch network failure (DNS, refused, offline). */
function isNetworkError(e: unknown): boolean {
    if (!(e instanceof Error)) return false;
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
 *   · 5xx  "Server error (<code>) — try again in a moment."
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
    // Network: caught before HTTP because TypeError("Failed to fetch")
    // is not in the "<status>: ..." shape.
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

    const http = tryParseHTTP(e);
    if (http) {
        switch (http.status) {
            case 401:
                return "Session expired — please log in again.";
            case 403:
                return forbiddenText(e);
            case 404:
                return notFoundText(http);
            case 409:
                return http.serverMessage
                    ? `Conflict: ${http.serverMessage}.`
                    : "Conflict: this resource was changed by someone else. Refresh and retry.";
            case 429:
                return "Too many requests — slow down and try again in a moment.";
            default:
                if (http.status >= 500) {
                    return `Server error (${http.status}) — try again in a moment.`;
                }
                if (http.status >= 400 && http.serverMessage) {
                    // Other 4xx with an explicit server-side message:
                    // surface that, since it's been written for the user.
                    return capitalise(http.serverMessage);
                }
                return `Request failed (${http.status}). Try again.`;
        }
    }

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

// 404 is also the answer for an agent that is not connected (offline).
function notFoundText(http: ParsedHTTP): string {
    return http.code === "offline"
        ? "The host is offline. Try again once it is back."
        : "That resource no longer exists. Refresh and try again.";
}

// Which permission is missing tells the user what to ask an admin for.
function forbiddenText(e: unknown): string {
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
    const m = errorText(e).match(/plugin_not_installed:\s*([A-Za-z0-9._-]+)/);
    if (!m) return null;
    return pluginIDDisplay(m[1]);
}
