import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { CircleAlert, CloudDownload, Store } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import { font, palette, radius, space } from "../layout/theme";
import {
    MarketplacePlugin,
    MarketplaceRefreshStatus,
    MarketplaceStatus,
    marketplaceStatus,
    refreshCatalog,
    searchPlugins,
} from "../lib/api/marketplace";
import { MARKETPLACE_DOCS_URL } from "../lib/docsLinks";
import { humanizeError } from "../lib/humanizeError";
import { MARKETPLACE_SEARCH_PLACEHOLDER, TagChips, useTagFilter } from "./host/plugins/MarketplacePicker";
import Mono from "@/components/Mono";
import StateView from "@/components/StateView";
import PageShell from "@/components/PageShell";

// /marketplace — global page (not project-scoped) listing plugins
// from the server's cached marketplace catalog. The cache is a
// mirror of the platypus-plugins index repo (see
// internal/core/plugin/catalog.go); a refresh hits the index URL
// configured via PLATYPUS_PLUGIN_INDEX server env. Without one there is
// nothing to refresh, and the page says what to do instead.
//
// Installing starts from a host's Plugins view.
export default function MarketplacePage() {
    const [query, setQuery] = useState("");
    const queryClient = useQueryClient();

    const plugins = useQuery({
        queryKey: ["marketplace", "search", query],
        queryFn: () => searchPlugins(query),
    });

    const status = useQuery({
        queryKey: ["marketplace", "status"],
        queryFn: marketplaceStatus,
        // Cheap; refresh status changes only on operator-triggered
        // refresh or the periodic worker. 30s background refetch is
        // plenty.
        refetchInterval: 30_000,
    });

    const refresh = useMutation({
        mutationFn: refreshCatalog,
        onSuccess: (count) => toast.success(`Marketplace synced: ${count} plugin versions`),
        onError: (err) => toast.error(humanizeError(err)),
        // A failed sync is recorded too.
        onSettled: () => queryClient.invalidateQueries({ queryKey: ["marketplace"] }),
    });

    const listed = plugins.data && plugins.data.length > 0;
    return (
        <PageShell
            title="Marketplace"
            subtitle={status.data?.configured && "Community plugins from the plugin index. Install them from a host's Plugins view."}
            actions={
                status.data?.configured && (
                    <Button size="sm" variant="outline" onClick={() => refresh.mutate()} loading={refresh.isPending}>
                        <CloudDownload />
                        Sync index
                    </Button>
                )
            }
        >
            {listed && status.data && <RefreshStatusLine status={status.data.status} />}

            {(listed || query) && (
                <Input
                    placeholder={MARKETPLACE_SEARCH_PLACEHOLDER}
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                />
            )}

            {!plugins.data || !status.data ? (
                <StateView
                    state="loading"
                    what="the marketplace"
                    error={plugins.error ?? status.error}
                    onRetry={() => queryClient.invalidateQueries({ queryKey: ["marketplace"] })}
                />
            ) : listed ? (
                <PluginList plugins={plugins.data} />
            ) : query ? (
                <StateView state="no-match" what="plugins" onClear={() => setQuery("")} />
            ) : (
                <NoPlugins {...status.data} />
            )}
        </PageShell>
    );
}

// NoPlugins says why the marketplace is empty.
function NoPlugins({ configured, status }: MarketplaceStatus) {
    if (!configured) {
        return (
            <StateView
                state="empty"
                icon={<Store />}
                title="No plugin marketplace is set up"
                description={
                    <div className="grid gap-2">
                        <p>
                            You do not need one for the built-in plugins: they are installed on hosts automatically. Find them
                            under Plugins on a host’s page. A plugin you built is installed there too, with Install from files.
                        </p>
                        <p>
                            To list plugins here, a server admin sets the address of a plugin index with PLATYPUS_PLUGIN_INDEX.
                        </p>
                    </div>
                }
                action={
                    <Button asChild size="sm" variant="outline">
                        <a href={MARKETPLACE_DOCS_URL} target="_blank" rel="noopener noreferrer">
                            How to set one up
                        </a>
                    </Button>
                }
            />
        );
    }
    if (status === "never_synced") {
        return (
            <StateView
                state="empty"
                title="Not synced yet"
                description="The server has not fetched the plugin index yet. Press Sync index to fetch it now."
            />
        );
    }
    if (status.last_status !== "ok") {
        return (
            // The server's words: which address it asked, and what was wrong.
            <StateView
                state="empty"
                icon={<CircleAlert className="text-danger" />}
                title="Could not fetch the plugin index"
                description={<span className="wrap-anywhere">{status.last_error || status.last_status}</span>}
            />
        );
    }
    return (
        <StateView
            state="empty"
            title="No plugins yet"
            description={`The plugin index lists none. Last synced ${syncedAt(status)}.`}
        />
    );
}

