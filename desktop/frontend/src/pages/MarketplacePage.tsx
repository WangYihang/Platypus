import { useState } from "react";
import { useIsMutating, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { CircleAlert, CloudDownload, CloudOff, Store } from "lucide-react";
import { toast } from "sonner";

import GuideLink from "@/components/GuideLink";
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
    turnOnOfficialDirectory,
} from "../lib/api/marketplace";
import { humanizeError } from "../lib/humanizeError";
import { pluginAbout, pluginName } from "../lib/pluginName";
import { useAccess } from "../lib/useAccess";
import { TagChips, useTagFilter } from "./host/plugins/MarketplacePicker";
import IncludedPlugins from "./marketplace/IncludedPlugins";
import Mono from "@/components/Mono";
import StateView from "@/components/StateView";
import PageShell from "@/components/PageShell";
import { locale, useT, word } from "@/i18n";

const REFRESH = ["marketplace", "refresh"];

// The plugins of the marketplace, from the server's copy of the index
// (PLATYPUS_PLUGIN_INDEX, internal/core/plugin/catalog.go). Without an index the page says
// what to do. Installing starts at a host's Plugins view. Below are those of the server.
export default function MarketplacePage() {
    const t = useT();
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

    // Fetches the index, after turning the official one on if asked to.
    const refresh = useMutation({
        mutationKey: REFRESH,
        mutationFn: (turnOn: boolean): Promise<number | null> => (turnOn ? turnOnOfficialDirectory() : refreshCatalog()),
        // Nothing listed or no answer: the page says so.
        onSuccess: (count) => count && toast.success(t("plugins:market.synced", { count })),
        onError: (err) => toast.error(humanizeError(err)),
        // A failed sync is recorded too.
        onSettled: () => queryClient.invalidateQueries({ queryKey: ["marketplace"] }),
    });

    // Also when it was started before the page was left.
    const refreshing = useIsMutating({ mutationKey: REFRESH }) > 0;

    const listed = plugins.data && plugins.data.length > 0;
    return (
        <PageShell
            title={t("layout:nav.marketplace")}
            subtitle={status.data?.configured && <Subtitle {...status.data} />}
            actions={
                status.data?.configured && (
                    <Button size="sm" variant="outline" onClick={() => refresh.mutate(false)} loading={refreshing}>
                        <CloudDownload />
                        {t("plugins:market.sync")}
                    </Button>
                )
            }
        >
            {listed && status.data && <RefreshStatusLine {...status.data} />}

            {(listed || query) && (
                <Input
                    placeholder={t("plugins:search")}
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                />
            )}

            {!plugins.data || !status.data ? (
                <StateView
                    state="loading"
                    what={t("plugins:market.what")}
                    error={plugins.error ?? status.error}
                    onRetry={() => queryClient.invalidateQueries({ queryKey: ["marketplace"] })}
                />
            ) : listed ? (
                <PluginList plugins={plugins.data} />
            ) : query ? (
                <StateView state="no-match" what={t("plugins:plugins")} onClear={() => setQuery("")} />
            ) : (
                <NoPlugins {...status.data} onTurnOn={() => refresh.mutate(true)} turningOn={refreshing} />
            )}
            <IncludedPlugins query={query} />
        </PageShell>
    );
}

function Subtitle({ official }: MarketplaceStatus) {
    const t = useT();
    return t(official ? "plugins:market.official.subtitle" : "plugins:market.subtitle");
}

