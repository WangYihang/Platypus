import { useMemo } from "react";

import type { ServerColumn } from "@/components/DataTable";
import DataTable from "@/components/DataTable";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import type { Page } from "@/lib/api";
import { invokePluginRPC } from "@/lib/api/agents/plugins";
import { usePagedList } from "@/lib/queries/paged";
import { useTableState } from "@/lib/useTableState";
import { systemOf } from "@/lib/hostSystem";

import type { PluginUIProps } from "../registry";
import { locale, type T, useT } from "@/i18n";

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
const PRIORITIES = ["emergency", "alert", "critical", "error", "warning", "notice", "info", "debug"] as const;

const priorityTone = (p: number): Tone => (p <= 3 ? "danger" : p <= 5 ? "warning" : "neutral");

const priorityLabel = (t: T, p: number) => {
    const name = PRIORITIES[p];
    return name ? t(`system:log.priority.${name}`) : p;
};

const columns = (t: T, os: string): ServerColumn<Entry>[] => [
    {
        id: "since",
        header: t("system:columns.when"),
        phone: "left",
        className: "text-xs text-text-secondary",
        cell: (e) => (e.timestampUs ? new Date(e.timestampUs / 1000).toLocaleString(locale()) : "—"),
        filter: { chip: t("system:log.since"), single: true, text: "2026-01-31 08:00" },
    },
    {
        id: "priority",
        header: t("system:log.priorityColumn"),
        phone: "beside",
        cell: (e) =>
            e.priority === undefined ? (
                "—"
            ) : (
                <Badge tone={priorityTone(e.priority)}>{priorityLabel(t, e.priority)}</Badge>
            ),
        // The host returns those of a priority and all that are worse.
        filter: {
            single: true,
            options: PRIORITIES.map((p, i) => ({ value: String(i), label: t(`system:log.atLeast.${p}`) })),
        },
    },
    {
        id: "unit",
        header: t(systemOf(os).posix ? "system:log.unit" : "system:columns.source"),
        phone: "right",
        className: "font-mono text-xs text-text-secondary",
        cell: (e) => e.unit ?? e.identifier ?? e.comm ?? "—",
        filter: { single: true, mono: true, text: systemOf(os).exampleLogSource },
    },
    {
        id: "message",
        header: t("system:log.message"),
        primary: true,
        className: "min-w-80 whitespace-normal wrap-anywhere",
        cell: (e) => <span className="font-mono text-xs">{e.message}</span>,
    },
];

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
export function SystemLogs({ pluginID, projectID, agentID, hostOS, active, kernel }: PluginUIProps & { kernel?: boolean }) {
    const t = useT();
    // All entries of the kernel are of no unit.
    const shown = useMemo(() => columns(t, hostOS).filter((c) => !kernel || c.id !== "unit"), [t, hostOS, kernel]);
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
            columns={shown}
            page={page}
            rowID={(e) => e.cursor ?? `${e.timestampUs} ${e.message}`}
            search={t("system:log.search")}
            empty={<StateView state="empty" title={t(kernel ? "system:log.noneOfKernel" : "system:log.empty")} />}
        />
    );
}