const syncedAt = (status: MarketplaceRefreshStatus) => new Date(status.last_fetched_unix * 1000).toLocaleString();

function RefreshStatusLine({ status }: Pick<MarketplaceStatus, "status">) {
    if (status === "never_synced") return null;
    const ok = status.last_status === "ok";
    return (
        <div
            style={{
                fontSize: font.size.xs,
                color: ok ? palette.textMuted : palette.danger,
                display: "flex",
                gap: space[1],
            }}
        >
            <span>Last sync: {syncedAt(status)}</span>
            <span>•</span>
            <span>{status.plugin_count} plugin versions</span>
            {!ok && (
                <>
                    <span>•</span>
                    <span>error: {status.last_error || status.last_status}</span>
                </>
            )}
        </div>
    );
}

function PluginList({ plugins }: { plugins: MarketplacePlugin[] }) {
    const tags = useTagFilter(plugins);
    return (
        <>
            <TagChips filter={tags} />
            <ul
                style={{
                    listStyle: "none",
                    padding: 0,
                    margin: 0,
                    display: "grid",
                    gap: space[2],
                    gridTemplateColumns: "repeat(auto-fill, minmax(320px, 1fr))",
                }}
            >
                {tags.filtered.map((p) => (
                    <PluginCard key={`${p.plugin_id}@${p.version}`} plugin={p} />
                ))}
            </ul>
        </>
    );
}

function PluginCard({ plugin }: { plugin: MarketplacePlugin }) {
    return (
        <li
            style={{
                border: `1px solid ${palette.border}`,
                borderRadius: radius.lg,
            }}
        >
            <Link
                to={`/marketplace/plugins/${encodeURIComponent(plugin.plugin_id)}`}
                style={{
                    display: "flex",
                    flexDirection: "column",
                    gap: space[1],
                    padding: space[3],
                    color: "inherit",
                    textDecoration: "none",
                }}
            >
                <div
                    style={{
                        display: "flex",
                        alignItems: "baseline",
                        justifyContent: "space-between",
                    }}
                >
                    <h3
                        style={{
                            margin: 0,
                            fontSize: font.size.base,
                            fontWeight: 600,
                            color: palette.textPrimary,
                        }}
                    >
                        {plugin.name}
                    </h3>
                    <Mono color={palette.textMuted}>v{plugin.version}</Mono>
                </div>
                <div
                    style={{
                        fontSize: font.size.xs,
                        color: palette.textMuted,
                        fontFamily: font.mono,
                    }}
                >
                    {plugin.plugin_id}
                </div>
                {plugin.description && (
                    <p style={{ margin: 0, fontSize: font.size.xs, color: palette.textSecondary }}>
                        {plugin.description}
                    </p>
                )}
                <div
                    style={{
                        display: "flex",
                        flexWrap: "wrap",
                        gap: space[1],
                        marginTop: space[1],
                    }}
                >
                    {plugin.capabilities?.map((c) => (
                        <span
                            key={c}
                            style={{
                                fontSize: font.size.xs,
                                background: palette.surfaceHover,
                                color: palette.textPrimary,
                                padding: "2px 6px",
                                borderRadius: radius.sm,
                                fontFamily: font.mono,
                            }}
                        >
                            {c}
                        </span>
                    ))}
                </div>
                <div
                    style={{
                        fontSize: font.size.xs,
                        color: palette.textMuted,
                        display: "flex",
                        justifyContent: "space-between",
                        marginTop: space[1],
                    }}
                >
                    <span>{plugin.author || "unknown"}</span>
                    {plugin.license && <span>{plugin.license}</span>}
                </div>
            </Link>
        </li>
    );
}