// NoPlugins says why the marketplace is empty.
function NoPlugins({ configured, official, official_available, status, onTurnOn, turningOn }: MarketplaceStatus & { onTurnOn: () => void; turningOn: boolean }) {
    const t = useT();
    const { can } = useAccess();
    if (!configured && official_available) {
        const mayTurnOn = can("admin:settings");
        return (
            <StateView
                state="empty"
                icon={<Store />}
                title={t("plugins:market.off.title")}
                description={
                    <div className="grid gap-2">
                        <p>{t("plugins:market.off.notNeeded")}</p>
                        <p>{t("plugins:market.official.what")}</p>
                        <p>{t(mayTurnOn ? "plugins:market.official.asks" : "plugins:market.official.who")}</p>
                    </div>
                }
                action={
                    mayTurnOn && (
                        <Button size="sm" onClick={onTurnOn} loading={turningOn}>
                            {t("plugins:market.official.use")}
                        </Button>
                    )
                }
            />
        );
    }
    if (!configured) {
        return (
            <StateView
                state="empty"
                icon={<Store />}
                title={t("plugins:market.off.title")}
                description={
                    <div className="grid gap-2">
                        <p>
                            {t("plugins:market.off.notNeeded")}
                        </p>
                        <p>
                            {t("plugins:market.off.how")}
                        </p>
                    </div>
                }
                action={
                    <Button asChild size="sm" variant="outline">
                        <GuideLink guide="marketplace" className="no-underline">{t("plugins:market.off.docs")}</GuideLink>
                    </Button>
                }
            />
        );
    }
    if (status === "never_synced") {
        return (
            <StateView
                state="empty"
                title={t("plugins:market.never.title")}
                description={t("plugins:market.never.hint")}
            />
        );
    }
    if (status.last_status === "not_published") {
        return (
            <StateView
                state="empty"
                icon={<Store />}
                title={t("plugins:market.official.nothing.title")}
                description={t("plugins:market.official.nothing.hint")}
            />
        );
    }
    if (official && unreachable(status)) {
        return (
            <StateView
                state="empty"
                icon={<CloudOff />}
                title={t("plugins:market.official.unreachable.title")}
                description={
                    <div className="grid gap-2">
                        <p>{t("plugins:market.official.unreachable.hint")}</p>
                        <p>{t("plugins:market.official.unreachable.offline")}</p>
                    </div>
                }
                action={
                    <Button asChild size="sm" variant="outline">
                        <GuideLink guide="marketplaceCopy" className="no-underline">{t("plugins:market.official.unreachable.docs")}</GuideLink>
                    </Button>
                }
            />
        );
    }
    if (status.last_status !== "ok") {
        return (
            // Mostly the server's words: which address it asked, and what was wrong.
            <StateView
                state="empty"
                icon={<CircleAlert className="text-danger" />}
                title={t("plugins:market.failed")}
                description={<span className="wrap-anywhere">{failure(status)}</span>}
            />
        );
    }
    return (
        <StateView
            state="empty"
            title={t("plugins:market.empty.title")}
            description={t("plugins:market.empty.hint", { time: syncedAt(status) })}
        />
    );
}

// No answer, or not from the website: that passes, and the list from before stays.
const unreachable = ({ last_status }: MarketplaceRefreshStatus) => last_status === "fetch_error" || last_status === "http_error";

const failure = (status: MarketplaceRefreshStatus) => word("plugins:market.failure", status.last_status, status.last_error || status.last_status);

const syncedAt = (status: MarketplaceRefreshStatus) => new Date(status.last_fetched_unix * 1000).toLocaleString(locale());

function RefreshStatusLine({ official, status }: MarketplaceStatus) {
    const t = useT();
    if (status === "never_synced") return null;
    const ok = status.last_status === "ok", later = official && unreachable(status);
    return (
        <div
            style={{
                fontSize: font.size.xs,
                color: ok || later ? palette.textMuted : palette.danger,
                display: "flex",
                flexWrap: "wrap",
                gap: space[1],
            }}
        >
            {/* After a failure, the time and the count are those of the failure. */}
            <span>{t(ok ? "plugins:market.lastSync" : "plugins:market.lastTry", { time: syncedAt(status) })}</span>
            {ok && (
                <>
                    <span>•</span>
                    <span>{t("plugins:market.versions", { count: status.plugin_count })}</span>
                </>
            )}
            <span>•</span>
            <span>
                {status.signed_at_unix
                    ? t("plugins:market.signed", { time: new Date(status.signed_at_unix * 1000).toLocaleDateString(locale()) })
                    : t("plugins:market.unsigned")}
            </span>
            {!ok && (
                <>
                    <span>•</span>
                    <span>{later ? t("plugins:market.official.unreachable.kept") : t("plugins:market.error", { error: failure(status) })}</span>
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
    const t = useT();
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
                        {pluginName({ ...plugin, id: plugin.plugin_id })}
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
                        {pluginAbout({ ...plugin, id: plugin.plugin_id })}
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
                    <span>{plugin.author || t("plugins:market.noAuthor")}</span>
                    {plugin.license && <span>{plugin.license}</span>}
                </div>
            </Link>
        </li>
    );
}
