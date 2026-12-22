import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ShieldCheck } from "lucide-react";
import { useNavigate } from "react-router-dom";

import Card from "../../components/Card";
import LoadMoreButton from "../../components/LoadMoreButton";
import Mono from "../../components/Mono";
import FilterToolbar from "../../components/FilterToolbar";
import { useCurrentProject } from "../../layout/ProjectShell";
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
import { Badge } from "@/components/ui/badge";
import StateView from "@/components/StateView";
import InlineError from "@/components/InlineError";
import { PageBody } from "@/components/PageShell";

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

    return (
        <PageBody>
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
                        ? ""
                        : `${sessions.length}${hasMore ? "+" : ""} ${q ? "matching" : filter === "live" ? "live" : "total"}`
                }
                refreshLoading={loading}
                onRefresh={refresh}
            />
            {sessions && <InlineError error={error} onRetry={refresh} />}
            {!sessions && (
                <StateView state="loading" what="sessions" error={error} onRetry={refresh} />
            )}
            {sessions?.length === 0 && <NoSessions live={filter === "live"} q={q} onClear={() => setQuery("")} />}
            {sessions && sessions.length > 0 && (
                <Card flush>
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
                                                    <Badge tone="warning">root</Badge>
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
                                                <Badge tone="neutral">
                                                    {`closed ${fromNow(s.disconnected_at)}`}
                                                </Badge>
                                            ) : (
                                                <Badge tone="success">live</Badge>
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
        </PageBody>
    );
}

// NoSessions says why there is nothing to list.
function NoSessions({ live, q, onClear }: { live: boolean; q: string; onClear: () => void }) {
    if (q) {
        return (
            <StateView state="no-match" what="sessions" description={`No session matches "${q}".`} onClear={onClear} />
        );
    }
    return (
        <StateView state="empty"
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
