import { useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import Card from "../../components/Card";
import Mono from "../../components/Mono";
import { font, space } from "../../layout/theme";
import {
    HistoryMatch,
    HistorySearchOpts,
    Host,
    historySearchParams,
    searchProjectCommandHistory,
} from "../../lib/api";
import { RedactionNotice } from "../host/plugins/shared/InventoryNotice";

import {
    ExportButtons,
    FilterRow,
    HostGroupHeader,
    HostSelect,
    Note,
    groupByHost,
} from "./shared";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import StateView from "@/components/StateView";

export const HISTORY_SEARCH_LIMIT = 200;
const MAX_DISPLAYED_COMMAND = 2000;

/** Parses a yyyy-mm-dd date input to unix seconds (start or end of day, UTC). */
export function dayToUnix(day: string, endOfDay: boolean): number | undefined {
    if (!day) return undefined;
    const ms = Date.parse(`${day}T${endOfDay ? "23:59:59" : "00:00:00"}Z`);
    return Number.isNaN(ms) ? undefined : Math.floor(ms / 1000);
}

function entryTime(e: HistoryMatch): string {
    const ts = e.occurred_at_unix || e.first_seen_at_unix;
    return ts ? new Date(ts * 1000).toLocaleString() : "—";
}

interface Draft {
    q: string;
    user: string;
    shell: string;
    since: string;
    until: string;
    host: string;
}

const EMPTY: Draft = { q: "", user: "", shell: "", since: "", until: "", host: "" };

function toOpts(d: Draft): HistorySearchOpts {
    return {
        q: d.q,
        user: d.user.trim(),
        shell: d.shell.trim(),
        since: dayToUnix(d.since, false),
        until: dayToUnix(d.until, true),
        hosts: d.host ? [d.host] : [],
        limit: HISTORY_SEARCH_LIMIT,
    };
}

function HistoryFilters({ hosts, onApply }: { hosts: Host[]; onApply: (o: HistorySearchOpts) => void }) {
    const [d, setD] = useState<Draft>(EMPTY);
    const field = (key: keyof Draft, label: string, width: number, type = "text") => (
        <Input
            aria-label={label}
            placeholder={label}
            type={type}
            value={d[key]}
            onChange={(e) => setD((p) => ({ ...p, [key]: e.target.value }))}
            style={{ maxWidth: width }}
        />
    );
    return (
        <FilterRow onSubmit={() => onApply(toOpts(d))}>
            {field("q", "Command contains", 240)}
            {field("user", "User", 110)}
            {field("shell", "Shell", 90)}
            {field("since", "Since", 150, "date")}
            {field("until", "Until", 150, "date")}
            <HostSelect hosts={hosts} value={d.host} onChange={(v) => setD((p) => ({ ...p, host: v }))} />
        </FilterRow>
    );
}

function HistoryResults({ entries, projectSlug }: { entries: HistoryMatch[]; projectSlug: string }) {
    return (
        <>
            {groupByHost(entries).map((g) => (
                <div key={g.hostID}>
                    <HostGroupHeader projectSlug={projectSlug} group={g} tab="history" />
                    <Card flush>
                        <Table>
                            <TableHeader>
                                <TableRow>
                                    <TableHead className="w-[170px]">time</TableHead>
                                    <TableHead className="w-[110px]">user</TableHead>
                                    <TableHead>command</TableHead>
                                    <TableHead className="w-[220px]">source</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {g.rows.map((e) => (
                                    <TableRow key={e.id}>
                                        <TableCell style={{ fontSize: font.size.xs }}>{entryTime(e)}</TableCell>
                                        <TableCell style={{ fontSize: font.size.xs }}>{e.username}</TableCell>
                                        <TableCell style={{ wordBreak: "break-all" }}>
                                            <Mono>
                                                {e.command.length > MAX_DISPLAYED_COMMAND
                                                    ? `${e.command.slice(0, MAX_DISPLAYED_COMMAND)}…`
                                                    : e.command}
                                            </Mono>
                                        </TableCell>
                                        <TableCell style={{ fontSize: font.size.xs }}>{e.source_path}</TableCell>
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    </Card>
                </div>
            ))}
        </>
    );
}

function Pager({
    offset,
    total,
    count,
    onOffset,
}: {
    offset: number;
    total: number;
    count: number;
    onOffset: (o: number) => void;
}) {
    if (total <= HISTORY_SEARCH_LIMIT && offset === 0) return null;
    return (
        <div style={{ display: "flex", gap: space[2], alignItems: "center", fontSize: font.size.xs }}>
            <Button size="sm" variant="outline" disabled={offset === 0} onClick={() => onOffset(Math.max(0, offset - HISTORY_SEARCH_LIMIT))}>
                Previous
            </Button>
            <span>
                {offset + 1}–{offset + count} of {total}
            </span>
            <Button size="sm" variant="outline" disabled={offset + HISTORY_SEARCH_LIMIT >= total} onClick={() => onOffset(offset + HISTORY_SEARCH_LIMIT)}>
                Next
            </Button>
        </div>
    );
}

function summary(total: number, withheld?: number): string {
    const base = `${total} matching entr${total === 1 ? "y" : "ies"}.`;
    return withheld ? `${base} ${withheld} on this page hidden: they matched only inside masked text.` : base;
}

export default function HistorySearchPanel({
    projectID,
    projectSlug,
    hosts,
}: {
    projectID: string;
    projectSlug: string;
    hosts: Host[];
}) {
    const [applied, setApplied] = useState<HistorySearchOpts | null>(null);
    const q = useQuery({
        queryKey: ["inventoryHistorySearch", projectID, applied],
        queryFn: () => searchProjectCommandHistory(projectID, applied ?? {}),
        enabled: applied != null,
        placeholderData: keepPreviousData,
        retry: false,
    });
    const res = q.data;
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <div style={{ display: "flex", gap: space[3], justifyContent: "space-between", flexWrap: "wrap" }}>
                <HistoryFilters hosts={hosts} onApply={(o) => setApplied({ ...o, offset: 0 })} />
                <ExportButtons
                    projectID={projectID}
                    projectSlug={projectSlug}
                    kind="command-history"
                    params={applied ? historySearchParams(applied) : null}
                />
            </div>
            {q.isFetching && !res && <StateView state="loading" what="matches" />}
            {q.error != null && <StateView state="error" what="command history" error={q.error} onRetry={q.refetch} />}
            {res && <RedactionNotice redaction={res.redaction} />}
            {res && <Note>{summary(res.total, res.withheld)}</Note>}
            {res && res.entries.length === 0 && <StateView state="empty" title="No matching commands" />}
            {res && res.entries.length > 0 && <HistoryResults entries={res.entries} projectSlug={projectSlug} />}
            {res && applied && (
                <Pager
                    offset={applied.offset ?? 0}
                    total={res.total}
                    count={res.entries.length}
                    onOffset={(offset) => setApplied({ ...applied, offset })}
                />
            )}
        </div>
    );
}
