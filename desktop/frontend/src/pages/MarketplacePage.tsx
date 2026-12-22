import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import { Input } from "@/components/ui/input";

import { font, palette, radius, space } from "../layout/theme";
import {
    MarketplacePlugin,
    MarketplaceRefreshStatus,
    refreshCatalog,
    refreshStatus,
    searchPlugins,
} from "../lib/api/marketplace";
import { humanizeError } from "../lib/humanizeError";
import { MARKETPLACE_SEARCH_PLACEHOLDER, TagChips, useTagFilter } from "./host/plugins/MarketplacePicker";
import Mono from "@/components/Mono";
import StateView from "@/components/StateView";
import PageShell from "@/components/PageShell";
import RefreshButton from "@/components/RefreshButton";

// /marketplace — global page (not project-scoped) listing plugins
// from the server's cached marketplace catalog. The cache is a SQLite
// mirror of the platypus-plugins index repo (see
// internal/core/plugin/catalog.go); a refresh hits the index URL
// configured via PLATYPUS_PLUGIN_INDEX server env.
//
// Per-agent install + capability-confirm dialog deliberately not in
// this page yet — operator picks a plugin from here, then navigates
// to the per-host page (forthcoming) to install on a target.
export default function MarketplacePage() {
    const [query, setQuery] = useState("");
    const queryClient = useQueryClient();

    const plugins = useQuery({
        queryKey: ["marketplace", "search", query],
        queryFn: () => searchPlugins(query),
    });

    const status = useQuery<MarketplaceRefreshStatus | "never_synced">({
        queryKey: ["marketplace", "status"],
        queryFn: refreshStatus,
        // Cheap; refresh status changes only on operator-triggered
        // refresh or the periodic worker. 30s background refetch is
        // plenty.
        refetchInterval: 30_000,
    });

    const refresh = useMutation({
        mutationFn: refreshCatalog,
        onSuccess: (count) => {
            toast.success(`Marketplace synced: ${count} plugin versions`);
            void queryClient.invalidateQueries({ queryKey: ["marketplace"] });
        },
        onError: (err) => toast.error(humanizeError(err)),
    });

    return (
        <PageShell
            title="Marketplace"
            subtitle="Community plugins cached from the platypus-plugins index. Pick one to install on a host."
            actions={<RefreshButton onClick={() => refresh.mutate()} loading={refresh.isPending} />}
        >

            {status.isSuccess && <RefreshStatusLine status={status.data} />}

            <Input
                placeholder={MARKETPLACE_SEARCH_PLACEHOLDER}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
            />

            {!plugins.data ? (
                <StateView state="loading" what="the marketplace" error={plugins.error} onRetry={plugins.refetch} />
            ) : plugins.data.length > 0 ? (
                <PluginList plugins={plugins.data} />
            ) : query ? (
                <StateView state="no-match" what="plugins" onClear={() => setQuery("")} />
            ) : (
                <StateView
                    state="empty"
                    title="No plugins yet"
                    description="The marketplace catalog is empty. Configure PLATYPUS_PLUGIN_INDEX on the server and click Refresh."
                />
            )}
        </PageShell>
    );
}

function RefreshStatusLine({
    status,
}: {
    status?: MarketplaceRefreshStatus | "never_synced";
}) {
    if (!status || status === "never_synced") {
        return (
            <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                Catalog has never been synced.
            </div>
        );
    }
    const when = new Date(status.last_fetched_unix * 1000).toLocaleString();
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
            <span>Last sync: {when}</span>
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
                    {plugin.capabilities.map((c) => (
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
