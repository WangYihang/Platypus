import { useMemo, useState } from "react";

import type { Host } from "@/lib/api";
import { useShowMore } from "@/lib/queries/showMore";

import { hostMatchesTags, tagOptions } from "./tags/hostTags";
import { useHostTagFilter } from "./tags/useHostTagFilter";

// HostSearchField names a Host field the free-text search matches.
export type HostSearchField = "hostname" | "primary_alias" | "os" | "machine_id" | "primary_ip";

// useHostListFilter is the search + tag filter state the Fleet card
// and table views share: the query text, the URL-backed tag filter,
// the hosts passing both, and the tag options across all hosts.
// filtered is null while hosts is (still loading).
export function useHostListFilter(hosts: Host[] | null, fields: readonly HostSearchField[]) {
    const [query, setQuery] = useState("");
    const tagFilter = useHostTagFilter();
    const filterTags = tagFilter.tags;
    const filtered = useMemo(
        () => (hosts ? hosts.filter((h) => hostMatchesFilter(h, query, filterTags, fields)) : null),
        [hosts, query, filterTags, fields],
    );
    const allTags = useMemo(() => tagOptions(hosts ?? []), [hosts]);
    const filtering = query.trim().length > 0 || filterTags.length > 0;
    // A large fleet renders a window at a time (#518); a new filter
    // starts again from the first window.
    const shown = useShowMore(filtered ?? [], `${query}\u0000${filterTags.join("\u0000")}`);
    return { query, setQuery, tagFilter, filterTags, filtered, allTags, filtering, shown };
}

export type HostListFilter = ReturnType<typeof useHostListFilter>;

function hostMatchesFilter(
    h: Host,
    query: string,
    tags: readonly string[],
    fields: readonly HostSearchField[],
): boolean {
    if (!hostMatchesTags(h, tags)) return false;
    const q = query.trim().toLowerCase();
    if (!q) return true;
    return fields
        .map((f) => h[f])
        .filter(Boolean)
        .some((v) => String(v).toLowerCase().includes(q));
}

// noMatchDescription is the "No matches" empty-state text. fallback
// is used when only the search text (no tag) is filtering.
export function noMatchDescription(query: string, tags: readonly string[], fallback: string): string {
    if (tags.length === 0) return fallback;
    const matching = query.trim() ? ` matching "${query}"` : "";
    return `No host${matching} carries all of: ${tags.join(", ")}.`;
}
