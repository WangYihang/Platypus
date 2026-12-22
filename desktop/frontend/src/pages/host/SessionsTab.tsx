import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import RemoteAddr from "@/components/RemoteAddr";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import type { SessionRow } from "@/lib/api";
import { useTableState } from "@/lib/useTableState";

import { useHostContext } from "./HostContext";
import { field } from "@/components/tableField";

const secondary = "text-text-secondary";

const COLUMNS: readonly CompleteColumn<SessionRow>[] = [
    {
        id: "remote",
        header: "Remote address",
        primary: true,
        search: (s) => s.remote_addr,
        cell: (s) => (s.remote_addr ? <RemoteAddr addr={s.remote_addr} info={s.remote_info} /> : "—"),
    },
    {
        id: "state",
        header: "Status",
        phone: "beside",
        filter: { values: (s) => [s.disconnected_at ? "Closed" : "Live"] },
        cell: (s) =>
            s.disconnected_at ? (
                <Badge tone="neutral">
                    closed <RelativeTime value={s.disconnected_at} />
                </Badge>
            ) : (
                <Badge tone="success">live</Badge>
            ),
    },
    field("user", "User", {
        filter: true,
        phone: "left",
        cell: (s) => (s.user === "root" ? <Badge tone="warning">root</Badge> : <Mono>{s.user || "—"}</Mono>),
    }),
    field("version", "Agent", {
        mono: true,
        filter: true,
        cell: (s) => <span data-testid="session-version-cell">{s.version || "—"}</span>,
    }),
    {
        id: "connected_at",
        header: "Connected",
        phone: "right",
        className: secondary,
        sort: (s) => s.connected_at,
        cell: (s) => <RelativeTime value={s.connected_at} />,
    },
    field("ingress_addr", "Ingress", { mono: true }),
    field("id", "Session ID", { mono: true }),
];

const FILTERS = ["state", "user", "version"] as const;
const NEWEST = { id: "connected_at", desc: true };

// SessionsTab is every connection the host's agent made, closed ones too.
export default function SessionsTab() {
    const { sessions } = useHostContext();
    const state = useTableState(FILTERS, NEWEST);
    return (
        <DataTable<SessionRow>
            mode="complete"
            id="host-sessions"
            noun="session"
            state={state}
            columns={COLUMNS}
            rows={sessions}
            rowID={(s) => s.id}
            search="Search session, user or address"
            empty={
                <StateView
                    state="empty"
                    title="No sessions"
                    description="No connections recorded for this host yet."
                />
            }
        />
    );
}
