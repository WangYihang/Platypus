import { useEffect, useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import {
    Boxes,
    HelpCircle,
    Laptop,
    Layers,
    Monitor,
    Server,
} from "lucide-react";
import { toast } from "sonner";
import { humanizeError } from "../../lib/humanizeError";
import { useNavigate } from "react-router-dom";

import Card from "@/components/Card";
import EmptyState from "@/components/EmptyState";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import RemoteAddr from "@/components/RemoteAddr";
import FilterToolbar from "@/components/FilterToolbar";
import StatusDot from "@/components/StatusDot";
import { useCurrentProject } from "@/layout/ProjectShell";
import { palette, space } from "@/layout/theme";
import { Host } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useProjectHosts } from "@/lib/queries/hosts";
import { hostOnline } from "@/lib/time";

import AgentUpgradeBadge from "./AgentUpgradeBadge";
import { upgradeRowsByHostID, useAgentUpgradeSummary } from "./agentUpgrades";
import HostTagChips from "./tags/HostTagChips";
import BulkActionsMenu from "./bulk/BulkActionsMenu";
import TagFilterMenu from "./tags/TagFilterMenu";
import { hostMatchesTags, tagOptions } from "./tags/hostTags";
import { useHostTagFilter } from "./tags/useHostTagFilter";

import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";

