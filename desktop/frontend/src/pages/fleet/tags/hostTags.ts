import type { HostTag } from "@/lib/api";

// Host tag filters (#503) use the server's wire format, the one
// GET /projects/:pid/hosts?tag=… and the MCP list_hosts tool take:
// "key" keeps hosts carrying the key with any value, "key=value" those
// with exactly that value (split at the first "=", keys cannot hold
// one). Several filters mean all of them. Matching is exact and
// case-sensitive, as tags are stored.

// formatTag renders a tag as its filter string: "key" or "key=value".
export function formatTag(t: HostTag): string {
    return t.value ? `${t.key}=${t.value}` : t.key;
}
