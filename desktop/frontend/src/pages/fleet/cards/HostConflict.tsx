import { CSSProperties, useState } from "react";
import { AlertTriangle, CheckCircle2, Loader2 } from "lucide-react";
import { toast } from "sonner";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import Mono from "../../../components/Mono";
import { font, palette, radius } from "../../../layout/theme";
import { Host, getHost, replaceHost } from "../../../lib/api";
import { humanizeError } from "../../../lib/humanizeError";
import { qk } from "../../../lib/queryKeys";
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
        <span
            data-testid="host-conflict-badge"
            title={`This agent reported the ${field} of host ${name}, which belongs to another agent. Approve it as a new host, or let it replace ${name} if that machine reinstalled its agent.`}
            style={{
                display: "inline-flex",
                alignItems: "center",
                gap: 4,
                padding: "1px 6px",
                borderRadius: radius.sm,
                fontSize: font.size.xs,
                border: `1px solid ${palette.warning}`,
                color: palette.warning,
            }}
        >
            <AlertTriangle className="size-3" />
            {field} matches host <Mono>{name}</Mono>
        </span>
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
// with.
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
        },
        onError: (e) => toast.error(humanizeError(e)),
    });

    return (
        <AlertDialog open={open} onOpenChange={onOpenChange}>
            <AlertDialogContent data-testid="host-conflict-dialog">
                <AlertDialogHeader>
                    <AlertDialogTitle>
                        <AlertTriangle
                            className="size-4 inline-block mr-2"
                            style={{ color: palette.warning }}
                        />
                        {host.hostname || "This host"} reports the {field} of {name}
                    </AlertDialogTitle>
                    <AlertDialogDescription>
                        Host <Mono>{name}</Mono> belongs to another agent. If this is a
                        different machine, approve it as a new host. If it is{" "}
                        <Mono>{name}</Mono> with a reinstalled agent, replace{" "}
                        <Mono>{name}</Mono>: the new agent takes over its history, the old
                        agent's certificate is revoked and its link closed. Anyone holding an
                        enrollment token can claim any {field}, so replace only a machine you
                        know was reinstalled.
                    </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                    <AlertDialogCancel>Cancel</AlertDialogCancel>
                    <AlertDialogAction
                        data-testid="host-conflict-approve-new"
                        onClick={() => onApproveNew()}
                    >
                        Approve as a new host
                    </AlertDialogAction>
                    <AlertDialogAction
                        data-testid="host-conflict-replace"
                        disabled={replaceMu.isPending}
                        onClick={() => replaceMu.mutate()}
                    >
                        Replace {name}
                    </AlertDialogAction>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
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
                disabled={disabled}
                onClick={() => (conflicting ? setChoosing(true) : onApprove())}
                title={
                    conflicting
                        ? "Approve as a new host, or let it replace the host it conflicts with"
                        : "Allow this host to open a link and run RPCs"
                }
                data-testid={rest["data-testid"]}
                style={style}
            >
                {approving ? (
                    <Loader2 className="size-3.5 animate-spin" />
                ) : (
                    <CheckCircle2 className="size-3.5" />
                )}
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
