import { CSSProperties, useState } from "react";
import { AlertTriangle, CheckCircle2, XCircle } from "lucide-react";
import { toast } from "sonner";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import Mono from "../../../components/Mono";
import { Host, getHost, replaceHost } from "../../../lib/api";
import { qk } from "../../../lib/queryKeys";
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

// An identity conflict: the agent of a pending host reported the
// machine id or fingerprint of another host that is bound to a
// different agent. The server never moves that host to the new agent
// on its own (anyone holding an enrollment token could claim it); the
// admin decides, approving the pending host as a new host or letting it
// replace the existing one (the machine reinstalled its agent).

const fieldLabel: Record<string, string> = {
    machine_id: "machine id",
    fingerprint: "fingerprint",
};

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

export function hostLabel(h: Pick<Host, "primary_alias" | "hostname" | "id">): string {
    return h.primary_alias || h.hostname || h.id.slice(0, 8);
}

// ConflictBadge is the "machine id matches host X" marker on a pending
// host. Renders nothing for a host without a conflict.
export function ConflictBadge({ host }: { host: Host }) {
    const target = useConflictTarget(host);
    if (!host.conflict_host_id) return null;
    const name = target.data ? hostLabel(target.data) : host.conflict_host_id.slice(0, 8);
    const field = fieldLabel[host.conflict_field ?? ""] ?? "identity";
    return (
        <Badge
            tone="warning"
            data-testid="host-conflict-badge"
            title={`This agent reported the ${field} of host ${name}, which belongs to another agent. Approve it as a new host, or let it replace ${name} if that machine reinstalled its agent.`}
        >
            <AlertTriangle />
            {field} matches host <Mono>{name}</Mono>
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
    const qc = useQueryClient();
    const target = useConflictTarget(host);
    const targetID = host.conflict_host_id ?? "";
    const name = target.data ? hostLabel(target.data) : targetID.slice(0, 8);
    const field = fieldLabel[host.conflict_field ?? ""] ?? "identity";
    const replaceMu = useMutation({
        mutationFn: () => replaceHost(host.project_id, host.id, targetID, reason),
        onSuccess: () => {
            toast.success(`Host ${name} now runs the new agent`);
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
                        {host.hostname || "This host"} reports the {field} of {name}
                    </DialogTitle>
                    <DialogDescription>
                        Host <Mono>{name}</Mono> belongs to another agent. If this is a
                        different machine, approve it as a new host. If it is{" "}
                        <Mono>{name}</Mono> with a reinstalled agent, replace{" "}
                        <Mono>{name}</Mono>: the new agent takes over its history, the old
                        agent's certificate is revoked and its link closed. Anyone holding an
                        enrollment token can claim any {field}, so replace only a machine you
                        know was reinstalled.
                    </DialogDescription>
                </DialogHeader>
                <InlineError error={replaceMu.error} />
                <DialogFooter>
                    <Button variant="outline" onClick={() => onOpenChange(false)}>
                        Cancel
                    </Button>
                    <Button
                        data-testid="host-conflict-approve-new"
                        disabled={replaceMu.isPending}
                        onClick={() => {
                            onOpenChange(false);
                            onApproveNew();
                        }}
                    >
                        Approve as a new host
                    </Button>
                    <Button
                        variant="destructive"
                        data-testid="host-conflict-replace"
                        loading={replaceMu.isPending}
                        onClick={() => replaceMu.mutate()}
                    >
                        Replace {name}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

// PendingConflict is ConflictBadge on its own line, for a pending host
// with a conflict only.
export function PendingConflict({ host, style }: { host: Host; style?: CSSProperties }) {
    if (host.approval_status !== "pending" || !host.conflict_host_id) return null;
    return (
        <div style={style}>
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
    style?: CSSProperties;
    "data-testid"?: string;
}

// ApproveButton approves a pending host. For a host with an identity
// conflict it opens ConflictDecisionDialog instead, so the admin
// chooses between a new host and replacing the existing one.
export function ApproveButton({ host, disabled, approving, onApprove, reason, style, ...rest }: ApproveButtonProps) {
    const [choosing, setChoosing] = useState(false);
    const conflicting = Boolean(host.conflict_host_id);
    return (
        <>
            <Button
                type="button"
                size="sm"
                disabled={disabled} loading={approving}
                onClick={() => (conflicting ? setChoosing(true) : onApprove())}
                title={
                    conflicting
                        ? "Approve as a new host, or let it replace the host it conflicts with"
                        : "Allow this host to open a link and run RPCs"
                }
                data-testid={rest["data-testid"]}
                style={style}
            >
                <CheckCircle2 className="size-3.5" />
                {conflicting ? "Approve…" : "Approve"}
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
    style?: CSSProperties;
    "data-testid"?: string;
}

// RejectButton refuses a pending host, after asking.
export function RejectButton({ host, disabled, rejecting, onReject, reason, style, ...rest }: RejectButtonProps) {
    const [asking, setAsking] = useState(false);
    return (
        <>
            <Button
                type="button"
                variant="destructive"
                size="sm"
                disabled={disabled}
                loading={rejecting}
                onClick={() => setAsking(true)}
                title="Refuse this enrollment; the host must re-enroll with a fresh install token to try again"
                data-testid={rest["data-testid"]}
                style={style}
            >
                <XCircle />
                Reject
            </Button>
            <ConfirmDialog
                open={asking}
                onOpenChange={setAsking}
                title={`Reject ${host.hostname || "this host"}?`}
                description={
                    <>
                        The agent's cert chain stays valid, but the link gate will refuse the next reconnect.
                        To retry, the operator of{" "}
                        <Mono>{host.hostname || host.fingerprint.slice(0, 16)}</Mono> must re-enroll with a
                        fresh install token.
                    </>
                }
                confirmLabel="Reject host"
                destructive
                onConfirm={onReject}
            >
                {reason && (
                    <p className="text-sm text-text-secondary">
                        Recorded reason: <em>{reason}</em>
                    </p>
                )}
            </ConfirmDialog>
        </>
    );
}
