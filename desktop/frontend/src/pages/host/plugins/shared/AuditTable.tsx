import DataTable, { type DataTableProps } from "@/components/DataTable";
import type { AuditFilter, AuditPage, HostAudit } from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";

import type { PluginUIProps } from "../registry";

type Props<T extends object> = Pick<PluginUIProps, "projectID" | "hostID" | "active"> &
    Omit<Extract<DataTableProps<T>, { mode: "server" }>, "mode" | "page" | "total" | "totalUnfiltered"> & {
        audit: Pick<HostAudit, "items_total">;
        /** The key of the audit's head: collecting reloads the table too. */
        queryKey: readonly unknown[];
        list: (pid: string, hid: string, filter: AuditFilter, cursor?: string) => Promise<AuditPage<T>>;
        /** What the filters of the state ask for; its search is added. */
        filter: AuditFilter;
    };

// AuditTable lists the items of a stored inventory, a page at a time.
export default function AuditTable<T extends object>({
    projectID,
    hostID,
    active,
    audit,
    queryKey,
    list,
    filter: filters,
    ...table
}: Props<T>) {
    const filter = { q: table.state.q.trim(), ...filters };
    const page = usePagedList<T, AuditPage<T>>(
        [...queryKey, "items", filter],
        (cursor) => list(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    return <DataTable<T> {...table} mode="server" page={page} total={page.first?.total} totalUnfiltered={audit.items_total} />;
}
