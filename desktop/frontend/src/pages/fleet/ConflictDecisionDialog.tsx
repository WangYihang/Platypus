import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { type Host, replaceHost } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { qk } from "@/lib/queryKeys";

import { fieldLabel, useConflictTarget } from "./conflictTarget";

interface DecisionProps {
    host: Host;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    // onApproveNew approves the pending host as a host of its own.
    onApproveNew: () => void;
    onReplaced?: () => void;
    reason?: string;
}

// ConflictDecisionDialog is what Approve opens for a conflicting
// host: approve it as a new host, or replace the host it conflicts
// with. A choice of two, so it is not a ConfirmDialog.
export default function ConflictDecisionDialog({ host, open, onOpenChange, onApproveNew, onReplaced, reason = "" }: DecisionProps) {
    const t = useT();
    const qc = useQueryClient();
    const target = useConflictTarget(host);
    const targetID = host.conflict_host_id ?? "";
    const name = target.data ? hostName(target.data) : targetID.slice(0, 8);
    const field = fieldLabel(t, host);
    const works = host.approval_status === "approved";
    const replaceMu = useMutation({
        mutationFn: () => replaceHost(host.project_id, host.id, targetID, reason),
        onSuccess: () => {
            toast.success(t("hosts:conflict.replaced", { host: name }));
            void qc.invalidateQueries({ queryKey: qk.hosts(host.project_id) });
            void qc.invalidateQueries({ queryKey: qk.pendingHosts(host.project_id) });
            void qc.invalidateQueries({ queryKey: qk.pendingHostsCount(host.project_id) });
            void qc.invalidateQueries({ queryKey: qk.host(host.project_id, targetID) });
            onOpenChange(false);
            onReplaced?.();
        },
    });

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent data-testid="host-conflict-dialog">
                <DialogHeader>
                    <DialogTitle>
                        {works
                            ? t("hosts:reinstalled.title")
                            : host.hostname
                            ? t("hosts:conflict.title", { host: host.hostname, field, other: name })
                            : t("hosts:conflict.titleUnnamed", { field, other: name })}
                    </DialogTitle>
                    <DialogDescription className={works ? "text-left" : undefined}>
                        <Trans
                            k={works ? "hosts:reinstalled.again" : "hosts:conflict.why"}
                            values={{ host: name, field }}
                            parts={{ name: <Mono />, strong: <strong className="font-medium text-text-primary" /> }}
                        />
                    </DialogDescription>
                </DialogHeader>
                {works && <Consequences host={host} />}
                <InlineError error={replaceMu.error} />
                <DialogFooter>
                    <Button variant="outline" onClick={() => onOpenChange(false)}>
                        {t("common:actions.cancel")}
                    </Button>
                    <Button
                        data-testid="host-conflict-approve-new"
                        disabled={replaceMu.isPending}
                        onClick={() => {
                            onOpenChange(false);
                            onApproveNew();
                        }}
                    >
                        {t(works ? "hosts:reinstalled.keep" : "hosts:conflict.approveNew")}
                    </Button>
                    <Button
                        variant="destructive"
                        data-testid="host-conflict-replace"
                        loading={replaceMu.isPending}
                        onClick={() => replaceMu.mutate()}
                    >
                        {works ? t("hosts:reinstalled.replace") : t("hosts:conflict.replace", { host: name })}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

function Consequences({ host }: { host: Host }) {
    const t = useT();
    const parts = {
        strong: <strong className="font-medium text-text-primary" />,
        time: <RelativeTime value={host.first_seen_at} />,
    };
    return (
        <div className="space-y-3 text-sm text-text-secondary">
            <p>
                <Trans k="hosts:reinstalled.copy" parts={parts} />
            </p>
            <p>
                <Trans k="hosts:reinstalled.lost" parts={parts} />
            </p>
            <p>{t("hosts:reinstalled.claim")}</p>
        </div>
    );
}
