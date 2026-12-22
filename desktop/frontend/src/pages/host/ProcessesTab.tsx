import { useMemo, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import Mono from "../../components/Mono";
import { font, palette, space } from "../../layout/theme";
import {
    HostProcess,
    ListHostProcessesOpts,
    listHostProcesses,
} from "../../lib/api";
import { qk } from "../../lib/queryKeys";
import { fromNow } from "../../lib/time";
import {
    MetaStrip,
    useRefreshInterval,
} from "./plugins/shared/MetaStrip";

import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

interface Props {
    projectID: string;
    hostID: string;
    // `agentID` keys the per-host operator preference for the
    // refresh-interval picker (persisted via useRefreshInterval).
    agentID: string;
    // `active` is true while the Processes tab is the visible one —
    // gates the 5s polling timer so we don't keep an offscreen tab
    // hammering the agent.
    active: boolean;
}

// Stable persistence key for the operator's refresh-interval choice.
// Independent of host OS so the preference survives a Linux→Darwin
// host switch.
const PROCESSES_REFRESH_KEY = "builtin-processes";

// The most processes an agent returns at once. A search asks for all of
// them, whatever the "top" choice, so it covers the whole host unless
// it runs more than this; the tab says so when it does.
export const MAX_PROCESSES = 500;

type SortKey = NonNullable<ListHostProcessesOpts["sort"]>;

// ProcessesTab renders a live, sortable process list from the agent.
// The server proxies a ProcessList RPC each time we refresh; nothing
// is cached DB-side, so an offline agent surfaces as an inline error
// rather than a stale list. Auto-refresh runs every 5 seconds while
// the tab is active.
export default function ProcessesTab({
    projectID,
    hostID,
    agentID,
    active,
}: Props) {
    const [sort, setSort] = useState<SortKey>("cpu");
    const [top, setTop] = useState<number>(100);
    const [search, setSearch] = useState("");

    // Operator-tunable refresh cadence (default 5s, persisted per
    // host). MetaStrip below renders the picker that mutates this.
    const { effectiveMs, chooseInterval } = useRefreshInterval(
        PROCESSES_REFRESH_KEY,
        agentID,
        5000,
    );

    const needle = search.trim().toLowerCase();
    const fetched = needle ? MAX_PROCESSES : top;

    // react-query handles the abort-on-unmount, dedup, and retry
    // wiring we used to spell out by hand. `enabled: active` pauses
    // the query while the Processes tab is dormant. The polling
    // cadence is now operator-tunable (`effectiveMs`); active=false
    // or "Off" both park the timer.
    const query = useQuery({
        queryKey: [...qk.hostProcesses(projectID, hostID), { top: fetched, sort }] as const,
        queryFn: () => listHostProcesses(projectID, hostID, { top: fetched, sort }),
        placeholderData: keepPreviousData,
        enabled: active,
        refetchInterval:
            active && effectiveMs > 0 ? effectiveMs : false,
        refetchIntervalInBackground: false,
    });
    const { data, isFetching: loading, error, refetch } = query;

    // useMemo so the identity is stable across renders: this feeds
    // effect and memo dependency arrays below, and `?? []` alone
    // hands them a fresh array every time, which defeats the
    // memoisation entirely and re-runs the effects on every render.
    const procs = useMemo(() => data?.processes ?? [], [data?.processes]);
    const filtered = useMemo(() => {
        if (!needle) return procs;
        return procs.filter((p) => {
            return (
                p.name?.toLowerCase().includes(needle) ||
                p.user?.toLowerCase().includes(needle) ||
                p.cmdline?.toLowerCase().includes(needle) ||
                String(p.pid).includes(needle)
            );
        });
    }, [procs, needle]);

    const headerLabel = (key: SortKey, label: string) => {
        const isActive = sort === key;
        return (
            <Button
                variant="ghost"
                size="xs"
                className={isActive ? "-ml-2 font-semibold text-text-primary" : "-ml-2 text-text-secondary"}
                onClick={() => setSort(key)}
            >
                {label}
                {isActive ? " ↓" : ""}
            </Button>
        );
    };

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <MetaStrip
                dataUpdatedAt={query.dataUpdatedAt}
                isFetching={loading}
                onRefresh={() => void refetch()}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            />
            <div
                style={{
                    display: "flex",
                    gap: space[3],
                    alignItems: "center",
                    flexWrap: "wrap",
                }}
            >
                <Input
                    type="search"
                    placeholder="filter by pid / name / user / cmdline"
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    aria-label="Filter processes"
                    className="h-8 min-w-60 flex-1"
                />
                <label className="inline-flex items-center gap-2 text-xs text-text-secondary">
                    top
                    <OptionSelect
                        size="sm"
                        value={String(top)}
                        disabled={!!needle}
                        title={needle ? "A search covers every process the agent returns" : undefined}
                        onChange={(v) => setTop(Number(v))}
                        options={["30", "100", "200", "500"]}
                    />
                </label>
                <span style={{ fontSize: font.size.xs, color: palette.textSecondary }}>
                    {data?.total_count !== undefined
                        ? `${filtered.length} of ${data.total_count}`
                        : loading
                        ? "loading…"
                        : "—"}
                </span>
            </div>

            {data && <InlineError error={error} onRetry={refetch} />}

            {needle && data && !query.isPlaceholderData && (
                <SearchCoverage searched={procs.length} total={data.total_count ?? 0} sort={sort} />
            )}

            {!data ? (
                <StateView state="loading" what="processes" error={error} onRetry={refetch} />
            ) : (
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead className="w-[80px]">{headerLabel("pid", "pid")}</TableHead>
                            <TableHead className="w-[140px]">user</TableHead>
                            <TableHead>name</TableHead>
                            <TableHead className="w-[80px]">{headerLabel("cpu", "cpu %")}</TableHead>
                            <TableHead className="w-[80px]">{headerLabel("mem", "mem %")}</TableHead>
                            <TableHead className="w-[110px]">{headerLabel("rss", "rss")}</TableHead>
                            <TableHead className="w-[80px]">threads</TableHead>
                            <TableHead className="w-[140px]">started</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {filtered.map((p) => (
                            <ProcessRow key={p.pid} p={p} />
                        ))}
                    </TableBody>
                </Table>
            )}
        </div>
    );
}

