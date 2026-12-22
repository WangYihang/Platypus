import { useMemo } from "react";
import { ShieldCheck } from "lucide-react";
import { Link } from "react-router-dom";

import DataTable, { type FilterLook, type FilterValues, type ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { hostHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type SessionRow, listProjectSessions } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { useHostFilter } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { sortOf, useTableState } from "@/lib/useTableState";

const FILTERS = ["state", "host_id", "user"] as const;
const NEWEST = { id: "connected_at", desc: true };

// SessionsPanel is every connection an agent of the project has made.
export default function SessionsPanel() {
    const project = useCurrentProject();
    const state = useTableState(FILTERS, NEWEST);
    const { q, filters } = state;
    const host = useHostFilter(project.id, filters.host_id);
    const columns = useMemo(() => sessionColumns(project.slug, host), [project.slug, host]);

    const sort = sortOf(state, columns, NEWEST);
    const query = {
        q: q.trim(),
        live: filters.state[0] ? filters.state[0] === "live" : undefined,
        host_id: filters.host_id[0],
        user: filters.user[0],
        sort: sort.id,
        desc: sort.desc,
    };
    const page = usePagedList(
        qk.projectSessions(project.id, query),
        (cursor) => listProjectSessions(project.id, { ...query, cursor }),
        { keepPrevious: true },
    );

    return (
        <PageBody>
            <DataTable<SessionRow>
                key={project.id}
                mode="server"
                id="sessions"
                noun="session"
                state={state}
                columns={columns}
                page={page}
                rowID={(s) => s.id}
                search="Search session, host, user"
                refreshable
                empty={
                    <StateView
                        state="empty"
                        icon={<ShieldCheck />}
                        title="No sessions yet"
                        description="Sessions appear here when an enrolled agent opens a connection."
                    />
                }
            />
        </PageBody>
    );
}

const secondary = "text-text-secondary";

const sessionColumns = (slug: string, host: FilterLook & FilterValues): ServerColumn<SessionRow>[] => [
    {
        id: "host_id",
        header: "Host",
        primary: true,
        cell: (s) => (
            <Link to={hostHref(slug, s.host_id)} className="font-medium text-text-primary hover:underline">
                {hostName({ hostname: s.host_name, id: s.host_id })}
            </Link>
        ),
        filter: host,
    },
    {
        id: "state",
        header: "Status",
        phone: "beside",
        cell: (s) =>
            s.disconnected_at ? (
                <Badge tone="neutral">
                    closed <RelativeTime value={s.disconnected_at} />
                </Badge>
            ) : (
                <Badge tone="success">live</Badge>
            ),
        filter: { single: true, options: [{ value: "live", label: "Live" }, { value: "closed", label: "Closed" }] },
    },
    {
        id: "user",
        header: "User",
        phone: "left",
        cell: (s) => (s.user === "root" ? <Badge tone="warning">root</Badge> : <Mono>{s.user || "—"}</Mono>),
        filter: { single: true, mono: true, text: "User name" },
    },
    {
        id: "connected_at",
        header: "Connected",
        sort: true,
        phone: "right",
        className: secondary,
        cell: (s) => <RelativeTime value={s.connected_at} />,
    },
    { id: "ingress", header: "Ingress", className: secondary, cell: (s) => <Mono>{s.ingress_addr || "—"}</Mono> },
    {
        id: "remote",
        header: "Remote address",
        hidden: true,
        className: secondary,
        cell: (s) => <Mono>{s.remote_addr || "—"}</Mono>,
    },
    { id: "session", header: "Session ID", className: secondary, cell: (s) => <Mono>{s.id}</Mono> },
];
