import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, ShieldCheck, ShieldOff } from "lucide-react";
import { toast } from "sonner";

import Card from "@/components/Card";
import EmptyState from "@/components/EmptyState";
import LoadMoreButton from "@/components/LoadMoreButton";
import PageShell from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StatusPill from "@/components/StatusPill";
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { space } from "@/layout/theme";
import { listSettings, updateSetting } from "@/lib/api";
import {
    type PluginPublisher,
    listPluginPublishers,
    untrustPluginPublisher,
} from "@/lib/api/plugin_publishers";
import { humanizeError } from "@/lib/humanizeError";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import PublisherBadge from "@/pages/host/plugins/PublisherBadge";

import TrustPublisherDialog from "./TrustPublisherDialog";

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

    const untrust = useMutation({
        mutationFn: (keyID: string) => untrustPluginPublisher(keyID),
        onSuccess: (_r, keyID) => {
            toast.success(`No longer trusting ${keyID}`);
            setUntrusting(null);
            void refresh();
        },
        onError: (e) => toast.error(`Untrust: ${humanizeError(e)}`),
    });

    return (
        <PageShell
            title="Plugin publishers"
            subtitle="Keys that may sign the plugins this server installs · admin only"
            bodyPadding={4}
            bodyStyle={{ display: "flex", flexDirection: "column", gap: space[4] }}
        >
            <UnknownPublishersCard />
            <Card
                padding={0}
                data-testid="plugin-publishers"
                header={
                    <div className="flex items-center justify-between">
                        <span className="font-medium">Publisher keys</span>
                        <Button size="sm" onClick={() => setTrusting({})} data-testid="trust-publisher">
                            <ShieldCheck className="size-3.5" />
                            Trust a key…
                        </Button>
                    </div>
                }
            >
                {list.isLoading ? (
                    <div className="flex justify-center p-6">
                        <Loader2 className="size-5 animate-spin" />
                    </div>
                ) : list.error ? (
                    <EmptyState title="Couldn't load publisher keys" description={humanizeError(list.error)} />
                ) : (
                    <PublisherTable
                        rows={list.items ?? []}
                        onTrust={(p) => setTrusting({ keyID: p.key_id, pubkey: p.pubkey, name: p.name })}
                        onUntrust={setUntrusting}
                    />
                )}
                {list.hasMore && <LoadMoreButton loading={list.loadingMore} onClick={list.loadMore} />}
            </Card>

            <TrustPublisherDialog
                initial={trusting}
                onClose={() => setTrusting(null)}
                onTrusted={() => void refresh()}
            />

            <AlertDialog open={untrusting !== null} onOpenChange={(o) => !o && setUntrusting(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>Stop trusting {untrusting?.name || untrusting?.key_id}?</AlertDialogTitle>
                        <AlertDialogDescription>
                            Plugins already installed keep running. New installs and upgrades signed by key{" "}
                            <span className="font-mono">{untrusting?.key_id}</span> are refused unless unknown publishers
                            are allowed or the marketplace lists the key for the plugin.
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>Cancel</AlertDialogCancel>
                        <AlertDialogAction
                            data-testid="untrust-confirm"
                            disabled={untrust.isPending}
                            onClick={(e) => {
                                e.preventDefault();
                                if (untrusting) untrust.mutate(untrusting.key_id);
                            }}
                        >
                            Stop trusting
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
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
            <div className="flex items-center gap-4">
                <div className="flex-1">
                    <div className="flex items-center gap-2 font-medium">
                        Allow unknown publishers
                        {d && <StatusPill tone={d.source === "db" ? "info" : "neutral"}>{d.source}</StatusPill>}
                    </div>
                    <div className="mt-1 text-xs text-text-secondary">
                        {d?.description ??
                            "Install plugins signed by keys that are neither the system key, listed by the marketplace, nor trusted here."}
                    </div>
                </div>
                {settings.isLoading ? (
                    <Loader2 className="size-4 animate-spin" />
                ) : (
                    <Switch
                        aria-label="Allow unknown publishers"
                        data-testid="allow-unknown-switch"
                        checked={d?.effective === true}
                        disabled={!d || save.isPending}
                        onCheckedChange={(v) => save.mutate(v)}
                    />
                )}
            </div>
        </Card>
    );
}

function PublisherTable({
    rows,
    onTrust,
    onUntrust,
}: {
    rows: PluginPublisher[];
    onTrust: (p: PluginPublisher) => void;
    onUntrust: (p: PluginPublisher) => void;
}) {
    return (
        <Table>
            <TableHeader>
                <TableRow>
                    <TableHead>Key id</TableHead>
                    <TableHead>Name</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>First seen</TableHead>
                    <TableHead>Marketplace plugins</TableHead>
                    <TableHead className="text-right" />
                </TableRow>
            </TableHeader>
            <TableBody>
                {rows.map((p) => (
                    <TableRow key={p.key_id} data-testid={`publisher-${p.key_id}`}>
                        <TableCell className="font-mono text-xs">{p.key_id}</TableCell>
                        <TableCell>{p.name || "—"}</TableCell>
                        <TableCell>
                            <PublisherBadge status={p.status} />
                        </TableCell>
                        <TableCell className="text-xs text-text-secondary">
                            <FirstSeen p={p} />
                        </TableCell>
                        <TableCell className="text-xs">{(p.marketplace_plugins ?? []).join(", ") || "—"}</TableCell>
                        <TableCell className="text-right">
                            <RowAction p={p} onTrust={onTrust} onUntrust={onUntrust} />
                        </TableCell>
                    </TableRow>
                ))}
            </TableBody>
        </Table>
    );
}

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
