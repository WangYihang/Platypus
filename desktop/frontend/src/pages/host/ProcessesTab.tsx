import { useMemo } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import type { CompleteColumn } from "@/components/DataTable";
import StateView from "@/components/StateView";
import { type HostProcess, type HostProcessList, type ListHostProcessesOpts, listHostProcesses } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import { sortOf, useTableState } from "@/lib/useTableState";

import { formatBytes } from "./format";
import type { PluginUIProps } from "./plugins/registry";
import { field } from "@/components/tableField";
import LiveTable, { type LiveRows } from "./plugins/shared/LiveTable";
import { MetaStrip, useRefreshInterval } from "./plugins/shared/MetaStrip";

// Names the choice of how often to refresh, the same for every OS.
const PROCESSES_REFRESH_KEY = "builtin-processes";

// The most processes an agent returns at once.
export const MAX_PROCESSES = 500;

type SortKey = NonNullable<ListHostProcessesOpts["sort"]>;

const percent = (n?: number) => n?.toFixed(1) ?? "—";

const COLUMNS: readonly CompleteColumn<HostProcess>[] = [
    field("pid", "PID", { mono: true, phone: "left" }),
    field("user", "User", { mono: true, filter: true }),
    field("name", "Name", {
        primary: true,
        cell: (p) => (
            <div className="grid max-w-120 font-mono text-xs" title={p.cmdline || p.name}>
                {p.name || "—"}
                {p.cmdline && p.cmdline !== p.name && (
                    <span className="truncate text-text-secondary">{p.cmdline}</span>
                )}
            </div>
        ),
        text: (p) => [p.name, p.cmdline].filter(Boolean).join(" "),
    }),
    // The ids are how the agent calls its orders.
    { id: "cpu", header: "CPU %", sort: (p) => p.cpu_percent, phone: "beside", cell: (p) => percent(p.cpu_percent) },
    { id: "mem", header: "Memory %", sort: (p) => p.mem_percent, cell: (p) => percent(p.mem_percent) },
    { id: "rss", header: "RSS", sort: (p) => p.rss_bytes, phone: "right", cell: (p) => formatBytes(p.rss_bytes) },
    field("num_threads", "Threads", { search: undefined }),
    field("created_at_unix", "Started", {
        search: undefined,
        cell: (p) => (p.created_at_unix ? fromNow(new Date(p.created_at_unix * 1000)) : "—"),
    }),
];

const FILTERS = ["user"] as const;
const BUSIEST = { id: "cpu", desc: true };
const HOST_SORTS: SortKey[] = ["pid", "cpu", "mem", "rss"];
const pid = (p: HostProcess) => String(p.pid);

// ProcessesTab lists the processes the agent sees now; the server keeps
// none, so there is nothing to show of a host that is offline.
export default function ProcessesTab({ projectID, hostID, agentID, active }: Omit<PluginUIProps, "hostOS" | "pluginID">) {
    const { effectiveMs, chooseInterval } = useRefreshInterval(PROCESSES_REFRESH_KEY, agentID, 5000);
    const state = useTableState(FILTERS, BUSIEST);
    const q = state.q.trim().toLowerCase();
    const { id: sortID, desc } = sortOf(state, COLUMNS, BUSIEST);
    const sort = HOST_SORTS.find((s) => s === sortID) ?? "cpu";

    const fetchTop = (by: SortKey) => ({
        queryKey: [...qk.hostProcesses(projectID, hostID), by],
        queryFn: () => listHostProcesses(projectID, hostID, { top: MAX_PROCESSES, sort: by }),
        placeholderData: keepPreviousData,
        refetchInterval: active && effectiveMs > 0 && effectiveMs,
    });
    // As a rule that is every process, and which the busiest are only
    // matters where it is not: then the agent has to sort.
    const busiest = useQuery({ ...fetchTop("cpu"), enabled: active });
    const partial = (busiest.data?.total_count ?? 0) > MAX_PROCESSES;
    const sorted = useQuery({ ...fetchTop(sort), enabled: active && partial });
    const query = partial && sorted.data ? sorted : busiest;
    const data = useMemo((): LiveRows<HostProcess> | undefined => {
        if (!query.data) return undefined;
        const rows = query.data.processes ?? [];
        const total = query.data.total_count ?? rows.length;
        if (total <= rows.length) return { rows };
        // The agent has one direction for each order.
        const ordered = desc === (sort !== "pid") ? rows : rows.toReversed();
        if (!q) return { rows: ordered, of: total };
        const found = ordered.filter((p) => COLUMNS.some((c) => c.search?.(p)?.toLowerCase().includes(q)));
        return { rows: found, of: found.length };
    }, [query.data, q, sort, desc]);

    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <MetaStrip
                dataUpdatedAt={query.dataUpdatedAt}
                isFetching={query.isFetching}
                onRefresh={() => void query.refetch()}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            />
            <LiveTable<HostProcess>
                id="processes"
                noun="process"
                state={state}
                columns={COLUMNS}
                data={data}
                query={query}
                hostSorts={HOST_SORTS}
                rowID={pid}
                search="Search PID, name, user or command"
                partNote={() => partNote(query.data!, sort, q !== "")}
                empty={<StateView state="empty" title="No processes" />}
            />
        </div>
    );
}

// partNote says which processes are missing.
function partNote({ processes = [], total_count = 0 }: HostProcessList, sort: SortKey, searching: boolean) {
    const got = processes.length;
    const first = `the first ${got} of ${total_count} processes, as the agent sorts them by ${sort}`;
    return searching
        ? `Searched ${first}. It returns no more, so a process among the other ${total_count - got} is not found here.`
        : `Showing ${first}. It returns no more, so sort by what you look for.`;
}
