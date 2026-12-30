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
import { HOST_SORTS } from "@/lib/queries/hosts";
import { hostOnline, hostState } from "@/lib/time";
import PrepareLine from "@/preparation/PrepareLine";
import { formatBytes, latencyText } from "@/pages/host/format";
import { MACHINE_TYPES } from "@/pages/host/pills";

import AgentUpgradeBadge from "./AgentUpgradeBadge";
import { upgradeRowsByHostID } from "./agentUpgrades";
import SecurityBadge from "./SecurityBadge";
import HostTagChips from "./tags/HostTagChips";
import { type T, useT } from "@/i18n";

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
const statusOptions = (t: T, facets: HostFacet[] = []): FilterOption[] =>
    (["online", "offline", "rejected"] as const).flatMap((value) => {
        const count = facets.find((f) => f.value === value)?.count ?? 0;
        return value === "rejected" && count === 0 ? [] : { value, label: t(STATUS[value]), count };
    });

const STATUS = { online: "common:host.online", offline: "common:host.offline", rejected: "hosts:rejected" } as const;

function HostStatus({ host }: { host: Host }) {
    const t = useT();
    // An upgrade is only on the host's page: everything works meanwhile.
    if (host.preparing?.state === "running" && host.preparing.kind === "first") return <Preparing of={host.preparing} />;
    const { tone, label } = hostState(host);
    return (
        <Badge tone={tone} dot className="text-sm font-normal">
            {host.approval_status === "rejected" ? t(STATUS.rejected) : label}
        </Badge>
    );
}

function Preparing({ of: { done, total } }: { of: NonNullable<Host["preparing"]> }) {
    const t = useT();
    const count = t("prepare:hostCount", { done, total });
    return (
        <span className="inline-flex items-center gap-2.5 whitespace-nowrap">
            <Badge tone="success" dot className="text-sm font-normal">
                {t("prepare:hostState")}
            </Badge>
            <PrepareLine percent={(done / Math.max(total, 1)) * 100} label={t("prepare:title")} value={count} className="w-12" />
            <span className="text-xs text-text-muted tabular-nums">{count}</span>
        </span>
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
    t,
    values,
    upgrades,
    tags,
    onToggleTag,
}: {
    t: T;
    values?: HostFilterValues;
    upgrades?: AgentUpgradeSummary;
    /** The tags the list is filtered by. */
    tags: readonly string[];
    onToggleTag: (tag: string) => void;
}): ServerColumn<Host>[] {
    const upgradeByHost = upgradeRowsByHostID(upgrades);
    const columns: ServerColumn<Host>[] = [
        { id: "hostname", header: t("hosts:columns.host"), primary: true, cell: hostName },
        {
            id: "status",
            header: t("common:status.label"),
            phone: "beside",
            cell: (h) => (
                <span className="flex flex-wrap items-center gap-1">
                    <HostStatus host={h} />
                    {h.look_only && (
                        <Badge tone="info" title={t("common:lookOnly.hint")}>
                            {t("common:lookOnly.mark")}
                        </Badge>
                    )}
                    {h.conflict_host_id && (
                        <Badge tone="warning" title={t("hosts:reinstalled.badgeHint")}>
                            {t("hosts:reinstalled.badge")}
                        </Badge>
                    )}
                </span>
            ),
            filter: { options: statusOptions(t, values?.status) },
        },
        {
            id: "latency",
            header: t("hosts:columns.latency"),
            phone: "right",
            className: secondary,
            cell: (h) => {
                const latency = latencyText(h);
                return latency ? <span className="whitespace-nowrap max-md:mr-3">{latency}</span> : nothing;
            },
        },
        {
            id: "tag",
            header: t("hosts:columns.tags"),
            phone: "below",
            cell: (h) => <HostTagChips tags={h.tags} active={tags} onToggle={onToggleTag} />,
            filter: { chip: t("hosts:columns.tag"), mono: true, options: options(values?.tag) },
        },
        {
            id: "os",
            header: t("hosts:columns.os"),
            phone: "left",
            cell: (h) => <OsName host={h} more={h.arch} className="md:inline-block md:max-w-56 md:truncate md:align-bottom" />,
            filter: { options: options(values?.os, osOption) },
        },
        {
            id: "public_ip",
            header: t("hosts:columns.publicIp"),
            phone: "below",
            className: secondary,
            cell: (h) => <PublicIP host={h} />,
        },
        { id: "primary_ip", header: t("hosts:columns.primaryIp"), hidden: true, className: secondary, cell: (h) => mono(h.primary_ip) },
        {
            id: "agent",
            header: t("hosts:columns.agent"),
            className: secondary,
            cell: (h) => (
                <span className="flex items-center gap-2">
                    {mono(h.build_version)}
                    <AgentUpgradeBadge row={upgradeByHost.get(h.id)} latest={upgrades?.latest_agent_version} />
                </span>
            ),
            filter: { more: true, chip: t("hosts:columns.agentShort"), options: [{ value: "outdated", label: t("hosts:upgrades.available") }] },
        },
        {
            id: "last_seen",
            header: t("hosts:columns.lastSeen"),
            phone: "right",
            className: secondary,
            cell: (h) => <RelativeTime value={h.last_seen_at} online={hostOnline(h)} className={secondary} />,
        },
        {
            id: "cpu",
            header: "CPU",
            hidden: true,
            className: secondary,
            cell: (h) => (h.num_cpu ? t("hosts:cores", { count: h.num_cpu }) : "—"),
        },
        {
            id: "memory",
            header: t("hosts:columns.memory"),
            hidden: true,
            className: secondary,
            cell: (h) => formatBytes(h.mem_total_bytes),
        },
        usageColumn("cpu_used", t("hosts:columns.cpuUsed"), (u) => u.cpu),
        usageColumn("memory_used", t("hosts:columns.memoryUsed"), (u) => u.memory),
        usageColumn("disk_used", t("hosts:columns.diskUsed"), (u) => u.disk, (u) => u.disk_mount),
        { id: "egress_ip", header: t("hosts:columns.egressIp"), hidden: true, className: secondary, cell: (h) => mono(h.egress_ip) },
        { id: "machine_id", header: t("hosts:columns.machineId"), hidden: true, className: secondary, cell: (h) => mono(h.machine_id) },
        {
            id: "machine_type",
            header: t("hosts:columns.machineType"),
            hidden: true,
            className: secondary,
            cell: (h) => machineType(h.machine_type),
            filter: { more: true, options: options(values?.machine_type, machineType) },
        },
        {
            id: "machine",
            header: t("hosts:columns.machine"),
            hidden: true,
            className: secondary,
            cell: (h) => [h.product_vendor, h.product_name].filter(Boolean).join(" ") || "—",
            filter: { more: true, chip: t("hosts:columns.machineShort"), options: [{ value: "shared", label: t("hosts:machines.shared"), count: values?.shared_machine }] },
        },
        {
            id: "security",
            header: t("hosts:columns.security"),
            hidden: true,
            className: secondary,
            cell: (h) =>
                h.security_severity_counts ? (
                    <SecurityBadge counts={h.security_severity_counts} scannedAtUnix={h.security_scanned_at_unix} />
                ) : (
                    t("hosts:notScanned")
                ),
        },
    ];
    return columns.map((c) => (HOST_SORTS.includes(c.id) ? { ...c, sort: true } : c));
}
