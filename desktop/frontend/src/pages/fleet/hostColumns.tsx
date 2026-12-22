import type { FilterOption, ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import OsName from "@/components/OsName";
import RelativeTime from "@/components/RelativeTime";
import RemoteAddr from "@/components/RemoteAddr";
import UsageBar from "@/components/UsageBar";
import { Badge } from "@/components/ui/badge";
import type { AgentUpgradeSummary, Host, HostFacet, HostFilterValues } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { publicAddress } from "@/lib/ipinfo";
import { osName } from "@/lib/os";
import { hostOnline, hostState } from "@/lib/time";
import { formatBytes, latencyText } from "@/pages/host/format";
import { MACHINE_TYPES } from "@/pages/host/pills";

import AgentUpgradeBadge from "./AgentUpgradeBadge";
import { upgradeRowsByHostID } from "./agentUpgrades";
import SecurityBadge from "./SecurityBadge";
import HostTagChips from "./tags/HostTagChips";

// The filters of the host table: columns, and parameters of the hosts API.
export const HOST_FILTERS = ["status", "tag", "os", "agent", "machine_type"] as const;
export type HostFilter = (typeof HOST_FILTERS)[number];

const secondary = "text-text-secondary";

const mono = (value?: string) => (value ? <Mono size="sm">{value}</Mono> : "—");

// A dash holds a cell's place in the table; a stacked row leaves it out.
const nothing = <span className="max-md:hidden">—</span>;

function PublicIP({ host }: { host: Host }) {
    const address = publicAddress(host);
    return address ? <RemoteAddr addr={address.ip} info={address.info} stacked /> : nothing;
}

const machineType = (type?: string) => (type ? (MACHINE_TYPES[type]?.label ?? type) : "—");

const options = (facets: HostFacet[] = [], label?: (value: string) => string): FilterOption[] =>
    facets.map((f) => ({ ...f, label: label?.(f.value) }));

// osOption names an OS filter value: a platform, or the OS of a host
// whose agent did not report one.
const osOption = (value: string) => osName({ os: value });

// Hosts waiting for approval are not in the list but above it, and
// rejected ones are rare.
const statusOptions = (facets: HostFacet[] = []): FilterOption[] =>
    ["online", "offline", "rejected"].flatMap((value) => {
        const count = facets.find((f) => f.value === value)?.count ?? 0;
        return value === "rejected" && count === 0 ? [] : { value, label: STATUS[value], count };
    });

const STATUS: Record<string, string> = { online: "Online", offline: "Offline", rejected: "Rejected" };

function HostStatus({ host }: { host: Host }) {
    const { tone, label } = hostState(host);
    return (
        <Badge tone={tone} dot className="text-sm font-normal">
            {host.approval_status === "rejected" ? STATUS.rejected : label}
        </Badge>
    );
}

type Usage = NonNullable<Host["usage"]>;

// usageColumn is a column of what the hosts use now, in percent.
function usageColumn(
    id: string,
    header: string,
    percent: (u: Usage) => number | undefined,
    title?: (u: Usage) => string | undefined,
): ServerColumn<Host> {
    return {
        id,
        header,
        hidden: true,
        cell: ({ usage }) => {
            const value = usage && percent(usage);
            if (value === undefined) return nothing;
            return (
                <span title={title?.(usage!)}>
                    <UsageBar value={value} label={header} />
                </span>
            );
        },
    };
}

// hostColumns are the columns of the host table. Those the server can
// order by have sort; values fills the filters.
export function hostColumns({
    values,
    upgrades,
    tags,
    onToggleTag,
}: {
    values?: HostFilterValues;
    upgrades?: AgentUpgradeSummary;
    /** The tags the list is filtered by. */
    tags: readonly string[];
    onToggleTag: (tag: string) => void;
}): ServerColumn<Host>[] {
    const upgradeByHost = upgradeRowsByHostID(upgrades);
    return [
        { id: "hostname", header: "Host", primary: true, sort: true, cell: hostName },
        {
            id: "status",
            header: "Status",
            phone: "beside",
            cell: (h) => <HostStatus host={h} />,
            filter: { options: statusOptions(values?.status) },
        },
        {
            id: "latency",
            header: "Latency",
            phone: "right",
            className: secondary,
            cell: (h) => {
                const latency = latencyText(h);
                return latency ? <span className="whitespace-nowrap max-md:mr-3">{latency}</span> : nothing;
            },
        },
        {
            id: "tag",
            header: "Tags",
            phone: "below",
            cell: (h) => <HostTagChips tags={h.tags} active={tags} onToggle={onToggleTag} />,
            filter: { chip: "Tag", mono: true, options: options(values?.tag) },
        },
        {
            id: "os",
            header: "OS",
            sort: true,
            phone: "left",
            cell: (h) => <OsName host={h} more={h.arch} className="md:inline-block md:max-w-56 md:truncate md:align-bottom" />,
            filter: { options: options(values?.os, osOption) },
        },
        {
            id: "public_ip",
            header: "Public IP",
            phone: "below",
            className: secondary,
            cell: (h) => <PublicIP host={h} />,
        },
        { id: "primary_ip", header: "Primary IP", hidden: true, className: secondary, cell: (h) => mono(h.primary_ip) },
        {
            id: "agent",
            header: "Agent version",
            className: secondary,
            cell: (h) => (
                <span className="flex items-center gap-2">
                    {mono(h.build_version)}
                    <AgentUpgradeBadge row={upgradeByHost.get(h.id)} latest={upgrades?.latest_agent_version} />
                </span>
            ),
            filter: { more: true, chip: "Agent", options: [{ value: "outdated", label: "Update available" }] },
        },
        {
            id: "last_seen",
            header: "Last seen",
            sort: true,
            phone: "right",
            className: secondary,
            cell: (h) => <RelativeTime value={h.last_seen_at} online={hostOnline(h)} className={secondary} />,
        },
        {
            id: "cpu",
            header: "CPU",
            sort: true,
            hidden: true,
            className: secondary,
            cell: (h) => (h.num_cpu ? `${h.num_cpu} core${h.num_cpu === 1 ? "" : "s"}` : "—"),
        },
        {
            id: "memory",
            header: "Memory",
            sort: true,
            hidden: true,
            className: secondary,
            cell: (h) => formatBytes(h.mem_total_bytes),
        },
        usageColumn("cpu_used", "CPU used", (u) => u.cpu),
        usageColumn("memory_used", "Memory used", (u) => u.memory),
        usageColumn("disk_used", "Fullest disk", (u) => u.disk, (u) => u.disk_mount),
        { id: "egress_ip", header: "Egress IP", hidden: true, className: secondary, cell: (h) => mono(h.egress_ip) },
        { id: "machine_id", header: "Machine ID", hidden: true, className: secondary, cell: (h) => mono(h.machine_id) },
        {
            id: "machine_type",
            header: "Machine type",
            hidden: true,
            className: secondary,
            cell: (h) => machineType(h.machine_type),
            filter: { more: true, options: options(values?.machine_type, machineType) },
        },
        {
            id: "security",
            header: "Security",
            hidden: true,
            className: secondary,
            cell: (h) =>
                h.security_severity_counts ? (
                    <SecurityBadge counts={h.security_severity_counts} scannedAtUnix={h.security_scanned_at_unix} />
                ) : (
                    "Not scanned"
                ),
        },
    ];
}
