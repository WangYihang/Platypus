import { createContext, useContext, useState } from "react";
import { CheckCircle2 } from "lucide-react";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { field } from "@/components/tableField";
import Mono from "@/components/Mono";
import OsName from "@/components/OsName";
import RelativeTime from "@/components/RelativeTime";
import RemoteAddr from "@/components/RemoteAddr";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { Host } from "@/lib/api";
import { osName } from "@/lib/os";
import { usePendingHosts } from "@/lib/queries/hosts";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";
import { useTableState } from "@/lib/useTableState";

import { ApproveButton, PendingConflict, RejectButton } from "./fleet/HostConflict";
import { useApprovalMutations } from "./fleet/useApprovalMutations";

const COLUMNS: readonly CompleteColumn<Host>[] = [
    field("hostname", "Hostname", {
        primary: true,
        cell: (h) => (
            <>
                {h.hostname || "—"}
                <PendingConflict host={h} className="mt-1 font-normal" />
            </>
        ),
    }),
    field("os", "OS", { phone: "beside", text: osName, cell: (h) => <OsName host={h} /> }),
    field("primary_ip", "Primary IP", {
        phone: "left",
        cell: (h) => (h.primary_ip ? <RemoteAddr addr={h.primary_ip} info={h.primary_ip_info} /> : "—"),
    }),
    field("egress_ip", "Egress", {
        cell: (h) => (h.egress_ip ? <RemoteAddr addr={h.egress_ip} info={h.egress_ip_info} /> : "—"),
    }),
    field("first_seen_at", "First seen", {
        search: undefined,
        phone: "right",
        cell: (h) => <RelativeTime value={h.first_seen_at} />,
    }),
    field("fingerprint", "Fingerprint", {
        cell: (h) => (
            <>
                <Mono>{h.fingerprint.slice(0, 16)}…</Mono>
                {h.fingerprint_fallback && (
                    <Badge
                        className="ml-1.5"
                        title="Agent didn't report a stable platform machine_id; identity is hostname + sorted MACs"
                    >
                        fallback
                    </Badge>
                )}
            </>
        ),
    }),
];
const WITH_DECISION: readonly CompleteColumn<Host>[] = [
    ...COLUMNS,
    { id: "decision", header: "Decision", actions: true, phone: "below", cell: (h) => <Decision host={h} /> },
];

const NO_FILTERS = [] as const;
const hostID = (h: Host) => h.id;

const Approvals = createContext<ReturnType<typeof useApprovalMutations> | null>(null);

// ApprovalsPage is the queue of freshly enrolled agents that wait for an
// admin. Every enrollment lands here unless its token approves by itself.
// Rejecting asks first: the host can only try again with a new token.
export default function ApprovalsPage() {
    const project = useCurrentProject();
    // Polled fast, so a host that just enrolled appears within seconds.
    const { data: hosts, error, isFetching, refetch } = usePendingHosts(project.id, 5000);
    const canDecide = hasRole(useProjectRole(project.id), "admin");
    const state = useTableState(NO_FILTERS);
    return (
        <Approvals value={useApprovalMutations(project.id)}>
            <DataTable<Host>
                mode="complete"
                id="approvals"
                noun="pending host"
                state={state}
                columns={canDecide ? WITH_DECISION : COLUMNS}
                rows={hosts}
                error={error}
                refetch={refetch}
                refreshing={isFetching}
                refreshable
                rowID={hostID}
                search="Search hostname, address or fingerprint"
                toolbar={<span className="text-xs text-text-muted">Expire after 24 hours</span>}
                empty={
                    <StateView
                        state="empty"
                        icon={<CheckCircle2 />}
                        title="No pending hosts"
                        description="Fresh enrollments land here. New agents that try to open a link before approval are turned away with HTTP 425; they retry on a backoff and connect automatically once you Approve."
                    />
                }
            />
        </Approvals>
    );
}

function Decision({ host }: { host: Host }) {
    const [text, setText] = useState("");
    const reason = text.trim();
    const { approveMu, rejectMu } = useContext(Approvals)!;
    return (
        <div className="flex items-center justify-end gap-2 max-md:justify-start">
            <Input
                aria-label={`Reason for ${host.hostname}`}
                placeholder="Reason (optional)"
                value={text}
                onChange={(e) => setText(e.target.value)}
                className="h-8 w-44"
            />
            <ApproveButton
                host={host}
                disabled={approveMu.isPending || rejectMu.isPending}
                approving={approveMu.isPending}
                onApprove={() => approveMu.mutate({ hid: host.id, reason })}
                reason={reason}
            />
            <RejectButton
                host={host}
                disabled={approveMu.isPending}
                rejecting={rejectMu.isPending}
                onReject={() => rejectMu.mutateAsync({ hid: host.id, reason })}
                reason={reason}
            />
        </div>
    );
}
