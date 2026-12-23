import type { ServerColumn } from "@/components/DataTable";
import DataTable from "@/components/DataTable";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import type { Page } from "@/lib/api";
import { invokePluginRPC } from "@/lib/api/agents/plugins";
import { usePagedList } from "@/lib/queries/paged";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";

export interface Entry {
    timestampUs?: number;
    unit?: string;
    priority?: number;
    message?: string;
    identifier?: string;
    comm?: string;
    cursor?: string;
}

interface QueryResponse {
    entries?: Entry[];
    error?: string;
    /** The oldest entry's. */
    prevCursor?: string;
}

const LINES = 200;
const PRIORITIES = ["Emergency", "Alert", "Critical", "Error", "Warning", "Notice", "Info", "Debug"];

const priorityTone = (p: number): Tone => (p <= 3 ? "danger" : p <= 5 ? "warning" : "neutral");

const COLUMNS: ServerColumn<Entry>[] = [
    {
        id: "since",
        header: "When",
        phone: "left",
        className: "text-xs text-text-secondary",
        cell: (e) => (e.timestampUs ? new Date(e.timestampUs / 1000).toLocaleString() : "—"),
        filter: { chip: "Since", single: true, text: "2026-01-31 08:00" },
    },
    {
        id: "priority",
        header: "Priority",
        phone: "beside",
        cell: (e) =>
            e.priority === undefined ? (
                "—"
            ) : (
                <Badge tone={priorityTone(e.priority)}>{PRIORITIES[e.priority] ?? e.priority}</Badge>
            ),
        // The host returns those of a priority and all that are worse.
        filter: {
            single: true,
            options: PRIORITIES.map((p, i) => ({ value: String(i), label: i === 0 ? p : `${p} or worse` })),
        },
    },
    {
        id: "unit",
        header: "Unit",
        phone: "right",
        className: "font-mono text-xs text-text-secondary",
        cell: (e) => e.unit ?? e.identifier ?? e.comm ?? "—",
        filter: { single: true, mono: true, text: "ssh.service" },
    },
    {
        id: "message",
        header: "Message",
        primary: true,
        className: "min-w-80 whitespace-normal wrap-anywhere",
        cell: (e) => <span className="font-mono text-xs">{e.message}</span>,
    },
];

// All of them are of no unit.
const KERNEL_COLUMNS = COLUMNS.filter((c) => c.id !== "unit");

const FILTERS = ["since", "priority", "unit"] as const;

/** Asks the host for entries of its log. */
export async function queryLog(
    { projectID, agentID, pluginID }: Pick<PluginUIProps, "projectID" | "agentID" | "pluginID">,
    asked: object,
) {
    const { entries = [], error, prevCursor } = await invokePluginRPC<QueryResponse>(projectID, agentID, pluginID, "query", asked);
    if (error) throw new Error(error);
    return { entries, prevCursor };
}

// SystemLogs is the log of the operating system: the journal on Linux, the
// unified log on macOS, the event log on Windows. The newest entries come
// first and older ones on request. With kernel, only those of the Linux
// kernel, and its warnings and errors until the filter asks for more.
export function SystemLogs({ pluginID, projectID, agentID, active, kernel }: PluginUIProps & { kernel?: boolean }) {
    const state = useTableState(FILTERS);
    const { q, filters } = state;
    const asked = {
        lines: LINES,
        grep: q.trim() || undefined,
        since: filters.since[0],
        priority: filters.priority[0] ?? (kernel ? "4" : undefined),
        unit: filters.unit[0],
        kernel,
    };
    const page = usePagedList<Entry>(
        ["plugin-rpc", projectID, agentID, pluginID, "query", asked],
        async (cursor): Promise<Page<Entry>> => {
            const { entries, prevCursor } = await queryLog({ projectID, agentID, pluginID }, { ...asked, beforeCursor: cursor });
            return {
                items: entries
                    // sys-journald-linux before 1.1.0 returns the others too.
                    .filter((e) => !kernel || e.identifier === "kernel")
                    .toSorted((a, b) => (b.timestampUs ?? 0) - (a.timestampUs ?? 0)),
                next_cursor: entries.length > 0 ? prevCursor : undefined,
            };
        },
        { enabled: active && agentID !== "", keepPrevious: true },
    );
    return (
        <DataTable<Entry>
            mode="server"
            id="system-log"
            noun="entry"
            state={state}
            columns={kernel ? KERNEL_COLUMNS : COLUMNS}
            page={page}
            rowID={(e) => e.cursor ?? `${e.timestampUs} ${e.message}`}
            search="Search messages, as a pattern"
            empty={<StateView state="empty" title={kernel ? "No kernel warnings or errors in the journal" : "The log is empty"} />}
        />
    );
}