// HostsPanel is the Fleet page's table view. It was previously a
// standalone HostsPage — the page chrome (PageHeader / route entry)
// moved out because Fleet hosts it alongside Sessions / Topology,
// all three mounted with display:none to preserve state across view
// toggles.
export default function HostsPanel() {
    const project = useCurrentProject();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [query, setQuery] = useState("");
    const {
        data: hosts = null,
        error,
        isFetching: loading,
    } = useProjectHosts(project.id);
    const { data: upgrades } = useAgentUpgradeSummary(project.id);
    const upgradeByHost = useMemo(() => upgradeRowsByHostID(upgrades), [upgrades]);
    const refresh = () => {
        void queryClient.invalidateQueries({ queryKey: qk.agentUpgradeSummary(project.id) });
        return queryClient.invalidateQueries({ queryKey: qk.hosts(project.id) });
    };

    // Surface fetch errors as a toast on the way in (the panel
    // continues to render the previous data underneath). Replicates
    // the previous setError + toast.error block.
    useEffect(() => {
        if (error) toast.error(`load hosts: ${humanizeError(error)}`);
    }, [error]);

    const tagFilter = useHostTagFilter();
    const filterTags = tagFilter.tags;
    const filtered = useMemo(() => {
        if (!hosts) return null;
        const q = query.trim().toLowerCase();
        return hosts.filter(
            (h) =>
                hostMatchesTags(h, filterTags) &&
                (!q ||
                    [h.hostname, h.primary_alias, h.os, h.machine_id]
                        .filter(Boolean)
                        .some((v) => String(v).toLowerCase().includes(q))),
        );
    }, [hosts, query, filterTags]);
    const allTags = useMemo(() => tagOptions(hosts ?? []), [hosts]);

    const onlineCount = hosts?.filter((h) => hostOnline(h)).length ?? 0;

    return (
        <div style={{ display: "flex", flexDirection: "column", height: "100%" }}>
            <FilterToolbar
                search={{
                    value: query,
                    onChange: setQuery,
                    placeholder: "Search hostname, alias, OS",
                    minWidth: 280,
                }}
                filters={
                    <>
                        <TagFilterMenu
                            options={allTags}
                            active={filterTags}
                            onToggle={tagFilter.toggle}
                            onClear={tagFilter.clear}
                        />
                        <BulkActionsMenu projectID={project.id} hosts={filtered} tags={filterTags} />
                    </>
                }
                count={
                    hosts === null
                        ? "Loading…"
                        : `${filterTags.length > 0 ? `${filtered?.length ?? 0} of ` : ""}${hosts.length} total · ${onlineCount} online`
                }
                refreshLoading={loading}
                onRefresh={refresh}
            />
            <div style={{ flex: 1, overflow: "auto", padding: space[8] }}>
                {error && (
                    <div
                        style={{
                            marginBottom: space[4],
                            padding: `${space[3]}px ${space[4]}px`,
                            border: `1px solid ${palette.danger}`,
                            borderRadius: 6,
                            color: palette.danger,
                            fontSize: 13,
                        }}
                    >
                        {humanizeError(error)}
                    </div>
                )}
                {hosts && hosts.length === 0 ? (
                    <EmptyState
                        icon={<Monitor className="size-5" />}
                        title="No hosts yet"
                        description="Hosts appear here once an agent enrolls into this project. Generate an install command or enrollment token, then run the agent on the target machine."
                        action={
                            <Button
                                onClick={() => navigate(`/projects/${project.slug}/hosts?enroll=1`)}
                            >
                                Enroll agent
                            </Button>
                        }
                    />
                ) : !hosts ? (
                    <HostsTableSkeleton />
                ) : filtered && filtered.length === 0 ? (
                    <EmptyState
                        title="No matches"
                        description={
                            filterTags.length > 0
                                ? `No host${query.trim() ? ` matching "${query}"` : ""} carries all of: ${filterTags.join(", ")}.`
                                : `No host matches "${query}".`
                        }
                    />
                ) : (
                    <Card padding={0}>
                        <Table>
                            <TableHeader>
                                <TableRow>
                                    <TableHead className="w-[40px]" title={machineTypeLegend} />
                                    <TableHead>Host</TableHead>
                                    <TableHead className="w-[180px]">OS · platform</TableHead>
                                    <TableHead className="w-[100px]">Arch</TableHead>
                                    <TableHead className="w-[140px]">Primary IP</TableHead>
                                    <TableHead
                                        className="w-[160px]"
                                        title="Egress IP — what the server saw on TCP. For NATed agents this differs from the LAN-side primary IP."
                                    >
                                        Egress
                                    </TableHead>
                                    <TableHead className="w-[90px]">CPU</TableHead>
                                    <TableHead className="w-[110px]">Memory</TableHead>
                                    <TableHead className="w-[160px]">Machine ID</TableHead>
                                    <TableHead className="w-[140px]">Last seen</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {(filtered ?? []).map((h) => {
                                    const primary =
                                        h.primary_alias ||
                                        h.hostname ||
                                        h.machine_id?.slice(0, 8) ||
                                        "unknown";
                                    return (
                                        <TableRow
                                            key={h.id}
                                            className="cursor-pointer"
                                            onClick={() =>
                                                navigate(
                                                    `/projects/${project.slug}/hosts/${h.id}/files`,
                                                )
                                            }
                                        >
                                            <TableCell title={machineTypeLabel(h.machine_type)}>
                                                {renderMachineTypeIcon(h.machine_type)}
                                            </TableCell>
                                            <TableCell>
                                                <div className="flex flex-col gap-1">
                                                    <div className="flex items-center gap-2">
                                                        <StatusDot
                                                            status={
                                                                hostOnline(h)
                                                                    ? "online"
                                                                    : "offline"
                                                            }
                                                        />
                                                        <span className="font-medium text-text-primary">
                                                            {primary}
                                                        </span>
                                                        <AgentUpgradeBadge
                                                            row={upgradeByHost.get(h.id)}
                                                            latest={
                                                                upgrades?.latest_agent_version ||
                                                                undefined
                                                            }
                                                        />
                                                    </div>
                                                    <HostTagChips
                                                        tags={h.tags}
                                                        active={filterTags}
                                                        onToggle={tagFilter.toggle}
                                                    />
                                                </div>
                                            </TableCell>
                                            <TableCell>{renderOSCell(h)}</TableCell>
                                            <TableCell>
                                                {h.arch ? (
                                                    <Mono>{h.arch}</Mono>
                                                ) : (
                                                    <span className="text-text-muted">—</span>
                                                )}
                                            </TableCell>
                                            <TableCell>
                                                {h.primary_ip ? (
                                                    <RemoteAddr
                                                        addr={h.primary_ip}
                                                        info={h.primary_ip_info}
                                                    />
                                                ) : (
                                                    <span className="text-text-muted">—</span>
                                                )}
                                            </TableCell>
                                            <TableCell>
                                                {h.egress_ip ? (
                                                    <RemoteAddr
                                                        addr={h.egress_ip}
                                                        info={h.egress_ip_info}
                                                    />
                                                ) : (
                                                    <span className="text-text-muted">—</span>
                                                )}
                                            </TableCell>
                                            <TableCell className="text-text-secondary">
                                                {h.num_cpu ? `${h.num_cpu}×` : "—"}
                                            </TableCell>
                                            <TableCell className="text-text-secondary">
                                                {formatMem(h.mem_total_bytes)}
                                            </TableCell>
                                            <TableCell>
                                                {h.machine_id ? (
                                                    <Mono>{`${h.machine_id.slice(0, 12)}…`}</Mono>
                                                ) : (
                                                    <span className="text-text-muted">fp</span>
                                                )}
                                            </TableCell>
                                            <TableCell className="text-text-secondary">
                                                <RelativeTime value={h.last_seen_at} online={hostOnline(h)} />
                                            </TableCell>
                                        </TableRow>
                                    );
                                })}
                            </TableBody>
                        </Table>
                    </Card>
                )}
            </div>
        </div>
    );
}

