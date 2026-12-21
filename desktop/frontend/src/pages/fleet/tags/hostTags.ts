import type { Host, HostTag } from "@/lib/api";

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

// hostMatchesTags reports whether the host carries every filter.
export function hostMatchesTags(host: Host, filters: readonly string[]): boolean {
    if (filters.length === 0) return true;
    const tags = host.tags ?? [];
    return filters.every((f) => {
        const i = f.indexOf("=");
        const key = (i < 0 ? f : f.slice(0, i)).trim();
        const value = i < 0 ? "" : f.slice(i + 1);
        return tags.some((t) => t.key === key && (value === "" || (t.value ?? "") === value));
    });
}

// tagOptions lists the distinct tags across the hosts as filter
// strings, sorted, for the tag filter menu.
export function tagOptions(hosts: readonly Host[]): string[] {
    const seen = new Set<string>();
    for (const h of hosts) {
        for (const t of h.tags ?? []) seen.add(formatTag(t));
    }
    return [...seen].sort((a, b) => a.localeCompare(b));
}
