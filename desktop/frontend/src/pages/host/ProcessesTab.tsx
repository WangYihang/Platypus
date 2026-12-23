import { useMemo } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import Ago from "@/components/Ago";
import type { CompleteColumn } from "@/components/DataTable";
import StateView from "@/components/StateView";
import { type HostProcess, type HostProcessList, type ListHostProcessesOpts, listHostProcesses } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { systemOf } from "@/lib/hostSystem";
import { sortOf, useTableState } from "@/lib/useTableState";

import { formatBytes } from "./format";
import type { PluginUIProps } from "./plugins/registry";
import { field, without } from "@/components/tableField";
import LiveTable, { type LiveRows } from "./plugins/shared/LiveTable";
import { MetaStrip, useRefreshInterval } from "./plugins/shared/MetaStrip";
import { type T, t, useT } from "@/i18n";

// Names the choice of how often to refresh, the same for every OS.
const PROCESSES_REFRESH_KEY = "builtin-processes";

// The most processes an agent returns at once.
export const MAX_PROCESSES = 500;

type SortKey = NonNullable<ListHostProcessesOpts["sort"]>;

const percent = (n?: number) => n?.toFixed(1) ?? "—";

const columnsOf = (t: T, posix: boolean): readonly CompleteColumn<HostProcess>[] => [
    field("pid", "PID", { mono: true, phone: "left" }),
    field("user", t("host:processes.user"), { mono: true, filter: true }),
    field("name", t("host:processes.name"), {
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
    { id: "cpu", header: t("host:processes.cpu"), sort: (p) => p.cpu_percent, phone: "beside", cell: (p) => percent(p.cpu_percent) },
    { id: "mem", header: t("host:processes.memory"), sort: (p) => p.mem_percent, cell: (p) => percent(p.mem_percent) },
    { id: "rss", header: posix ? "RSS" : t("host:processes.workingSet"), sort: (p) => p.rss_bytes, phone: "right", cell: (p) => formatBytes(p.rss_bytes) },
    field("num_threads", t("host:processes.threads"), { search: undefined }),
    field("created_at_unix", t("host:processes.started"), {
        search: undefined,
        cell: (p) => (p.created_at_unix ? <Ago at={new Date(p.created_at_unix * 1000)} /> : "—"),
    }),
];

const FILTERS = ["user"] as const;
// What the list starts with: the busiest or, if that is not known, the largest.
const BUSIEST = { id: "cpu", desc: true } as const;
const LARGEST = { id: "rss", desc: true } as const;
const DETAILS = ["user", "cpu", "mem", "num_threads", "created_at_unix"];
const HOST_SORTS: SortKey[] = ["pid", "cpu", "mem", "rss"];
const pid = (p: HostProcess) => String(p.pid);

// ProcessesTab lists the processes the agent sees now; the server keeps
// none, so there is nothing to show of a host that is offline.
export default function ProcessesTab({ projectID, hostID, agentID, hostOS, active }: Omit<PluginUIProps, "pluginID">) {
    const t = useT();
    const { effectiveMs, chooseInterval } = useRefreshInterval(PROCESSES_REFRESH_KEY, agentID, 5000);
    const { posix, processDetails } = systemOf(hostOS);
    const columns = useMemo(() => {
        const all = columnsOf(t, posix);
        return processDetails ? all : without(all, ...DETAILS);
    }, [t, posix, processDetails]);
    const order = processDetails ? BUSIEST : LARGEST;
    const state = useTableState(FILTERS, order);
    const q = state.q.trim().toLowerCase();
    const { id: sortID, desc } = sortOf(state, columns, order);
    const sort = HOST_SORTS.find((s) => s === sortID) ?? order.id;

    const fetchTop = (by: SortKey) => ({
        queryKey: [...qk.hostProcesses(projectID, hostID), by],
        queryFn: () => listHostProcesses(projectID, hostID, { top: MAX_PROCESSES, sort: by }),
        placeholderData: keepPreviousData,
        refetchInterval: active && effectiveMs > 0 && effectiveMs,
    });
    // As a rule that is every process, and which the busiest are only
    // matters where it is not: then the agent has to sort.
    const busiest = useQuery({ ...fetchTop(order.id), enabled: active });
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
        const found = ordered.filter((p) => columns.some((c) => c.search?.(p)?.toLowerCase().includes(q)));
        return { rows: found, of: found.length };
    }, [query.data, q, sort, desc, columns]);

    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <MetaStrip
                dataUpdatedAt={query.dataUpdatedAt}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            />
            <LiveTable<HostProcess>
                id="processes"
                noun="process"
                state={state}
                columns={columns}
                data={data}
                query={query}
                hostSorts={HOST_SORTS}
                rowID={pid}
                search={t("host:processes.search")}
                partNote={() => partNote(query.data!, sort, q !== "")}
                empty={<StateView state="empty" title={t("host:processes.none")} />}
            />
        </div>
    );
}

// partNote says which processes are missing.
function partNote({ processes = [], total_count = 0 }: HostProcessList, sort: SortKey, searching: boolean) {
    const n = processes.length;
    return searching
        ? t("host:processes.partSearched", { n, all: total_count, sort, others: total_count - n })
        : t("host:processes.partShown", { n, all: total_count, sort });
}
