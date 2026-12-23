import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ShieldCheck, ShieldOff } from "lucide-react";
import { toast } from "sonner";

import Card from "@/components/Card";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import PageShell from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { listSettings, updateSetting } from "@/lib/api";
import {
    type PluginPublisher,
    listPluginPublishers,
    untrustPluginPublisher,
} from "@/lib/api/plugin_publishers";
import { humanizeError } from "@/lib/humanizeError";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE } from "@/lib/useTableState";
import PublisherBadge from "@/pages/host/plugins/PublisherBadge";

import TrustPublisherDialog from "./TrustPublisherDialog";
import { Badge } from "@/components/ui/badge";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import Section from "@/components/Section";
import SettingRow from "@/components/SettingRow";
import { type T, translated, useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";

const ALLOW_UNKNOWN = "plugins.allow_unknown_publishers";
const PUBLISHERS_KEY = ["plugin-publishers"] as const;

// /admin/plugin-publishers — the server's plugin publisher trust list
// (#475), admin:settings like the other admin pages. The server
// installs a plugin only when the key that signed it is the system
// key, a key the configured marketplace lists for it, or a key trusted
// here, unless unknown publishers are allowed. Keys seen in installs
// or on agents are listed so an admin can decide on them.
export default function AdminPluginPublishers() {
    const t = useT();
    const qc = useQueryClient();
    const list = usePagedList(PUBLISHERS_KEY, (cursor) => listPluginPublishers(cursor));
    const [trusting, setTrusting] = useState<{ keyID?: string; pubkey?: string; name?: string } | null>(null);
    const [untrusting, setUntrusting] = useState<PluginPublisher | null>(null);
    const refresh = () => qc.invalidateQueries({ queryKey: PUBLISHERS_KEY });
    const columns = useMemo(
        () => publisherColumns(t, (p) => setTrusting({ keyID: p.key_id, pubkey: p.pubkey, name: p.name }), setUntrusting),
        [t],
    );

    return (
        <PageShell
            title={t("layout:nav.pluginPublishers")}
            subtitle={t("admin:publishers.subtitle")}
        >
            <UnknownPublishersCard />
            <Section
                title={t("admin:publishers.keys")}
                aside={
                    <Button size="sm" onClick={() => setTrusting({})} data-testid="trust-publisher">
                        <ShieldCheck />
                        {t("admin:publishers.trustAny")}
                    </Button>
                }
            >
                <DataTable<PluginPublisher>
                    mode="server"
                    id="plugin-publishers"
                    noun="key"
                    state={FIXED_TABLE}
                    columns={columns}
                    page={list}
                    rowID={(p) => p.key_id}
                    empty={<StateView state="empty" title={t("admin:publishers.none")} />}
                />
            </Section>

            <TrustPublisherDialog
                initial={trusting}
                onClose={() => setTrusting(null)}
                onTrusted={() => void refresh()}
            />

            <ConfirmDialog
                open={untrusting !== null}
                onOpenChange={(o) => !o && setUntrusting(null)}
                title={t("admin:publishers.untrust.title", { publisher: untrusting?.name || untrusting?.key_id || "" })}
                description={
                    <Trans
                        k="admin:publishers.untrust.description"
                        values={{ id: untrusting?.key_id ?? "" }}
                        parts={{ mono: <span className="font-mono" /> }}
                    />
                }
                confirmLabel={t("admin:publishers.untrust.do")}
                destructive
                onConfirm={async () => {
                    if (!untrusting) return;
                    await untrustPluginPublisher(untrusting.key_id);
                    toast.success(t("admin:publishers.untrust.done", { id: untrusting.key_id }));
                    void refresh();
                }}
            />
        </PageShell>
    );
}

// UnknownPublishersCard toggles plugins.allow_unknown_publishers.
function UnknownPublishersCard() {
    const t = useT();
    const qc = useQueryClient();
    const settings = useQuery({ queryKey: qk.adminSettings(), queryFn: listSettings, refetchOnWindowFocus: false });
    const d = settings.data?.find((s) => s.key === ALLOW_UNKNOWN);
    const save = useMutation({
        mutationFn: (allow: boolean) => updateSetting(ALLOW_UNKNOWN, allow),
        onSuccess: (_r, allow) => {
            toast.success(allow ? t("admin:publishers.unknown.allowed") : t("admin:publishers.unknown.refused"));
            void qc.invalidateQueries({ queryKey: qk.adminSettings() });
        },
        onError: (e) => toast.error(t("admin:publishers.unknown.error", { error: humanizeError(e) })),
    });
    return (
        <Card data-testid="allow-unknown-publishers">
            <SettingRow
                label={
                    <span className="flex items-center gap-2">
                        {t("admin:publishers.unknown.label")}
                        {d && (
                            <Badge tone={d.source === "db" ? "info" : "neutral"}>
                                {word("admin:settings.source", d.source)}
                            </Badge>
                        )}
                    </span>
                }
                description={
                    d
                        ? translated("admin:settings.description", d.key, d.description)
                        : t("admin:publishers.unknown.description")
                }
                borderless
            >
                <Switch
                    aria-label={t("admin:publishers.unknown.label")}
                    data-testid="allow-unknown-switch"
                    checked={d?.effective === true}
                    disabled={!d || save.isPending}
                    onCheckedChange={(v) => save.mutate(v)}
                />
            </SettingRow>
            <InlineError error={settings.error} what={t("admin:publishers.unknown.failed")} onRetry={settings.refetch} />
        </Card>
    );
}

const publisherColumns = (
    t: T,
    onTrust: (p: PluginPublisher) => void,
    onUntrust: (p: PluginPublisher) => void,
): ServerColumn<PluginPublisher>[] => [
    {
        id: "key",
        header: t("admin:publishers.columns.key"),
        primary: true,
        cell: (p) => (
            <span className="font-mono" data-testid={`publisher-${p.key_id}`}>
                {p.key_id}
            </span>
        ),
    },
    { id: "name", header: t("common:labels.name"), phone: "left", cell: (p) => p.name || "—" },
    { id: "status", header: t("common:status.label"), phone: "beside", cell: (p) => <PublisherBadge status={p.status} /> },
    {
        id: "first_seen",
        header: t("admin:publishers.columns.firstSeen"),
        phone: "right",
        className: "text-text-secondary",
        cell: (p) => <FirstSeen p={p} />,
    },
    {
        id: "plugins",
        header: t("admin:publishers.columns.plugins"),
        className: "whitespace-normal text-text-secondary",
        cell: (p) => p.marketplace_plugins?.join(", ") || "—",
    },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "below",
        cell: (p) => <RowAction p={p} onTrust={onTrust} onUntrust={onUntrust} />,
    },
];

function FirstSeen({ p }: { p: PluginPublisher }) {
    if (!p.first_seen_at_unix) return <>—</>;
    return (
        <>
            <RelativeTime value={new Date(p.first_seen_at_unix * 1000)} />
            {p.first_seen_by && <span> · {p.first_seen_by}</span>}
        </>
    );
}

function RowAction({
    p,
    onTrust,
    onUntrust,
}: {
    p: PluginPublisher;
    onTrust: (p: PluginPublisher) => void;
    onUntrust: (p: PluginPublisher) => void;
}) {
    const t = useT();
    if (p.status === "system") return null;
    if (p.status === "trusted") {
        return (
            <Button size="sm" variant="outline" onClick={() => onUntrust(p)} data-testid={`untrust-${p.key_id}`}>
                <ShieldOff className="size-3.5" />
                {t("admin:publishers.untrust.do")}
            </Button>
        );
    }
    return (
        <Button size="sm" variant="outline" onClick={() => onTrust(p)} data-testid={`trust-${p.key_id}`}>
            <ShieldCheck className="size-3.5" />
            {t("admin:publishers.trustOne")}
        </Button>
    );
}
