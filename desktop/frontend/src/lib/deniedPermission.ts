// Kept out of lib/api so components that mock the API module in tests
// still get the real parser.

/**
 * deniedPermission returns the permission a 403 says the caller lacks
 * (routes backed by the operation layer add it to the body as
 * "permission"), or null for any other error.
 */
export function deniedPermission(e: unknown): string | null {
    if (!(e instanceof Error)) return null;
    const m = e.message.match(/^403:\s*(.*)$/s);
    if (!m) return null;
    try {
        const body = JSON.parse(m[1] ?? "");
        return typeof body?.permission === "string" ? body.permission : null;
    } catch {
        return null;
    }
}
