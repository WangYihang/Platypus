import { useMemo } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ScrollText } from "lucide-react";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import {
    type HostCommandHistoryEntry,
    type HostCommandHistoryPage,
    listHostCommandHistory,
    refreshHostCommandHistory,
} from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import CollectNow from "../shared/CollectNow";
import CollectionStatus from "../shared/CollectionStatus";
import { RedactionNotice } from "../shared/InventoryNotice";
import { locale, type T, useT } from "@/i18n";

const MAX_DISPLAYED_COMMAND = 4000;

function displayCommand(command: string): string {
    if (command.length <= MAX_DISPLAYED_COMMAND) return command;
    return `${command.slice(0, MAX_DISPLAYED_COMMAND)}…`;
}

const secondary = "text-text-secondary";

const historyColumns = (t: T): ServerColumn<HostCommandHistoryEntry>[] => [
    {
        id: "command",
        header: t("collected:history.command"),
        primary: true,
        className: "min-w-80 whitespace-pre-wrap wrap-anywhere",
        cell: (e) => <Mono>{displayCommand(e.command)}</Mono>,
    },
    {
        id: "user",
        header: t("collected:facts.user"),
        phone: "right",
        className: secondary,
        cell: (e) => <Mono>{e.username || "—"}</Mono>,
        filter: { single: true, mono: true, text: t("collected:facts.userName") },
    },
    {
        id: "shell",
        header: t("collected:history.shell"),
        phone: "beside",
        className: secondary,
        cell: (e) => e.shell || "—",
        filter: { single: true, mono: true, text: "bash" },
    },
    {
        id: "time",
        header: t("collected:history.time"),
        phone: "left",
        className: secondary,
        cell: (e) => {
            const at = new Date((e.occurred_at_unix || e.first_seen_at_unix) * 1000).toLocaleString(locale());
            return e.occurred_at_unix ? at : <span title={t("collected:history.noTime")}>{t("collected:history.seen", { time: at })}</span>;
        },
    },
    {
        id: "source",
        header: t("collected:history.source"),
        className: secondary,
        cell: (e) => (
            <span title={t(e.line_no ? "collected:history.entryAtLine" : "collected:history.entry", { n: e.entry_index, line: e.line_no ?? "" })}>
                <Mono>{e.source_path}</Mono>
            </span>
        ),
    },
];

const FILTERS = ["user", "shell"] as const;

// HistoryActivity is the shells' command history of the host. The server
// keeps what it saw at every collection, so entries that left the files
// since are still here.
export default function HistoryActivity({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const columns = useMemo(() => historyColumns(t), [t]);
    const queryClient = useQueryClient();
    const state = useTableState(FILTERS);
    const query = { q: state.q.trim(), user: state.filters.user[0], shell: state.filters.shell[0] };
    const page = usePagedList<HostCommandHistoryEntry, HostCommandHistoryPage>(
        qk.hostCommandHistory(projectID, hostID, query),
        (cursor) => listHostCommandHistory(projectID, hostID, query, cursor),
        { enabled: active, keepPrevious: true },
    );
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <Toolbar
                actions={
                    <CollectNow
                        projectID={projectID}
                        hostID={hostID}
                        read="command_history"
                        collect={() => refreshHostCommandHistory(projectID, hostID)}
                        reload={() => void queryClient.invalidateQueries({ queryKey: qk.hostCommandHistory(projectID, hostID) })}
                        said={(res) => {
                            const skipped = res.warnings?.length ?? 0;
                            return t(skipped ? "collected:history.recordedSome" : "collected:history.recorded", { count: res.recorded, skipped });
                        }}
                    />
                }
            >
                <CollectionStatus projectID={projectID} hostID={hostID} kind="command_history" active={active} />
            </Toolbar>
            <RedactionNotice redaction={page.first?.redaction} masked={page.first?.masked_values} />
            <DataTable<HostCommandHistoryEntry>
                mode="server"
                id="history"
                noun="command"
                state={state}
                columns={columns}
                page={page}
                total={page.first?.total}
                rowID={(e) => e.id}
                search={t("collected:history.search")}
                empty={
                    <StateView
                        state="empty"
                        icon={<ScrollText />}
                        title={t("collected:history.none")}
                        description={t("collected:history.noneWhy")}
                    />
                }
            />
        </div>
    );
}
