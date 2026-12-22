// The marketplace catalog picker: search, then click a plugin
// version. Shared by the single-host install dialog and the bulk
// install (#508).

import { useMemo, useState } from "react";

import { useQuery } from "@tanstack/react-query";

import type { DeclaredCapability } from "@/components/CapabilityConfirmDialog";
import { Input } from "@/components/ui/input";
import { ScrollArea } from "@/components/ui/scroll-area";
import { space } from "@/layout/theme";
import { MarketplacePlugin, searchPlugins } from "@/lib/api/marketplace";

import PublisherBadge from "./PublisherBadge";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import ChoiceCard from "@/components/ChoiceCard";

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
                <Button
                    key={t}
                    type="button"
                    size="xs"
                    variant={filter.active === t ? "secondary" : "outline"}
                    aria-pressed={filter.active === t}
                    onClick={() => filter.toggle(t)}
                >
                    {t}
                </Button>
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
            onRetry={plugins.refetch}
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
    onRetry,
    onPick,
}: {
    query: string;
    setQuery: (q: string) => void;
    plugins: MarketplacePlugin[];
    isLoading: boolean;
    error: unknown;
    onRetry: () => unknown;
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
            {isLoading || error ? (
                <StateView state="loading" what="the marketplace" error={error} onRetry={onRetry} />
            ) : plugins.length === 0 ? (
                <StateView state="empty"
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
                                <ChoiceCard
                                    title={p.name}
                                    badge={
                                        <>
                                            <PublisherBadge status="marketplace" keyID={p.publisher_key_id} />
                                            <span className="font-mono text-xs text-text-muted">v{p.version}</span>
                                        </>
                                    }
                                    onClick={() => onPick(p)}
                                >
                                    <span className="font-mono text-text-muted">{p.plugin_id}</span>
                                    {p.description && <span>{p.description}</span>}
                                </ChoiceCard>
                            </li>
                        ))}
                    </ul>
                </ScrollArea>
            )}
        </div>
    );
}