// renderOSCell picks the richest label we have — "ubuntu 22.04" beats
// just "linux" — and falls back to "—" when the agent never reported
// anything. Called inline in the table body to keep the row JSX tidy.
function renderOSCell(h: Host) {
    const parts: string[] = [];
    if (h.platform) {
        parts.push(h.platform + (h.platform_version ? ` ${h.platform_version}` : ""));
    } else if (h.os) {
        parts.push(h.os);
    }
    if (parts.length === 0) {
        return <span className="text-text-muted">—</span>;
    }
    return <span>{parts.join(" · ")}</span>;
}

function formatMem(n?: number): string {
    if (!n || n <= 0) return "—";
    const gb = n / (1024 * 1024 * 1024);
    if (gb < 1) return `${Math.round(n / (1024 * 1024))} MB`;
    if (gb >= 1024) return `${(gb / 1024).toFixed(1)} TB`;
    return `${gb.toFixed(gb >= 10 ? 0 : 1)} GB`;
}

const machineTypeLegend =
    "Machine type — container / VM / bare metal / laptop / desktop";

const machineTypeIcons: Record<
    string,
    { label: string; Icon: React.ComponentType<{ className?: string }> }
> = {
    container: { label: "container", Icon: Boxes },
    vm: { label: "virtual machine", Icon: Layers },
    bare_metal: { label: "bare metal", Icon: Server },
    laptop: { label: "laptop", Icon: Laptop },
    desktop: { label: "desktop", Icon: Monitor },
    unknown: { label: "unknown", Icon: HelpCircle },
};

function machineTypeLabel(type?: string): string {
    if (!type) return "unclassified";
    return machineTypeIcons[type]?.label || type;
}

function renderMachineTypeIcon(type?: string) {
    const meta = type ? machineTypeIcons[type] : undefined;
    if (!meta) {
        return <span className="text-text-muted">—</span>;
    }
    const { Icon } = meta;
    return <Icon className="size-4 text-text-secondary" />;
}

// HostsTableSkeleton matches the populated table's column widths so
// the swap from "loading" to "loaded" is a content swap with no
// layout shift. Renders 6 placeholder rows — visually enough to read
// as "things are coming" without taking the whole viewport. Each row
// is tagged data-testid="hosts-row-skeleton" so the e2e spec can
// detect the loading state without depending on Tailwind class names.
function HostsTableSkeleton() {
    const rows = Array.from({ length: 6 });
    return (
        <Card padding={0}>
            <Table>
                <TableHeader>
                    <TableRow>
                        <TableHead className="w-[40px]" />
                        <TableHead>Host</TableHead>
                        <TableHead className="w-[180px]">OS · platform</TableHead>
                        <TableHead className="w-[100px]">Arch</TableHead>
                        <TableHead className="w-[140px]">Primary IP</TableHead>
                        <TableHead className="w-[160px]">Egress</TableHead>
                        <TableHead className="w-[90px]">CPU</TableHead>
                        <TableHead className="w-[110px]">Memory</TableHead>
                        <TableHead className="w-[160px]">Machine ID</TableHead>
                        <TableHead className="w-[140px]">Last seen</TableHead>
                    </TableRow>
                </TableHeader>
                <TableBody>
                    {rows.map((_, i) => (
                        <TableRow key={i} data-testid="hosts-row-skeleton">
                            <TableCell>
                                <Skeleton className="h-4 w-4 rounded" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-40" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-28" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-12" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-24" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-28" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-16" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-20" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-32" />
                            </TableCell>
                            <TableCell>
                                <Skeleton className="h-4 w-20" />
                            </TableCell>
                        </TableRow>
                    ))}
                </TableBody>
            </Table>
        </Card>
    );
}
