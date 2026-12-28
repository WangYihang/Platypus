import { createContext, useContext, useMemo, useState } from "react";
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
import { useUnsaved } from "@/components/unsaved";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { Host } from "@/lib/api";
import { osName } from "@/lib/os";
import { usePendingHosts } from "@/lib/queries/hosts";
import { useAccess } from "@/lib/useAccess";
import { useTableState } from "@/lib/useTableState";

import { ApproveButton, PendingConflict, RejectButton } from "./fleet/HostConflict";
import { useApprovalMutations } from "./fleet/useApprovalMutations";
import { type T, useT } from "@/i18n";

const columns = (t: T): CompleteColumn<Host>[] => [
    field("hostname", t("enrollment:approvals.hostname"), {
        primary: true,
        cell: (h) => (
            <>
                {h.hostname || "—"}
                <PendingConflict host={h} className="mt-1 font-normal" />
            </>
        ),
    }),
    field("os", t("enrollment:approvals.os"), { phone: "beside", text: osName, cell: (h) => <OsName host={h} /> }),
    field("primary_ip", t("enrollment:approvals.primaryIp"), {
        phone: "left",
        cell: (h) => (h.primary_ip ? <RemoteAddr addr={h.primary_ip} info={h.primary_ip_info} /> : "—"),
    }),
    field("egress_ip", t("enrollment:approvals.egress"), {
        cell: (h) => (h.egress_ip ? <RemoteAddr addr={h.egress_ip} info={h.egress_ip_info} /> : "—"),
    }),
    field("first_seen_at", t("enrollment:approvals.firstSeen"), {
        search: undefined,
        phone: "right",
        cell: (h) => <RelativeTime value={h.first_seen_at} />,
    }),
    field("fingerprint", t("enrollment:approvals.fingerprint"), {
        cell: (h) => (
            <>
                <Mono>{h.fingerprint.slice(0, 16)}…</Mono>
                {h.fingerprint_fallback && (
                    <Badge
                        className="ml-1.5"
                        title={t("enrollment:approvals.fallbackWhy")}
                    >
                        {t("enrollment:approvals.fallback")}
                    </Badge>
                )}
            </>
        ),
    }),
];
const withDecision = (t: T): CompleteColumn<Host>[] => [
    ...columns(t),
    { id: "decision", header: t("enrollment:approvals.decision"), actions: true, phone: "below", cell: (h) => <Decision host={h} /> },
];

const NO_FILTERS = [] as const;
const hostID = (h: Host) => h.id;

const Approvals = createContext<ReturnType<typeof useApprovalMutations> | null>(null);

// ApprovalsPage is the queue of freshly enrolled agents that wait for an
// admin. Every enrollment lands here unless its token approves by itself.
// Rejecting asks first: the host can only try again with a new token.
export default function ApprovalsPage() {
    const t = useT();
    const project = useCurrentProject();
    // Polled fast, so a host that just enrolled appears within seconds.
    const { data: hosts, error, refetch } = usePendingHosts(project.id, 5000);
    const canDecide = useAccess(project.id).can("hosts:manage");
    const state = useTableState(NO_FILTERS);
    const cols = useMemo(() => (canDecide ? withDecision(t) : columns(t)), [t, canDecide]);
    return (
        <Approvals value={useApprovalMutations(project.id)}>
            <DataTable<Host>
                mode="complete"
                id="approvals"
                noun="pending host"
                state={state}
                columns={cols}
                rows={hosts}
                error={error}
                refetch={refetch}
                rowID={hostID}
                search={t("enrollment:approvals.search")}
                toolbar={<span className="text-xs text-text-muted">{t("enrollment:approvals.expire")}</span>}
                empty={
                    <StateView
                        state="empty"
                        icon={<CheckCircle2 />}
                        title={t("enrollment:approvals.none")}
                        description={t("enrollment:approvals.noneWhy")}
                    />
                }
            />
        </Approvals>
    );
}

function Decision({ host }: { host: Host }) {
    const t = useT();
    const [text, setText] = useState("");
    const reason = text.trim();
    useUnsaved(reason !== "");
    const { approveMu, rejectMu } = useContext(Approvals)!;
    return (
        <div className="flex items-center justify-end gap-2 max-md:justify-start">
            <Input
                aria-label={t("enrollment:approvals.reasonFor", { host: host.hostname ?? "" })}
                placeholder={t("enrollment:approvals.reason")}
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
