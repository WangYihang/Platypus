import type { ReactNode } from "react";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import type { AuditFilter, AuditPage, HostAudit } from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import type { TableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import { flagQuery } from "./flags";

// showIn filters the table of id and scrolls to it.
export const showIn = (id: string, filter: () => void) => {
    filter();
    document.getElementById(id)?.scrollIntoView({ block: "start" });
};

// AuditTable is a section with the items of one type of a stored audit.
export default function AuditTable<R extends object>({
    projectID,
    hostID,
    active,
    audit,
    api,
    queryKey,
    type,
    id,
    title,
    aside,
    state,
    flags = [],
    ...table
}: Pick<PluginUIProps, "projectID" | "hostID" | "active"> & {
    audit: HostAudit;
    api: { list: (pid: string, hid: string, filter: AuditFilter, cursor?: string) => Promise<AuditPage<object>> };
    /** That of the audit's head. */
    queryKey: readonly unknown[];
    type: string;
    id: string;
    title: string;
    aside: string;
    state: TableState;
    flags?: readonly string[];
    noun: string;
    columns: ServerColumn<R>[];
    rowID: (row: R) => string;
    search: string;
    detail?: (row: R) => ReactNode;
}) {
    const filter = { q: state.q.trim(), type: [type], ...flagQuery(flags) };
    const page = usePagedList<R, AuditPage<R>>(
        // Below the head's key, so collecting reloads all of it.
        [...queryKey, type, filter],
        // The server returns items of this type only.
        (cursor) => api.list(projectID, hostID, filter, cursor) as Promise<AuditPage<R>>,
        { enabled: active, keepPrevious: true },
    );
    return (
        <div id={id}>
            <Section title={title} aside={aside}>
                <DataTable<R>
                    mode="server"
                    id={id}
                    state={state}
                    page={page}
                    total={page.first?.total}
                    totalUnfiltered={audit.types[type] ?? 0}
                    empty={<StateView state="empty" title={`No ${title.toLowerCase()} found`} />}
                    {...table}
                />
            </Section>
        </div>
    );
}
