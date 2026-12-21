import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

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
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { type AgentUpgradeBatch, type Host, MAX_BULK_AGENTS, startBulkAgentUpgrade } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

import { plural, useAgentUpgradeSummary } from "../agentUpgrades";
import BulkTargetList from "./BulkTargetList";
import { BatchProgress, useUpgradeBatch } from "./UpgradeBatchProgress";
import { targetsFromHosts } from "./bulkTargets";

// BulkUpgradeDialog upgrades the agents of the previewed hosts of a
// tag-filtered list (#502) to the latest published build, a few at a
// time, and follows the batch. Offline hosts are sent too and come
// back skipped.
export default function BulkUpgradeDialog({
    projectID,
    hosts,
    selector,
    open,
    onOpenChange,
}: {
    projectID: string;
    hosts: readonly Host[];
    selector: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const qc = useQueryClient();
    const { data: summary } = useAgentUpgradeSummary(projectID);
    const latest = summary?.latest_agent_version || undefined;
    const [selected, setSelected] = useState<Set<string>>(
        () => new Set(hosts.filter((h) => h.agent_id).map((h) => h.id)),
    );
    const [confirming, setConfirming] = useState(false);
    const [batchID, setBatchID] = useState<string | null>(null);
    const batch = useUpgradeBatch(projectID, batchID);

    const agentIDs = useMemo(() => targetsFromHosts(hosts.filter((h) => selected.has(h.id))), [hosts, selected]);
    const n = agentIDs.length;
    const tooMany = n > MAX_BULK_AGENTS;

    const start = useMutation<AgentUpgradeBatch, Error>({
        mutationFn: () =>
            startBulkAgentUpgrade(projectID, {
                agent_ids: agentIDs,
                selector: selector || undefined,
                target_version: latest,
                channel: "stable",
            }),
        onSuccess: (b) => {
            qc.setQueryData(qk.agentUpgradeBatch(projectID, b.id), b);
            setBatchID(b.id);
            toast.info(`Agent upgrade started on ${plural(b.items.length, "host")}`);
        },
        onError: (e) => toast.error(`Bulk upgrade: ${humanizeError(e)}`),
        onSettled: () => setConfirming(false),
    });

    const target = latest ?? "the latest published build";

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-3xl" data-testid="bulk-upgrade-dialog">
                <DialogHeader>
                    <DialogTitle>Upgrade agents on {plural(n, "host")}</DialogTitle>
                    <DialogDescription>
                        {selector ? <>Hosts matching <span className="font-mono">{selector}</span>, as listed when this opened. </> : null}
                        Target version: <span className="font-mono" data-testid="bulk-upgrade-target">{target}</span>.
                    </DialogDescription>
                </DialogHeader>

                {batchID ? (
                    batch ? <BatchProgress batch={batch} /> : <p className="text-sm text-text-secondary">Starting…</p>
                ) : (
                    <>
                        <BulkTargetList
                            hosts={hosts}
                            selected={selected}
                            onChange={setSelected}
                            offlineNote="will be skipped and reported"
                            disabled={start.isPending}
                        />
                        {tooMany && (
                            <p className="text-sm text-danger">
                                At most {MAX_BULK_AGENTS} hosts per upgrade; untick {n - MAX_BULK_AGENTS}.
                            </p>
                        )}
                    </>
                )}

                <DialogFooter>
                    {batchID ? (
                        <Button variant="outline" onClick={() => onOpenChange(false)}>
                            Close
                        </Button>
                    ) : (
                        <>
                            <Button variant="outline" onClick={() => onOpenChange(false)}>
                                Cancel
                            </Button>
                            <Button
                                disabled={n === 0 || tooMany || start.isPending}
                                onClick={() => setConfirming(true)}
                                data-testid="bulk-upgrade-start"
                            >
                                Upgrade {plural(n, "agent")}
                            </Button>
                        </>
                    )}
                </DialogFooter>

                <AlertDialog open={confirming} onOpenChange={(o) => !o && !start.isPending && setConfirming(false)}>
                    <AlertDialogContent>
                        <AlertDialogHeader>
                            <AlertDialogTitle>
                                Upgrade {plural(n, "agent")}
                                {latest ? ` to ${latest}` : ""}?
                            </AlertDialogTitle>
                            <AlertDialogDescription>
                                Each agent fetches the signed manifest, verifies it, replaces its binary and
                                restarts under the new build; a few run at a time. Offline hosts are skipped.
                            </AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                            <AlertDialogCancel disabled={start.isPending}>Cancel</AlertDialogCancel>
                            <AlertDialogAction
                                disabled={start.isPending}
                                data-testid="bulk-upgrade-confirm"
                                onClick={(e) => {
                                    e.preventDefault();
                                    start.mutate();
                                }}
                            >
                                {start.isPending ? "Starting…" : "Upgrade"}
                            </AlertDialogAction>
                        </AlertDialogFooter>
                    </AlertDialogContent>
                </AlertDialog>
            </DialogContent>
        </Dialog>
    );
}
