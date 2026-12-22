import { useEffect, useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Loader2, ShieldCheck } from "lucide-react";
import { toast } from "sonner";
import { humanizeError } from "../../lib/humanizeError";
import { useNavigate } from "react-router-dom";

import Card from "../../components/Card";
import EmptyState from "../../components/EmptyState";
import LoadMoreButton from "../../components/LoadMoreButton";
import Mono from "../../components/Mono";
import StatusPill from "../../components/StatusPill";
import FilterToolbar from "../../components/FilterToolbar";
import { useCurrentProject } from "../../layout/ProjectShell";
import { font, palette, radius, space } from "../../layout/theme";
import {
    Host,
    listProjectSessions,
} from "../../lib/api";
import { qk } from "../../lib/queryKeys";
import { useProjectHosts } from "../../lib/queries/hosts";
import { usePagedList } from "../../lib/queries/paged";
import { fromNow } from "../../lib/time";
import { useDebouncedValue } from "../../lib/useDebouncedValue";

import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

type FilterMode = "live" | "all";

// SESSION_SEARCH_DEBOUNCE_MS is how long the search box waits after the
// last keystroke before asking the server; clearing it is immediate.
export const SESSION_SEARCH_DEBOUNCE_MS = 300;

const isBlank = (s: string) => s === "";