// SearchCoverage says which processes a search did not see. Nothing
// when it saw them all.
function SearchCoverage({ searched, total, sort }: { searched: number; total: number; sort: SortKey }) {
    if (searched >= total) return null;
    return (
        <div role="status" style={{ fontSize: font.size.xs, color: palette.warning }}>
            {`Searched the first ${searched} of ${total} processes, sorted by ${sort}. ` +
                `The agent returns at most ${MAX_PROCESSES}, so a process in the other ${total - searched} is not found here.`}
        </div>
    );
}

function ProcessRow({ p }: { p: HostProcess }) {
    const cmd = p.cmdline?.trim() || p.name || "";
    return (
        <TableRow title={cmd || undefined}>
            <TableCell>
                <Mono>{p.pid}</Mono>
            </TableCell>
            <TableCell>
                <Mono>{p.user || "—"}</Mono>
            </TableCell>
            <TableCell>
                <span style={{ display: "inline-flex", flexDirection: "column" }}>
                    <Mono>{p.name || "—"}</Mono>
                    {p.cmdline && p.cmdline !== p.name && (
                        <span
                            style={{
                                fontFamily: font.mono,
                                fontSize: font.size.xs,
                                color: palette.textSecondary,
                                maxWidth: 480,
                                whiteSpace: "nowrap",
                                overflow: "hidden",
                                textOverflow: "ellipsis",
                            }}
                        >
                            {p.cmdline}
                        </span>
                    )}
                </span>
            </TableCell>
            <TableCell>{fmtPct(p.cpu_percent)}</TableCell>
            <TableCell>{fmtPct(p.mem_percent)}</TableCell>
            <TableCell>{fmtBytes(p.rss_bytes)}</TableCell>
            <TableCell>{p.num_threads ?? "—"}</TableCell>
            <TableCell
                style={{
                    color: palette.textSecondary,
                    fontSize: font.size.xs,
                }}
            >
                {p.created_at_unix
                    ? fromNow(new Date(p.created_at_unix * 1000).toISOString())
                    : "—"}
            </TableCell>
        </TableRow>
    );
}

function fmtPct(n?: number): string {
    if (n == null) return "—";
    return `${n.toFixed(1)}`;
}

function fmtBytes(n?: number): string {
    if (!n || n <= 0) return "—";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let v = n;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) {
        v /= 1024;
        i++;
    }
    return `${v.toFixed(v >= 100 || i === 0 ? 0 : 1)} ${units[i]}`;
}
