import { useState } from "react";
import { AlertTriangle } from "lucide-react";
import { toast } from "sonner";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import Mono from "../../components/Mono";
import { Host, getHost, replaceHost } from "../../lib/api";
import { qk } from "../../lib/queryKeys";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import { Badge } from "@/components/ui/badge";
import { hostName } from "@/lib/hostName";
import { type T, useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";

// An identity conflict: the agent of a pending host reported the
// machine id or fingerprint of another host that is bound to a
// different agent. The server never moves that host to the new agent
// on its own (anyone holding an enrollment token could claim it); the
// admin decides, approving the pending host as a new host or letting it
// replace the existing one (the machine reinstalled its agent).

const fieldLabel = (t: T, host: Host) =>
    word("hosts:conflict.field", host.conflict_field ?? "", t("hosts:conflict.identity"));

// useConflictTarget loads the host a pending host conflicts with, for
// its name. Disabled (and so harmless) for hosts without a conflict.
function useConflictTarget(host: Host) {
    const id = host.conflict_host_id ?? "";
    return useQuery({
        queryKey: qk.host(host.project_id, id),
        queryFn: () => getHost(host.project_id, id),
        enabled: id !== "",
        staleTime: 30_000,
    });
}

// ConflictBadge is the "machine id matches host X" marker on a pending
// host. Renders nothing for a host without a conflict.
export function ConflictBadge({ host }: { host: Host }) {
    const t = useT();
    const target = useConflictTarget(host);
    if (!host.conflict_host_id) return null;
    const name = target.data ? hostName(target.data) : host.conflict_host_id.slice(0, 8);
    const field = fieldLabel(t, host);
    return (
        <Badge
            tone="warning"
            data-testid="host-conflict-badge"
            title={t("hosts:conflict.badgeWhy", { field, host: name })}
        >
            <AlertTriangle />
            <Trans k="hosts:conflict.badge" values={{ field, host: name }} parts={{ name: <Mono /> }} />
        </Badge>
    );
}

interface DecisionProps {
    host: Host;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    // onApproveNew approves the pending host as a host of its own.
    onApproveNew: () => void;
    reason?: string;
}

// ConflictDecisionDialog is what Approve opens for a conflicting
// host: approve it as a new host, or replace the host it conflicts
// with. A choice of two, so it is not a ConfirmDialog.
export function ConflictDecisionDialog({ host, open, onOpenChange, onApproveNew, reason = "" }: DecisionProps) {
    const t = useT();
    const qc = useQueryClient();
    const target = useConflictTarget(host);
    const targetID = host.conflict_host_id ?? "";
    const name = target.data ? hostName(target.data) : targetID.slice(0, 8);
    const field = fieldLabel(t, host);
    const replaceMu = useMutation({
        mutationFn: () => replaceHost(host.project_id, host.id, targetID, reason),
        onSuccess: () => {
            toast.success(t("hosts:conflict.replaced", { host: name }));
            void qc.invalidateQueries({ queryKey: qk.hosts(host.project_id) });
            void qc.invalidateQueries({ queryKey: qk.pendingHosts(host.project_id) });
            void qc.invalidateQueries({ queryKey: qk.pendingHostsCount(host.project_id) });
            void qc.invalidateQueries({ queryKey: qk.host(host.project_id, targetID) });
            onOpenChange(false);
        },
    });

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent data-testid="host-conflict-dialog">
                <DialogHeader>
                    <DialogTitle>
                        {host.hostname
                            ? t("hosts:conflict.title", { host: host.hostname, field, other: name })
                            : t("hosts:conflict.titleUnnamed", { field, other: name })}
                    </DialogTitle>
                    <DialogDescription>
                        <Trans k="hosts:conflict.why" values={{ host: name, field }} parts={{ name: <Mono /> }} />
                    </DialogDescription>
                </DialogHeader>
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
                        {t("hosts:conflict.approveNew")}
                    </Button>
                    <Button
                        variant="destructive"
                        data-testid="host-conflict-replace"
                        loading={replaceMu.isPending}
                        onClick={() => replaceMu.mutate()}
                    >
                        {t("hosts:conflict.replace", { host: name })}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

// PendingConflict is ConflictBadge on its own line, for a pending host
// with a conflict only.
export function PendingConflict({ host, className }: { host: Host; className?: string }) {
    if (host.approval_status !== "pending" || !host.conflict_host_id) return null;
    return (
        <div className={className}>
            <ConflictBadge host={host} />
        </div>
    );
}

interface ApproveButtonProps {
    host: Host;
    disabled: boolean;
    approving: boolean;
    // onApprove approves the host (as a new host, for a conflicting one).
    onApprove: () => void;
    reason?: string;
    /** "outline" where the page has another main button. */
    variant?: "default" | "outline";
    "data-testid"?: string;
}

// ApproveButton approves a pending host. For a host with an identity
// conflict it opens ConflictDecisionDialog instead, so the admin
// chooses between a new host and replacing the existing one.
export function ApproveButton({ host, disabled, approving, onApprove, reason, variant, ...rest }: ApproveButtonProps) {
    const t = useT();
    const [choosing, setChoosing] = useState(false);
    const conflicting = Boolean(host.conflict_host_id);
    return (
        <>
            <Button
                type="button"
                variant={variant}
                size="sm"
                disabled={disabled} loading={approving}
                onClick={() => (conflicting ? setChoosing(true) : onApprove())}
                title={
                    conflicting
                        ? t("hosts:approve.conflictHint")
                        : t("hosts:approve.hint")
                }
                data-testid={rest["data-testid"]}
            >
                {conflicting ? t("hosts:approve.choose") : t("hosts:approve.do")}
            </Button>
            {conflicting && (
                <ConflictDecisionDialog
                    host={host}
                    open={choosing}
                    onOpenChange={setChoosing}
                    onApproveNew={onApprove}
                    reason={reason}
                />
            )}
        </>
    );
}

interface RejectButtonProps {
    host: Host;
    disabled: boolean;
    rejecting: boolean;
    onReject: () => unknown;
    reason?: string;
    "data-testid"?: string;
}

// RejectButton refuses a pending host, after asking.
export function RejectButton({ host, disabled, rejecting, onReject, reason, ...rest }: RejectButtonProps) {
    const t = useT();
    const [asking, setAsking] = useState(false);
    return (
        <>
            <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-danger hover:text-danger"
                disabled={disabled}
                loading={rejecting}
                onClick={() => setAsking(true)}
                title={t("hosts:reject.hint")}
                data-testid={rest["data-testid"]}
            >
                {t("hosts:reject.do")}
            </Button>
            <ConfirmDialog
                open={asking}
                onOpenChange={setAsking}
                title={host.hostname ? t("hosts:reject.title", { host: host.hostname }) : t("hosts:reject.titleUnnamed")}
                description={
                    <Trans
                        k="hosts:reject.why"
                        values={{ host: host.hostname || host.fingerprint.slice(0, 16) }}
                        parts={{ name: <Mono /> }}
                    />
                }
                confirmLabel={t("hosts:reject.confirm")}
                destructive
                onConfirm={onReject}
            >
                {reason && (
                    <p className="text-sm text-text-secondary">
                        <Trans k="hosts:reject.reason" values={{ reason }} parts={{ em: <em /> }} />
                    </p>
                )}
            </ConfirmDialog>
        </>
    );
}