// SessionsPanel is the Fleet page's timeline view. Lives under
// FleetPage along with HostsPanel and TopologyPanel; Fleet toggles
// visibility with display:none so re-opening Timeline is instant and
// filter/search state is preserved across the switch.
export default function SessionsPanel() {
    const project = useCurrentProject();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [filter, setFilter] = useState<FilterMode>("live");
    const [query, setQuery] = useState("");

    const q = useDebouncedValue(query.trim(), SESSION_SEARCH_DEBOUNCE_MS, isBlank);

    // Paged and searched on the server (#518, #526), so a search covers
    // every session and not only the rows loaded so far.
    const sessionsKey = [...qk.projectSessions(project.id), { live: filter === "live", q }] as const;
    const sessionsQuery = usePagedList(sessionsKey, (cursor) =>
        listProjectSessions(project.id, { live: filter === "live" || undefined, q, cursor }),
    );
    const hostsQuery = useProjectHosts(project.id);

    const { items: sessions, hasMore, loadingMore, loadMore } = sessionsQuery;
    const hostsByID = useMemo(() => {
        const m: Record<string, Host> = {};
        for (const x of hostsQuery.data ?? []) m[x.id] = x;
        return m;
    }, [hostsQuery.data]);
    const error = sessionsQuery.error ?? hostsQuery.error ?? null;
    const loading = sessionsQuery.isFetching || hostsQuery.isFetching;
    const refresh = () => {
        void queryClient.invalidateQueries({ queryKey: sessionsKey });
        void queryClient.invalidateQueries({ queryKey: qk.hosts(project.id) });
    };

    useEffect(() => {
        if (error) toast.error(`load sessions: ${humanizeError(error)}`);
    }, [error]);

    return (
        <div style={{ display: "flex", flexDirection: "column", height: "100%" }}>
            <FilterToolbar
                search={{
                    value: query,
                    onChange: setQuery,
                    placeholder: "Search session, host, user",
                    minWidth: 280,
                }}
                filters={
                    <ToggleGroup
                        type="single"
                        variant="outline"
                        size="sm"
                        value={filter}
                        onValueChange={(v) => {
                            if (v) setFilter(v as FilterMode);
                        }}
                    >
                        <ToggleGroupItem value="live">Live</ToggleGroupItem>
                        <ToggleGroupItem value="all">All</ToggleGroupItem>
                    </ToggleGroup>
                }
                count={
                    sessions === null
                        ? "Loading…"
                        : `${sessions.length}${hasMore ? "+" : ""} ${q ? "matching" : filter === "live" ? "live" : "total"}`
                }
                refreshLoading={loading}
                onRefresh={refresh}
            />
            <div style={{ flex: 1, overflow: "auto", padding: space[8] }}>
                {error && (
                    <div
                        style={{
                            marginBottom: space[4],
                            padding: `${space[3]} ${space[4]}`,
                            border: `1px solid ${palette.danger}`,
                            borderRadius: radius.md,
                            color: palette.danger,
                            fontSize: font.size.sm,
                        }}
                    >
                        {humanizeError(error)}
                    </div>
                )}
                {!sessions && (
                    <div className="flex items-center justify-center p-20">
                        <Loader2 className="size-5 animate-spin text-text-muted" />
                    </div>
                )}
                {sessions?.length === 0 && <NoSessions live={filter === "live"} q={q} />}
                {sessions && sessions.length > 0 && (
                    <Card padding={0}>
                        <Table>
                            <TableHeader>
                                <TableRow>
                                    <TableHead className="w-[180px]">Session</TableHead>
                                    <TableHead>Host</TableHead>
                                    <TableHead>Ingress</TableHead>
                                    <TableHead className="w-[120px]">User</TableHead>
                                    <TableHead className="w-[140px]">Connected</TableHead>
                                    <TableHead className="w-[180px]">Status</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {sessions.map((s) => {
                                    const host = hostsByID[s.host_id];
                                    const primary =
                                        host?.primary_alias ||
                                        host?.hostname ||
                                        host?.machine_id?.slice(0, 8) ||
                                        "—";
                                    return (
                                        <TableRow
                                            key={s.id}
                                            className="cursor-pointer"
                                            onClick={() =>
                                                navigate(
                                                    `/projects/${project.slug}/hosts/${s.host_id}/files`,
                                                )
                                            }
                                        >
                                            <TableCell>
                                                <Mono>{`${s.id.slice(0, 16)}…`}</Mono>
                                            </TableCell>
                                            <TableCell>
                                                {host ? (
                                                    <span className="text-text-primary">
                                                        {primary}
                                                    </span>
                                                ) : (
                                                    <Mono>{`${s.host_id.slice(0, 8)}…`}</Mono>
                                                )}
                                            </TableCell>
                                            <TableCell>
                                                {s.ingress_addr ? (
                                                    <Mono>{s.ingress_addr}</Mono>
                                                ) : (
                                                    "—"
                                                )}
                                            </TableCell>
                                            <TableCell>
                                                {s.user ? (
                                                    s.user === "root" ? (
                                                        <StatusPill tone="warning">root</StatusPill>
                                                    ) : (
                                                        <Mono>{s.user}</Mono>
                                                    )
                                                ) : (
                                                    "—"
                                                )}
                                            </TableCell>
                                            <TableCell className="text-text-secondary">
                                                {fromNow(s.connected_at)}
                                            </TableCell>
                                            <TableCell>
                                                {s.disconnected_at ? (
                                                    <StatusPill tone="neutral">
                                                        {`closed ${fromNow(s.disconnected_at)}`}
                                                    </StatusPill>
                                                ) : (
                                                    <StatusPill tone="success">live</StatusPill>
                                                )}
                                            </TableCell>
                                        </TableRow>
                                    );
                                })}
                            </TableBody>
                        </Table>
                    </Card>
                )}
                {hasMore && <LoadMoreButton loading={loadingMore} onClick={loadMore} />}
            </div>
        </div>
    );
}

// NoSessions says why the list is empty: nothing matches the search q,
// or there is nothing to list.
function NoSessions({ live, q }: { live: boolean; q: string }) {
    if (q) return <EmptyState title="No matches" description={`No session matches "${q}".`} />;
    return (
        <EmptyState
            icon={<ShieldCheck className="size-5" />}
            title={live ? "No live sessions" : "No sessions yet"}
            description={
                live
                    ? "Switch to All to see closed sessions, or wait for an agent to connect."
                    : "Sessions appear here when an enrolled agent opens a connection."
            }
        />
    );
}
