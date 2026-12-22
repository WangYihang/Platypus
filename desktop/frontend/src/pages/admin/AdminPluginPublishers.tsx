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

const ALLOW_UNKNOWN = "plugins.allow_unknown_publishers";
const PUBLISHERS_KEY = ["plugin-publishers"] as const;

// /admin/plugin-publishers — the server's plugin publisher trust list
// (#475), admin:settings like the other admin pages. The server
// installs a plugin only when the key that signed it is the system
// key, a key the configured marketplace lists for it, or a key trusted
// here, unless unknown publishers are allowed. Keys seen in installs
// or on agents are listed so an admin can decide on them.
export default function AdminPluginPublishers() {
    const qc = useQueryClient();
    const list = usePagedList(PUBLISHERS_KEY, (cursor) => listPluginPublishers(cursor));
    const [trusting, setTrusting] = useState<{ keyID?: string; pubkey?: string; name?: string } | null>(null);
    const [untrusting, setUntrusting] = useState<PluginPublisher | null>(null);
    const refresh = () => qc.invalidateQueries({ queryKey: PUBLISHERS_KEY });
    const columns = useMemo(
        () => publisherColumns((p) => setTrusting({ keyID: p.key_id, pubkey: p.pubkey, name: p.name }), setUntrusting),
        [],
    );

    return (
        <PageShell
            title="Plugin publishers"
            subtitle="Keys that may sign the plugins this server installs · admin only"
        >
            <UnknownPublishersCard />
            <Section
                title="Publisher keys"
                aside={
                    <Button size="sm" onClick={() => setTrusting({})} data-testid="trust-publisher">
                        <ShieldCheck />
                        Trust a key…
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
                    empty={<StateView state="empty" title="No publisher key was seen yet" />}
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
                title={`Stop trusting ${untrusting?.name || untrusting?.key_id}?`}
                description={
                    <>
                        Plugins already installed keep running. New installs and upgrades signed by key{" "}
                        <span className="font-mono">{untrusting?.key_id}</span> are refused unless unknown publishers
                        are allowed or the marketplace lists the key for the plugin.
                    </>
                }
                confirmLabel="Stop trusting"
                destructive
                onConfirm={async () => {
                    if (!untrusting) return;
                    await untrustPluginPublisher(untrusting.key_id);
                    toast.success(`No longer trusting ${untrusting.key_id}`);
                    void refresh();
                }}
            />
        </PageShell>
    );
}

// UnknownPublishersCard toggles plugins.allow_unknown_publishers.
function UnknownPublishersCard() {
    const qc = useQueryClient();
    const settings = useQuery({ queryKey: qk.adminSettings(), queryFn: listSettings, refetchOnWindowFocus: false });
    const d = settings.data?.find((s) => s.key === ALLOW_UNKNOWN);
    const save = useMutation({
        mutationFn: (allow: boolean) => updateSetting(ALLOW_UNKNOWN, allow),
        onSuccess: (_r, allow) => {
            toast.success(allow ? "Unknown publishers allowed" : "Unknown publishers refused");
            void qc.invalidateQueries({ queryKey: qk.adminSettings() });
        },
        onError: (e) => toast.error(`Save: ${humanizeError(e)}`),
    });
    return (
        <Card data-testid="allow-unknown-publishers">
            <SettingRow
                label={
                    <span className="flex items-center gap-2">
                        Allow unknown publishers
                        {d && <Badge tone={d.source === "db" ? "info" : "neutral"}>{d.source}</Badge>}
                    </span>
                }
                description={
                    d?.description ??
                    "Install plugins signed by keys that are neither the system key, listed by the marketplace, nor trusted here."
                }
                borderless
            >
                <Switch
                    aria-label="Allow unknown publishers"
                    data-testid="allow-unknown-switch"
                    checked={d?.effective === true}
                    disabled={!d || save.isPending}
                    onCheckedChange={(v) => save.mutate(v)}
                />
            </SettingRow>
            <InlineError error={settings.error} what="Could not load this setting" onRetry={settings.refetch} />
        </Card>
    );
}

const publisherColumns = (
    onTrust: (p: PluginPublisher) => void,
    onUntrust: (p: PluginPublisher) => void,
): ServerColumn<PluginPublisher>[] => [
    {
        id: "key",
        header: "Key ID",
        primary: true,
        cell: (p) => (
            <span className="font-mono" data-testid={`publisher-${p.key_id}`}>
                {p.key_id}
            </span>
        ),
    },
    { id: "name", header: "Name", phone: "left", cell: (p) => p.name || "—" },
    { id: "status", header: "Status", phone: "beside", cell: (p) => <PublisherBadge status={p.status} /> },
    {
        id: "first_seen",
        header: "First seen",
        phone: "right",
        className: "text-text-secondary",
        cell: (p) => <FirstSeen p={p} />,
    },
    {
        id: "plugins",
        header: "Marketplace plugins",
        className: "whitespace-normal text-text-secondary",
        cell: (p) => p.marketplace_plugins?.join(", ") || "—",
    },
    {
        id: "actions",
        header: "Actions",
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
    if (p.status === "system") return null;
    if (p.status === "trusted") {
        return (
            <Button size="sm" variant="outline" onClick={() => onUntrust(p)} data-testid={`untrust-${p.key_id}`}>
                <ShieldOff className="size-3.5" />
                Stop trusting
            </Button>
        );
    }
    return (
        <Button size="sm" variant="outline" onClick={() => onTrust(p)} data-testid={`trust-${p.key_id}`}>
            <ShieldCheck className="size-3.5" />
            Trust…
        </Button>
    );
}
