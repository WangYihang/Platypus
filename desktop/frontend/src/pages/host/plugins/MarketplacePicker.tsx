// The marketplace catalog picker: search, then click a plugin
// version. Shared by the single-host install dialog and the bulk
// install (#508).

import { useMemo, useState } from "react";

import { useQuery } from "@tanstack/react-query";
import { Loader2 } from "lucide-react";

import type { DeclaredCapability } from "@/components/CapabilityConfirmDialog";
import EmptyState from "@/components/EmptyState";
import { Input } from "@/components/ui/input";
import { ScrollArea } from "@/components/ui/scroll-area";
import { font, palette, radius, space } from "@/layout/theme";
import { humanizeError } from "@/lib/humanizeError";
import { MarketplacePlugin, searchPlugins } from "@/lib/api/marketplace";

import PublisherBadge from "./PublisherBadge";

/** The search box's hint: the server matches name, id and description. */
export const MARKETPLACE_SEARCH_PLACEHOLDER = "Search by plugin name, id or description…";

/**
 * useTagFilter narrows a marketplace listing to one tag: tags are the
 * tags of the plugins listed, sorted; picking the active tag again
 * clears it.
 */
export function useTagFilter(plugins: MarketplacePlugin[]) {
    const [tag, setTag] = useState<string | null>(null);
    const tags = useMemo(() => [...new Set(plugins.flatMap((p) => p.tags ?? []))].sort(), [plugins]);
    const active = tag && tags.includes(tag) ? tag : null;
    return {
        tags,
        active,
        toggle: (t: string) => setTag(active === t ? null : t),
        filtered: active ? plugins.filter((p) => p.tags?.includes(active)) : plugins,
    };
}

/** The tag chips of useTagFilter; nothing when no plugin has a tag. */
export function TagChips({ filter }: { filter: ReturnType<typeof useTagFilter> }) {
    if (filter.tags.length === 0) return null;
    return (
        <div data-testid="marketplace-tags" style={{ display: "flex", flexWrap: "wrap", gap: space[1] }}>
            {filter.tags.map((t) => (
                <button
                    key={t}
                    type="button"
                    aria-pressed={filter.active === t}
                    onClick={() => filter.toggle(t)}
                    style={{
                        fontSize: font.size.xs,
                        padding: "1px 8px",
                        borderRadius: radius.pill,
                        cursor: "pointer",
                        border: `1px solid ${filter.active === t ? palette.info : palette.border}`,
                        color: filter.active === t ? palette.info : palette.textSecondary,
                        background: "transparent",
                    }}
                >
                    {t}
                </button>
            ))}
        </div>
    );
}

/** Searches the catalog while open and calls onPick with the row clicked. */
export function MarketplacePicker({ open, onPick }: { open: boolean; onPick: (p: MarketplacePlugin) => void }) {
    const [query, setQuery] = useState("");
    const plugins = useQuery({
        queryKey: ["marketplace", "search", query],
        queryFn: () => searchPlugins(query),
        enabled: open,
        refetchOnWindowFocus: false,
    });
    return (
        <PickerBody
            query={query}
            setQuery={setQuery}
            plugins={plugins.data ?? []}
            isLoading={plugins.isLoading}
            error={plugins.error}
            onPick={onPick}
        />
    );
}

export function pickedDeclared(p: MarketplacePlugin | null): DeclaredCapability[] {
    if (!p) return [];
    // The catalog row only carries flat family names — the structured
    // upper bound (paths/commands/hosts) lives in the manifest, which
    // the catalog doesn't currently store. The dialog renders fine
    // with just the family list; a future iteration can fetch the
    // manifest at pick-time to populate scope info.
    return p.capabilities.map((family) => ({ family }));
}

function PickerBody({
    query,
    setQuery,
    plugins,
    isLoading,
    error,
    onPick,
}: {
    query: string;
    setQuery: (q: string) => void;
    plugins: MarketplacePlugin[];
    isLoading: boolean;
    error: unknown;
    onPick: (p: MarketplacePlugin) => void;
}) {
    const tags = useTagFilter(plugins);
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[2] }}>
            <Input
                placeholder={MARKETPLACE_SEARCH_PLACEHOLDER}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                autoFocus
            />
            <TagChips filter={tags} />
            {isLoading ? (
                <div style={{ display: "flex", justifyContent: "center", padding: space[5] }}>
                    <Loader2 className="size-5 animate-spin" />
                </div>
            ) : error ? (
                <EmptyState
                    title="Couldn't load marketplace"
                    description={humanizeError(error)}
                />
            ) : plugins.length === 0 ? (
                <EmptyState
                    title="No plugins"
                    description={
                        query
                            ? `No plugin matches "${query}".`
                            : "The marketplace catalog is empty. Sync it from /marketplace first."
                    }
                />
            ) : (
                <ScrollArea className="max-h-[50vh]">
                    <ul
                        style={{
                            listStyle: "none",
                            margin: 0,
                            padding: 0,
                            display: "flex",
                            flexDirection: "column",
                            gap: space[1],
                        }}
                    >
                        {tags.filtered.map((p) => (
                            <li key={`${p.plugin_id}@${p.version}`}>
                                <button
                                    type="button"
                                    onClick={() => onPick(p)}
                                    style={{
                                        width: "100%",
                                        textAlign: "left",
                                        border: `1px solid ${palette.border}`,
                                        borderRadius: radius.lg,
                                        padding: space[3],
                                        background: palette.surface,
                                        cursor: "pointer",
                                        display: "flex",
                                        flexDirection: "column",
                                        gap: 2,
                                    }}
                                >
                                    <div
                                        style={{
                                            display: "flex",
                                            justifyContent: "space-between",
                                            alignItems: "baseline",
                                        }}
                                    >
                                        <span
                                            style={{
                                                fontSize: font.size.sm,
                                                fontWeight: 600,
                                                color: palette.textPrimary,
                                            }}
                                        >
                                            {p.name}
                                        </span>
                                        <span
                                            style={{
                                                fontSize: font.size.xs,
                                                color: palette.textMuted,
                                                display: "flex",
                                                gap: space[2],
                                                alignItems: "center",
                                            }}
                                        >
                                            <PublisherBadge status="marketplace" keyID={p.publisher_key_id} />
                                            v{p.version}
                                        </span>
                                    </div>
                                    <div
                                        style={{
                                            fontSize: font.size.xs,
                                            color: palette.textMuted,
                                            fontFamily: font.mono,
                                        }}
                                    >
                                        {p.plugin_id}
                                    </div>
                                    {p.description && (
                                        <div
                                            style={{
                                                fontSize: font.size.xs,
                                                color: palette.textSecondary,
                                            }}
                                        >
                                            {p.description}
                                        </div>
                                    )}
                                </button>
                            </li>
                        ))}
                    </ul>
                </ScrollArea>
            )}
        </div>
    );
}
