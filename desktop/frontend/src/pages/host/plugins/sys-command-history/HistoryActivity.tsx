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

const MAX_DISPLAYED_COMMAND = 4000;

function displayCommand(command: string): string {
    if (command.length <= MAX_DISPLAYED_COMMAND) return command;
    return `${command.slice(0, MAX_DISPLAYED_COMMAND)}…`;
}

const secondary = "text-text-secondary";

const COLUMNS: ServerColumn<HostCommandHistoryEntry>[] = [
    {
        id: "command",
        header: "Command",
        primary: true,
        className: "min-w-80 whitespace-pre-wrap wrap-anywhere",
        cell: (e) => <Mono>{displayCommand(e.command)}</Mono>,
    },
    {
        id: "user",
        header: "User",
        phone: "right",
        className: secondary,
        cell: (e) => <Mono>{e.username || "—"}</Mono>,
        filter: { single: true, mono: true, text: "User name" },
    },
    {
        id: "shell",
        header: "Shell",
        phone: "beside",
        className: secondary,
        cell: (e) => e.shell || "—",
        filter: { single: true, mono: true, text: "bash" },
    },
    {
        id: "time",
        header: "Time",
        phone: "left",
        className: secondary,
        cell: (e) => {
            const at = new Date((e.occurred_at_unix || e.first_seen_at_unix) * 1000).toLocaleString();
            return e.occurred_at_unix ? at : <span title="The file has no time for it">{`Seen ${at}`}</span>;
        },
    },
    {
        id: "source",
        header: "Source",
        className: secondary,
        cell: (e) => (
            <span title={`Entry ${e.entry_index}${e.line_no ? `, line ${e.line_no}` : ""}`}>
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
                        collect={() => refreshHostCommandHistory(projectID, hostID)}
                        done={(res) => {
                            void queryClient.invalidateQueries({ queryKey: qk.hostCommandHistory(projectID, hostID) });
                            const skipped = res.warnings?.length
                                ? `; ${res.warnings.length} not collected, see the status`
                                : "";
                            return `Recorded ${res.recorded} history entries${skipped}`;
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
                columns={COLUMNS}
                page={page}
                total={page.first?.total}
                rowID={(e) => e.id}
                search="Search commands, paths or users"
                empty={
                    <StateView
                        state="empty"
                        icon={<ScrollText />}
                        title="No command history recorded yet"
                        description="History files are scanned automatically when the agent connects. You can also trigger a collection now."
                    />
                }
            />
        </div>
    );
}
