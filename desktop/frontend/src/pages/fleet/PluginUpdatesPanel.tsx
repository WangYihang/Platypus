import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowUpCircle } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import LoadMoreButton from "@/components/LoadMoreButton";
import Mono from "@/components/Mono";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { hostHref } from "@/layout/nav";
import { font, palette, radius, space } from "@/layout/theme";
import { type Host, listHosts } from "@/lib/api";
import { type PluginUpdate, listPluginUpdates } from "@/lib/api/agents/plugins";
import { humanizeError } from "@/lib/humanizeError";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import PublisherBadge from "@/pages/host/plugins/PublisherBadge";

import BulkPluginUpgradeDialog from "./bulk/BulkPluginUpgradeDialog";
import { useT } from "@/i18n";

type Open = { update: PluginUpdate; hosts: Host[]; key: number };

// PluginUpdatesPanel is the fleet's list of plugins with a newer
// marketplace version from the same publisher (#475), above the host
// list: per plugin the versions hosts run, the latest and how many
// hosts are behind, and Upgrade all, which opens the bulk upgrade on
// those hosts. It also names the hosts with a version that the plugin index
// withdrew. Paged by plugin id like the server; hidden when no plugin is
// behind or withdrawn.
export default function PluginUpdatesPanel({ projectID, slug }: { projectID: string; slug: string }) {
    const t = useT();
    const list = usePagedList([...qk.pluginUpdates(projectID), "pages"], (cursor) => listPluginUpdates(projectID, cursor));
    const behind = useMemo(() => (list.items ?? []).filter((u) => u.hosts_behind > 0 && u.latest_version), [list.items]);
    const withdrawn = useMemo(() => (list.items ?? []).filter((u) => u.withdrawn_hosts?.length), [list.items]);
    const qc = useQueryClient();
    const [open, setOpen] = useState<Open | null>(null);

    if (behind.length === 0 && withdrawn.length === 0 && !list.hasMore && !open) return null;

    // The upgrade needs every host that is behind, which may be all of them.
    const start = async (update: PluginUpdate) => {
        const ids = new Set(update.behind_agent_ids ?? []);
        const hosts = await qc.fetchQuery({ queryKey: qk.hosts(projectID), queryFn: () => listHosts(projectID) });
        setOpen({ update, hosts: hosts.filter((h) => h.agent_id && ids.has(h.agent_id)), key: Date.now() });
    };

    return (
        <div
            data-testid="plugin-updates-panel"
            style={{
                margin: `${space[3]} ${space[8]} 0`,
                padding: `${space[3]} ${space[4]}`,
                border: `1px solid ${palette.info}`,
                borderRadius: radius.md,
                fontSize: font.size.sm,
                display: "flex",
                flexDirection: "column",
                gap: space[2],
            }}
        >
            <div style={{ display: "flex", alignItems: "center", gap: space[2], fontWeight: 500 }}>
                <ArrowUpCircle className="size-4" style={{ color: palette.info }} />
                {t("hosts:plugins.title")}
            </div>
            {withdrawn.map((u) => (
                <WithdrawnRow key={`${u.plugin_id}|${u.publisher_key_id}`} update={u} slug={slug} />
            ))}
            {behind.map((u) => (
                <UpdateRow key={`${u.plugin_id}|${u.publisher_key_id}`} update={u} onUpgrade={() => void start(u).catch((e) => toast.error(humanizeError(e)))} />
            ))}
            {list.hasMore && <LoadMoreButton loading={list.loadingMore} onClick={list.loadMore} />}
            {open && (
                <BulkPluginUpgradeDialog
                    key={open.key}
                    projectID={projectID}
                    update={open.update}
                    hosts={open.hosts}
                    open
                    onOpenChange={(o) => !o && setOpen(null)}
                />
            )}
        </div>
    );
}

function WithdrawnRow({ update, slug }: { update: PluginUpdate; slug: string }) {
    const t = useT();
    const bad = update.installed.filter((v) => v.withdrawn_reason);
    const hosts = update.withdrawn_hosts ?? [];
    const more = bad.reduce((n, v) => n + v.hosts, 0) - hosts.length;
    return (
        <Alert tone="danger" title={<><Mono>{update.plugin_id}</Mono> {t("plugins:withdrawn.title")}</>}>
            {bad.map((v) => (
                <p key={v.version}>{t("hosts:plugins.withdrawn", { version: v.version, reason: v.withdrawn_reason! })}</p>
            ))}
            <p className="flex flex-wrap gap-x-3">
                {t("hosts:plugins.removeFrom")}
                {hosts.map((h) => (
                    <Link key={h.id} className="underline" to={hostHref(slug, h.id, "plugins")}>
                        {h.name || h.id}
                    </Link>
                ))}
                {more > 0 && <span>{t("hosts:plugins.more", { n: more })}</span>}
            </p>
        </Alert>
    );
}

function UpdateRow({ update, onUpgrade }: { update: PluginUpdate; onUpgrade: () => void }) {
    const t = useT();
    const runs = update.installed.map((v) => t("hosts:plugins.versionOn", { version: v.version, n: v.hosts })).join(t("common:comma"));
    return (
        <div
            data-testid={`plugin-update-row-${update.plugin_id}`}
            style={{
                display: "flex",
                alignItems: "center",
                gap: space[3],
                paddingTop: space[2],
                borderTop: `1px solid ${palette.border}`,
            }}
        >
            <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: space[2] }}>
                    <span style={{ fontFamily: font.mono, overflowWrap: "anywhere" }}>{update.plugin_id}</span>
                    <PublisherBadge status={update.publisher_status} keyID={update.publisher_key_id} />
                </div>
                <div style={{ color: palette.textSecondary, fontSize: font.size.xs, marginTop: 2 }}>
                    {t("hosts:plugins.behind", { count: update.hosts_behind, version: update.latest_version ?? "", runs })}
                </div>
            </div>
            <Button size="sm" onClick={onUpgrade} data-testid={`plugin-update-all-${update.plugin_id}`}>
                {t("hosts:plugins.upgradeAll")}
            </Button>
        </div>
    );
}
