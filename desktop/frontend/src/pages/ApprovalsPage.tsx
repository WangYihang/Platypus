import { useState } from "react";
import { CheckCircle2 } from "lucide-react";
import { toast } from "sonner";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import Mono from "../components/Mono";
import RemoteAddr from "../components/RemoteAddr";
import RefreshButton from "../components/RefreshButton";
import { useCurrentProject } from "../layout/ProjectShell";
import { font, palette, space } from "../layout/theme";
import {
    Host,
    approveHost,
    listPendingApprovals,
    rejectHost,
} from "../lib/api";
import { humanizeError } from "../lib/humanizeError";
import { qk } from "../lib/queryKeys";
import { Input } from "@/components/ui/input";
import { ApproveButton, PendingConflict, RejectButton } from "./fleet/cards/HostConflict";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import StateView from "@/components/StateView";
import InlineError from "@/components/InlineError";
import { Badge } from "@/components/ui/badge";
import Card from "@/components/Card";
import Toolbar from "@/components/Toolbar";

// ApprovalsPage is the per-project queue of fresh agent enrollments
// awaiting an admin decision. Every fresh enroll lands here unless
// the redeemed install token had auto_approve=true. Operators sanity-
// check the reported hostname / IP / OS, optionally drop a reason
// note, and click Approve or Reject.
//
// A tab of EnrollmentPage, which owns the heading.
//
// Reject is destructive (the agent's cert chain still validates, but
// the link gate refuses the next reconnect — to retry, the host has
// to be re-enrolled with a fresh install token), so we wrap it in an
// AlertDialog confirmation. Approve fires straight through; the worst
// case is approving something you shouldn't have, which the admin can
// undo by clicking Reject from Fleet on the host detail.
export default function ApprovalsPage() {
    const project = useCurrentProject();
    const qc = useQueryClient();

    const { data: hosts, error, isFetching, refetch } = useQuery({
        queryKey: qk.pendingHosts(project.id),
        queryFn: () => listPendingApprovals(project.id),
        // Live polling so a host that just enrolled appears within a
        // few seconds without the admin having to click Refresh.
        refetchInterval: 5000,
        refetchIntervalInBackground: false,
    });

    function invalidatePending() {
        void qc.invalidateQueries({ queryKey: qk.pendingHosts(project.id) });
        void qc.invalidateQueries({ queryKey: qk.pendingHostsCount(project.id) });
        void qc.invalidateQueries({ queryKey: qk.hosts(project.id) });
    }

    const approveMu = useMutation({
        mutationFn: ({ hid, reason }: { hid: string; reason: string }) =>
            approveHost(project.id, hid, reason),
        onSuccess: () => {
            toast.success("Host approved");
            invalidatePending();
        },
        onError: (e) => toast.error(humanizeError(e)),
    });
    const rejectMu = useMutation({
        mutationFn: ({ hid, reason }: { hid: string; reason: string }) =>
            rejectHost(project.id, hid, reason),
        onSuccess: () => {
            toast.success("Host rejected");
            invalidatePending();
        },
    });

    return (
        <div className="grid gap-4">
            <Toolbar
                left={
                    <span className="text-xs text-text-muted">
                        {hosts ? `${hosts.length} pending · ` : ""}auto-expire 24 h
                    </span>
                }
                right={
                    <RefreshButton
                        onClick={() => void refetch()}
                        loading={isFetching}
                        aria-label="Refresh pending approvals"
                    />
                }
            />
            {hosts && <InlineError error={error} onRetry={refetch} />}
            {!hosts ? (
                <StateView state="loading" what="pending hosts" error={error} onRetry={refetch} />
            ) : hosts.length === 0 ? (
                <StateView
                    state="empty"
                    icon={<CheckCircle2 />}
                    title="No pending hosts"
                    description="Fresh enrollments land here. New agents that try to open a link before approval are turned away with HTTP 425; they retry on a backoff and connect automatically once you Approve."
                />
            ) : (
                <Card flush>
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>Hostname</TableHead>
                                <TableHead>OS</TableHead>
                                <TableHead>Primary IP</TableHead>
                                <TableHead>Egress</TableHead>
                                <TableHead>First seen</TableHead>
                                <TableHead>Fingerprint</TableHead>
                                <TableHead style={{ textAlign: "right" }}>Decision</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {hosts.map((h) => (
                                <ApprovalRow
                                    key={h.id}
                                    host={h}
                                    approving={approveMu.isPending}
                                    rejecting={rejectMu.isPending}
                                    onApprove={(reason) =>
                                        approveMu.mutate({ hid: h.id, reason })
                                    }
                                    onReject={(reason) =>
                                        rejectMu.mutateAsync({ hid: h.id, reason })
                                    }
                                />
                            ))}
                        </TableBody>
                    </Table>
                </Card>
            )}
        </div>
    );
}

function ApprovalRow({
    host,
    approving,
    rejecting,
    onApprove,
    onReject,
}: {
    host: Host;
    approving: boolean;
    rejecting: boolean;
    onApprove: (reason: string) => void;
    onReject: (reason: string) => unknown;
}) {
    const [reason, setReason] = useState("");

    return (
        <TableRow>
            <TableCell style={{ fontWeight: 500 }}>
                {host.hostname || <span style={{ color: palette.textMuted }}>—</span>}
                <PendingConflict host={host} style={{ marginTop: 4, fontWeight: 400 }} />
            </TableCell>
            <TableCell>
                {host.os || <span style={{ color: palette.textMuted }}>—</span>}
            </TableCell>
            <TableCell>
                {host.primary_ip ? (
                    <RemoteAddr addr={host.primary_ip} info={host.primary_ip_info} />
                ) : (
                    <span style={{ color: palette.textMuted }}>—</span>
                )}
            </TableCell>
            <TableCell>
                {host.egress_ip ? (
                    <RemoteAddr addr={host.egress_ip} info={host.egress_ip_info} />
                ) : (
                    <span style={{ color: palette.textMuted }}>—</span>
                )}
            </TableCell>
            <TableCell>
                <span style={{ color: palette.textMuted }}>
                    {new Date(host.first_seen_at).toLocaleString()}
                </span>
            </TableCell>
            <TableCell>
                <Mono style={{ fontSize: font.size.xs }}>
                    {host.fingerprint.slice(0, 16)}…
                </Mono>
                {host.fingerprint_fallback && (
                    <Badge
                        className="ml-1.5"
                        title="Agent didn't report a stable platform machine_id; identity is hostname + sorted MACs"
                    >
                        fallback
                    </Badge>
                )}
            </TableCell>
            <TableCell>
                <div
                    style={{
                        display: "flex",
                        gap: space[2],
                        alignItems: "center",
                        justifyContent: "flex-end",
                    }}
                >
                    <Input
                        placeholder="Reason (optional)"
                        value={reason}
                        onChange={(e) => setReason(e.target.value)}
                        style={{ maxWidth: 220 }}
                    />
                    <ApproveButton
                        host={host}
                        disabled={approving || rejecting}
                        approving={approving}
                        onApprove={() => onApprove(reason.trim())}
                        reason={reason.trim()}
                    />
                    <RejectButton
                        host={host}
                        disabled={approving}
                        rejecting={rejecting}
                        onReject={() => onReject(reason.trim())}
                        reason={reason.trim()}
                    />
                </div>
            </TableCell>

        </TableRow>
    );
}
