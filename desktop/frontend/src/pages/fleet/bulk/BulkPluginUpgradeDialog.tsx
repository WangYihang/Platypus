import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { type Host, MAX_BULK_AGENTS } from "@/lib/api";
import {
    type BulkInstallResponse,
    type PluginUpdate,
    type ScopeApproval,
    bulkUpgradePlugin,
} from "@/lib/api/agents/plugins";
import { explainInstallError } from "@/pages/host/plugins/installErrors";
import PublisherBadge from "@/pages/host/plugins/PublisherBadge";

import { InstallResults } from "./BulkInstallPluginDialog";
import BulkTargetList from "./BulkTargetList";
import ScopeApprovalGroups from "./ScopeApprovalGroups";
import { countInstallOutcomes, hostLabel, mergeBulkRows, targetsFromHosts } from "./bulkTargets";

function hostsLabel(n: number): string {
    return n === 1 ? "1 host" : `${n} hosts`;
}

// BulkPluginUpgradeDialog upgrades one plugin on the hosts that run an
// older version of it (#475), from the fleet's Plugin updates panel:
// untick hosts, type the number of hosts to confirm, then each host's
// outcome. Hosts whose change widens what the plugin may do report
// needs approval and get nothing; their changes are listed one per
// digest and each is approved, and sent again, on its own.
export default function BulkPluginUpgradeDialog({
    projectID,
    update,
    hosts,
    open,
    onOpenChange,
}: {
    projectID: string;
    update: PluginUpdate;
    /** The hosts behind, as listed when the dialog opened. */
    hosts: readonly Host[];
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const qc = useQueryClient();
    const version = update.latest_version ?? "";
    const [selected, setSelected] = useState<Set<string>>(() => new Set(hosts.map((h) => h.id)));
    const [typed, setTyped] = useState("");
    const [results, setResults] = useState<BulkInstallResponse | null>(null);
    const agentIDs = useMemo(() => targetsFromHosts(hosts.filter((h) => selected.has(h.id))), [hosts, selected]);
    const n = agentIDs.length;
    const names = useMemo(() => new Map(hosts.map((h) => [h.agent_id ?? "", hostLabel(h)])), [hosts]);

    const run = useMutation({
        mutationFn: (v: { agents: string[]; approve?: ScopeApproval }) =>
            bulkUpgradePlugin(projectID, v.agents, `plugin_updates:${update.plugin_id}`, update.plugin_id, version, v.approve),
        onSuccess: (res, v) => {
            const all = v.approve && results ? { ...res, results: mergeBulkRows(results.results, res.results) } : res;
            setResults(all);
            const c = countInstallOutcomes(all.results);
            const done = c.installed + c.up_to_date;
            (done === all.results.length ? toast.success : toast.warning)(
                `${update.plugin_id} ${version}: ${done} of ${all.results.length} hosts up to date`,
            );
            void qc.invalidateQueries({ queryKey: ["plugin-updates", projectID] });
            void qc.invalidateQueries({ queryKey: ["plugin-updates-paged", projectID] });
        },
        onError: (e) => toast.error(`Upgrade ${update.plugin_id}: ${explainInstallError(e)}`),
    });

    const confirmed = n <= 1 || typed.trim() === String(n);
    const canRun = n > 0 && n <= MAX_BULK_AGENTS && confirmed && !run.isPending;

    return (
        <Dialog open={open} onOpenChange={(o) => !run.isPending && onOpenChange(o)}>
            <DialogContent className="sm:max-w-3xl" data-testid="bulk-plugin-upgrade-dialog">
                <DialogHeader>
                    <DialogTitle>
                        Upgrade {update.plugin_id} to {version} on {hostsLabel(n)}
                    </DialogTitle>
                    <DialogDescription className="flex flex-wrap items-center gap-2">
                        <span>Signed by</span>
                        <span className="font-mono text-xs">{update.publisher_key_id}</span>
                        <PublisherBadge status={update.publisher_status} keyID={update.publisher_key_id} />
                        <span>
                            Each host keeps the capabilities it granted. A host whose change widens what the plugin may
                            do waits for your approval.
                        </span>
                    </DialogDescription>
                </DialogHeader>

                {results ? (
                    <>
                        <InstallResults response={results} names={names} />
                        <ScopeApprovalGroups
                            rows={results.results}
                            names={names}
                            verb="upgrade"
                            busy={run.isPending}
                            onApprove={(approve, agents) => run.mutate({ agents, approve })}
                        />
                    </>
                ) : run.isPending ? (
                    <div className="flex flex-col items-center gap-2 p-6 text-sm text-text-secondary">
                        <Loader2 className="size-6 animate-spin" />
                        Upgrading {hostsLabel(n)}, four at a time…
                    </div>
                ) : (
                    <div className="flex flex-col gap-3">
                        <BulkTargetList hosts={hosts} selected={selected} onChange={setSelected} />
                        {update.hosts_behind > hosts.length && (
                            <p className="text-xs text-text-secondary">
                                {update.hosts_behind - hosts.length} more hosts run an older version; upgrade them in a
                                second run.
                            </p>
                        )}
                        {n > MAX_BULK_AGENTS && (
                            <p className="text-sm text-danger">
                                At most {MAX_BULK_AGENTS} hosts per upgrade; untick {n - MAX_BULK_AGENTS}.
                            </p>
                        )}
                        {n > 1 && (
                            <div className="flex flex-col gap-1.5">
                                <Label htmlFor="bulk-plugin-upgrade-confirm">
                                    Type <span className="font-mono">{n}</span> to confirm upgrading {n} hosts
                                </Label>
                                <Input
                                    id="bulk-plugin-upgrade-confirm"
                                    className="w-32"
                                    inputMode="numeric"
                                    autoComplete="off"
                                    value={typed}
                                    onChange={(e) => setTyped(e.target.value)}
                                />
                            </div>
                        )}
                    </div>
                )}

                <DialogFooter>
                    {results ? (
                        <Button variant="outline" onClick={() => onOpenChange(false)}>
                            Close
                        </Button>
                    ) : (
                        <>
                            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={run.isPending}>
                                Cancel
                            </Button>
                            <Button
                                data-testid="bulk-plugin-upgrade-run"
                                disabled={!canRun}
                                onClick={() => run.mutate({ agents: agentIDs })}
                            >
                                Upgrade {hostsLabel(n)}
                            </Button>
                        </>
                    )}
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
