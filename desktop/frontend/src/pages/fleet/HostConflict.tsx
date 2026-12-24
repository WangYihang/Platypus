import { Suspense, useState } from "react";
import { AlertTriangle } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";

import Mono from "../../components/Mono";
import RelativeTime from "../../components/RelativeTime";
import type { Host } from "../../lib/api";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import ConfirmDialog from "@/components/ConfirmDialog";
import { asDialog, lazyPart } from "@/components/lazyPart";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref } from "@/layout/nav";
import { hostName } from "@/lib/hostName";
import { useT, withTexts } from "@/i18n";
import Trans from "@/i18n/Trans";

import { fieldLabel, useConflictTarget, useHost } from "./conflictTarget";
import { useApprovalMutations } from "./useApprovalMutations";

// An identity conflict: the agent of a pending host reported the
// machine id or fingerprint of another host that is bound to a
// different agent. The server never moves that host to the new agent
// on its own (anyone holding an enrollment token could claim it); the
// admin decides, approving the pending host as a new host or letting it
// replace the existing one (the machine reinstalled its agent). A host
// that works already is asked about too, while the other one is offline.

// MachineIDHolder says that the agent did report a machine id, and which host
// has it. Undefined name: the reader may not see that host.
export function MachineIDHolder({ host }: { host: Host }) {
    const t = useT();
    const { slug } = useCurrentProject();
    const id = host.machine_id_holder ?? "";
    const holder = useHost(host.project_id, id);
    const clone = host.machine?.clone;
    const whose = holder.data ? (
        <Trans
            k={clone ? "hosts:reinstalled.cloneOf" : "hosts:reinstalled.idOfHost"}
            values={{ host: hostName(holder.data) }}
            parts={{ name: <Link to={hostHref(slug, id)} className="underline underline-offset-2" /> }}
        />
    ) : (
        t(clone ? "hosts:reinstalled.clone" : "hosts:reinstalled.idOfAnother")
    );
    if (!clone || host.os !== "linux") return <>{whose}</>;
    return (
        <>
            {whose}
            <div className="text-text-secondary">
                <Trans k="hosts:reinstalled.cloneFix" parts={{ code: <Mono /> }} />
            </div>
        </>
    );
}

// SameHardware follows the value that a host shares with the one that it
// perhaps is.
export function SameHardware({ host }: { host: Host }) {
    const t = useT();
    const target = useConflictTarget(host);
    if (!target.data) return null;
    return <span className="text-text-secondary">{t("hosts:reinstalled.sameAs", { host: hostName(target.data) })}</span>;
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

// Loaded when somebody opens it: most hosts have no conflict.
const ConflictDecisionDialog = lazyPart(withTexts(() => import("./ConflictDecisionDialog"), "hosts"), asDialog);

const reason = ({ conflict_field: f }: Host) => (f === "hardware_id" || f === "serial_number" ? f : "machine_id");

// Reinstalled is the notice on the page of a working host that may be another
// one, installed again. The server sends the mark only while that one is
// offline.
export function Reinstalled({ host, canDecide }: { host: Host; canDecide: boolean }) {
    const t = useT();
    const navigate = useNavigate();
    const project = useCurrentProject();
    const target = useConflictTarget(host);
    const { approveMu } = useApprovalMutations(host.project_id);
    const [choosing, setChoosing] = useState(false);
    if (!target.data) return null;
    const other = target.data;
    return (
        <Alert
            tone="warning"
            data-testid="host-reinstalled"
            title={t("hosts:reinstalled.banner", { host: hostName(other) })}
            action={
                canDecide && (
                    <Button size="sm" variant="outline" loading={approveMu.isPending} onClick={() => setChoosing(true)}>
                        {t("hosts:reinstalled.choose")}
                    </Button>
                )
            }
        >
            <Trans
                k={canDecide ? "hosts:reinstalled.bannerYours" : "hosts:reinstalled.bannerWhy"}
                values={{ host: hostName(other), same: t(`hosts:reinstalled.same.${reason(host)}`) }}
                parts={{ name: <Mono />, time: <RelativeTime value={other.last_seen_at} /> }}
            />
            {choosing && (
                <Suspense>
                    <ConflictDecisionDialog
                        host={host}
                        open
                        onOpenChange={setChoosing}
                        onApproveNew={() => approveMu.mutate({ hid: host.id, reason: "", kept: true })}
                        onReplaced={() => navigate(hostHref(project.slug, other.id), { replace: true })}
                    />
                </Suspense>
            )}
        </Alert>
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
    // On the page of the host, which is gone once it replaced another one.
    opensReplaced?: boolean;
    reason?: string;
    /** "outline" where the page has another main button. */
    variant?: "default" | "outline";
    "data-testid"?: string;
}

// ApproveButton approves a pending host. For a host with an identity
// conflict it opens ConflictDecisionDialog instead, so the admin
// chooses between a new host and replacing the existing one.
export function ApproveButton({ host, disabled, approving, onApprove, opensReplaced, reason, variant, ...rest }: ApproveButtonProps) {
    const t = useT();
    const navigate = useNavigate();
    const { slug } = useCurrentProject();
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
            {conflicting && choosing && (
                <Suspense>
                    <ConflictDecisionDialog
                        host={host}
                        open
                        onOpenChange={setChoosing}
                        onApproveNew={onApprove}
                        onReplaced={() => opensReplaced && navigate(hostHref(slug, host.conflict_host_id!), { replace: true })}
                        reason={reason}
                    />
                </Suspense>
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
