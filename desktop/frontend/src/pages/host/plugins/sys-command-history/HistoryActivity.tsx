// Command history tab — shows the entries recorded by
// sys-command-history-linux: shell / REPL history files discovered under
// /root and /home/*, parsed with zsh extended timestamps, bash
// timestamp lines and fish entries.
//
// The server accumulates entries across connects (deduped by host +
// source path + entry index + command), so this view shows everything
// observed so far, not just the latest file contents.

import { useDeferredValue, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ScrollText } from "lucide-react";
import { toast } from "sonner";

import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";

import Card from "../../../../components/Card";
import EmptyState from "../../../../components/EmptyState";
import Mono from "../../../../components/Mono";
import RefreshButton from "../../../../components/RefreshButton";
import { font, palette, radius, space } from "../../../../layout/theme";
import {
    HostCommandHistoryEntry,
    listHostCommandHistory,
    refreshHostCommandHistory,
} from "../../../../lib/api";
import { deniedPermission } from "../../../../lib/deniedPermission";
import { humanizeError } from "../../../../lib/humanizeError";
import { qk } from "../../../../lib/queryKeys";

import type { PluginUIProps } from "../registry";
import { useHostContext } from "../../HostContext";
import CollectionStatus from "../shared/CollectionStatus";
import { InventoryAccessDenied, RedactionNotice } from "../shared/InventoryNotice";

const HISTORY_PAGE_LIMIT = 1000;
const MAX_DISPLAYED_COMMAND = 4000;

function formatEntryTime(entry: HostCommandHistoryEntry): string {
    const ts = entry.occurred_at_unix || entry.first_seen_at_unix;
    if (!ts) return "—";
    return new Date(ts * 1000).toLocaleString();
}

function displayCommand(command: string): string {
    if (command.length <= MAX_DISPLAYED_COMMAND) return command;
    return `${command.slice(0, MAX_DISPLAYED_COMMAND)}…`;
}

function HistoryTable({
    entries,
}: {
    entries: HostCommandHistoryEntry[];
}) {
    return (
        <Card padding={0} style={{ maxHeight: 640, overflow: "auto" }} data-testid="history-table">
            <Table>
                <TableHeader>
                    <TableRow>
                        <TableHead className="w-[170px]">time</TableHead>
                        <TableHead className="w-[110px]">user</TableHead>
                        <TableHead className="w-[90px]">shell</TableHead>
                        <TableHead>command</TableHead>
                        <TableHead className="w-[220px]">source</TableHead>
                    </TableRow>
                </TableHeader>
                <TableBody>
                    {entries.map((e) => (
                        <TableRow key={e.id}>
                            <TableCell style={{ fontSize: font.size.xs }}>
                                {formatEntryTime(e)}
                                {!e.occurred_at_unix && (
                                    <div style={{ color: palette.textMuted }}>
                                        (no file timestamp)
                                    </div>
                                )}
                            </TableCell>
                            <TableCell>
                                <Mono>{e.username || "—"}</Mono>
                            </TableCell>
                            <TableCell>{e.shell || "—"}</TableCell>
                            <TableCell
                                style={{
                                    whiteSpace: "pre-wrap",
                                    wordBreak: "break-all",
                                    fontSize: font.size.xs,
                                }}
                            >
                                <Mono>{displayCommand(e.command)}</Mono>
                            </TableCell>
                            <TableCell style={{ fontSize: font.size.xs }}>
                                <Mono>{e.source_path}</Mono>
                                {e.entry_index >= 0 && (
                                    <div style={{ color: palette.textMuted }}>
                                        entry #{e.entry_index}
                                        {e.line_no ? ` · line ${e.line_no}` : ""}
                                    </div>
                                )}
                            </TableCell>
                        </TableRow>
                    ))}
                </TableBody>
            </Table>
        </Card>
    );
}

export default function HistoryActivity({ projectID, active }: PluginUIProps) {
    const { hostID } = useHostContext();
    const queryClient = useQueryClient();
    const [search, setSearch] = useState("");
    const query = useDeferredValue(search.trim());
    const opts = useMemo(
        () => ({ q: query || undefined, limit: HISTORY_PAGE_LIMIT }),
        [query],
    );

    const historyQuery = useQuery({
        queryKey: qk.hostCommandHistory(projectID, hostID, opts),
        queryFn: () => listHostCommandHistory(projectID, hostID, opts),
        enabled: active,
        refetchOnWindowFocus: false,
    });
    const refresh = useMutation({
        mutationFn: () => refreshHostCommandHistory(projectID, hostID),
        onSuccess: (res) => {
            void queryClient.invalidateQueries({
                queryKey: ["hostCommandHistory", projectID, hostID],
            });
            const skipped = res.warnings?.length
                ? `; ${res.warnings.length} not collected, see the status`
                : "";
            toast.success(`Recorded ${res.recorded} history entries${skipped}`);
        },
        onError: (e) => toast.error(humanizeError(e)),
        onSettled: () =>
            void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(projectID, hostID) }),
    });

    if (historyQuery.isLoading) {
        return (
            <div style={{ color: palette.textSecondary, fontSize: font.size.sm }}>
                Loading command history…
            </div>
        );
    }
    const denied = deniedPermission(historyQuery.error);
    if (denied) {
        return <InventoryAccessDenied what="command history" permission={denied} />;
    }
    if (historyQuery.error) {
        return (
            <div style={{ color: palette.danger, fontSize: font.size.sm }}>
                {humanizeError(historyQuery.error)}
            </div>
        );
    }

    const page = historyQuery.data;
    const entries = page?.entries ?? [];
    const total = page?.total ?? 0;

    return (
        <div
            style={{
                display: "flex",
                flexDirection: "column",
                gap: space[3],
                maxWidth: 1200,
            }}
        >
            <div
                style={{
                    display: "flex",
                    flexWrap: "wrap",
                    alignItems: "center",
                    gap: space[2],
                }}
            >
                <input
                    type="search"
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder="Search commands, paths or users…"
                    aria-label="Search command history"
                    style={{
                        flex: "1 1 260px",
                        minWidth: 220,
                        padding: "6px 10px",
                        background: palette.surface,
                        color: palette.textPrimary,
                        border: `1px solid ${palette.border}`,
                        borderRadius: radius.md,
                        fontSize: font.size.sm,
                    }}
                />
                <span data-testid="history-total" style={{ color: palette.textSecondary, fontSize: font.size.xs }}>
                    {total} recorded
                    {entries.length < total
                        ? ` · showing ${entries.length}`
                        : ""}
                </span>
                <RefreshButton
                    loading={refresh.isPending || historyQuery.isFetching}
                    onClick={() => refresh.mutate()}
                    label="Collect now"
                />
            </div>

            <CollectionStatus
                projectID={projectID}
                hostID={hostID}
                kind="command_history"
                active={active}
            />
            <RedactionNotice redaction={page?.redaction} masked={page?.masked_values} />

            {entries.length === 0 ? (
                <EmptyState
                    icon={<ScrollText />}
                    title={
                        query
                            ? "No matching history entries"
                            : "No command history recorded yet"
                    }
                    description={
                        query
                            ? "Try a broader search."
                            : "History files are scanned automatically when the agent connects. You can also trigger a collection now."
                    }
                />
            ) : (
                <HistoryTable entries={entries} />
            )}
        </div>
    );
}
