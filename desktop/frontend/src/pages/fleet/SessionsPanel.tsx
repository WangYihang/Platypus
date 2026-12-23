import { useMemo } from "react";
import { ShieldCheck } from "lucide-react";

import DataTable, { type FilterLook, type FilterValues, type ServerColumn } from "@/components/DataTable";
import HostLink from "@/components/HostLink";
import Mono from "@/components/Mono";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type SessionRow, listProjectSessions } from "@/lib/api";
import { useHostFilter } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { sortOf, useTableState } from "@/lib/useTableState";
import { type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const FILTERS = ["state", "host_id", "user"] as const;
const NEWEST = { id: "connected_at", desc: true };

// SessionsPanel is every connection an agent of the project has made.
export default function SessionsPanel() {
    const t = useT();
    const project = useCurrentProject();
    const state = useTableState(FILTERS, NEWEST);
    const { q, filters } = state;
    const host = useHostFilter(project.id, filters.host_id);
    const columns = useMemo(() => sessionColumns(t, project.slug, host), [t, project.slug, host]);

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
                search={t("hosts:sessions.search")}
                empty={
                    <StateView
                        state="empty"
                        icon={<ShieldCheck />}
                        title={t("hosts:sessions.none")}
                        description={t("hosts:sessions.noneHint")}
                    />
                }
            />
        </PageBody>
    );
}

const secondary = "text-text-secondary";

const sessionColumns = (t: T, slug: string, host: FilterLook & FilterValues): ServerColumn<SessionRow>[] => [
    {
        id: "host_id",
        header: t("hosts:columns.host"),
        primary: true,
        cell: (s) => <HostLink project={slug} id={s.host_id} name={s.host_name} />,
        filter: host,
    },
    {
        id: "state",
        header: t("common:status.label"),
        phone: "beside",
        cell: (s) =>
            s.disconnected_at ? (
                <Badge tone="neutral">
                    <Trans k="hosts:sessions.closedAt" parts={{ time: <RelativeTime value={s.disconnected_at} /> }} />
                </Badge>
            ) : (
                <Badge tone="success">{t("hosts:sessions.live")}</Badge>
            ),
        filter: {
            single: true,
            options: [
                { value: "live", label: t("hosts:sessions.liveOption") },
                { value: "closed", label: t("hosts:sessions.closedOption") },
            ],
        },
    },
    {
        id: "user",
        header: t("hosts:sessions.user"),
        phone: "left",
        cell: (s) => (s.user === "root" ? <Badge tone="warning">root</Badge> : <Mono>{s.user || "—"}</Mono>),
        filter: { single: true, mono: true, text: t("hosts:sessions.userName") },
    },
    {
        id: "connected_at",
        header: t("hosts:sessions.connected"),
        sort: true,
        phone: "right",
        className: secondary,
        cell: (s) => <RelativeTime value={s.connected_at} />,
    },
    { id: "ingress", header: t("hosts:sessions.ingress"), className: secondary, cell: (s) => <Mono>{s.ingress_addr || "—"}</Mono> },
    {
        id: "remote",
        header: t("hosts:sessions.remote"),
        hidden: true,
        className: secondary,
        cell: (s) => <Mono>{s.remote_addr || "—"}</Mono>,
    },
    { id: "session", header: t("hosts:sessions.id"), className: secondary, cell: (s) => <Mono>{s.id}</Mono> },
];
