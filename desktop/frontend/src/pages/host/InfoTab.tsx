import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";

import Card from "@/components/Card";
import DataList, { type DataListItem } from "@/components/DataList";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import OsName from "@/components/OsName";
import RemoteAddr from "@/components/RemoteAddr";
import Section from "@/components/Section";
import UsageBar from "@/components/UsageBar";
import { Badge } from "@/components/ui/badge";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import { type Host, type HostSysInfo, type RemoteIpInfo, listInstallPlatforms } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { clockTime, fromNow, fromNowPrecise, hostPending } from "@/lib/time";

import ControlProof from "./ControlProof";
import { reported } from "./reported";
import { useHostContext } from "./HostContext";
import HostNote from "./HostNote";
import HostProblems from "./HostProblems";
import InfoMetrics from "./InfoMetrics";
import { UpgradeAgentButton } from "./UpgradeAgentButton";
import { formatBytes } from "./format";
import { BuildVersionValue, MACHINE_TYPES } from "./pills";

const mono = (v: ReactNode) => (v ? <Mono size="sm">{v}</Mono> : undefined);

// InfoTab is what is known about the host. The agent's live answer comes
// first; what it leaves out, or all of it while the host is offline, is what
// the server stored.
export default function InfoTab() {
    const { host, hostID, access, live, sysInfo, sysInfoError, sysInfoAt, refreshSysInfo } = useHostContext();
    const pending = hostPending(host);
    const fresh = live && sysInfoAt > 0 ? `Updated ${fromNowPrecise(new Date(sysInfoAt))}` : undefined;
    return (
        <div className="flex flex-col gap-7">
            {!pending && (
                <>
                    <HostProblems host={host} access={access} />
                    <InfoMetrics host={host} sysInfo={sysInfo} />
                    <HostNote projectID={host.project_id} hostID={hostID} />
                </>
            )}
            {live && (
                <InlineError
                    error={sysInfoError}
                    what="No live figures, showing what the server stored"
                    onRetry={refreshSysInfo}
                />
            )}
            <div className="grid gap-x-10 gap-y-7 md:grid-cols-2">
                <Section
                    title="System"
                    aside={pending ? undefined : (fresh ?? (live ? undefined : `From ${clockTime(host.last_seen_at)}`))}
                >
                    <Facts items={systemFacts(host, sysInfo)} />
                </Section>
                <Section title={pending ? "Identity" : "Identity and network"}>
                    <Facts items={pending ? pendingFacts(host) : identityFacts(host, sysInfo)} />
                </Section>
            </div>
            {!pending && (
                <>
                    <Interfaces sysInfo={sysInfo} />
                    <Storage sysInfo={sysInfo} />
                    <LoggedIn sysInfo={sysInfo} />
                    <div className="grid gap-3">
                        <Hardware host={host} sysInfo={sysInfo} />
                        <AgentDetails host={host} sysInfo={sysInfo} />
                    </div>
                </>
            )}
        </div>
    );
}

const Facts = ({ items }: { items: DataListItem[] }) => <DataList className="border-t border-border" items={items} />;

function cpu(host: Host, info: HostSysInfo | null): string {
    const { cpu_model, num_cpu, num_cpu_physical } = reported(host, info);
    const cores = [num_cpu && `${num_cpu} logical`, num_cpu_physical && `${num_cpu_physical} physical`];
    return [cpu_model, cores.filter(Boolean).join(" / ")].filter(Boolean).join(", ");
}

function systemFacts(host: Host, info: HostSysInfo | null): DataListItem[] {
    const known = reported(host, info);
    const facts: DataListItem[] = [
        { label: "Platform", value: <OsName host={known} more={known.platform_family && `(${known.platform_family})`} /> },
        { label: "Architecture", value: [known.os, known.arch].filter(Boolean).join(", ") || undefined },
        { label: "Kernel", value: mono(known.kernel_version) },
    ];
    const version: DataListItem = { label: "Agent version", value: <AgentVersion host={host} info={info} /> };
    if (hostPending(host)) return [...facts, version];
    return [
        ...facts,
        { label: "Virtualization", value: mono(known.virtualization) },
        { label: "CPU", value: cpu(host, info) || undefined },
        // Live, it is one of the metrics.
        ...(info ? [] : [{ label: "Memory", value: host.mem_total_bytes && formatBytes(host.mem_total_bytes) }]),
        { label: "Swap", value: info && (info.swap_total ? `${formatBytes(info.swap_used)} / ${formatBytes(info.swap_total)}` : "None") },
        { label: "Processes", value: known.process_count },
        { label: "Agent user", value: mono(known.current_user) },
        version,
    ];
}

function AgentVersion({ host, info }: { host: Host; info: HostSysInfo | null }) {
    // The newest release of the channel, to say whether this one is old.
    // Without a release server there is nothing to compare with.
    const { data } = useQuery({
        queryKey: qk.installPlatforms(),
        queryFn: () => listInstallPlatforms(),
        staleTime: 5 * 60 * 1000,
        retry: false,
    });
    const version = info?.build_version || host.build_version;
    const latest = data?.version || undefined;
    return (
        <span className="flex flex-wrap items-center gap-3">
            <BuildVersionValue version={version} latest={latest} />
            {!hostPending(host) && (
                <UpgradeAgentButton
                    projectID={host.project_id}
                    hostID={host.id}
                    agentID={host.agent_id}
                    currentVersion={version}
                    latestVersion={latest}
                />
            )}
        </span>
    );
}

const machineID = (host: Host) => mono(host.machine_id) ?? <Badge tone="warning">Not reported</Badge>;

function pendingFacts(host: Host): DataListItem[] {
    return [
        { label: "Hostname", value: host.hostname },
        { label: "Machine ID", value: machineID(host) },
        { label: "Fingerprint", value: mono(host.fingerprint) },
        { label: "Egress IP", value: address(host.egress_ip, host.egress_ip_info) },
    ];
}

// address is an IP with where it is, looked up unless the server's answer
// for that very address came along.
function address(ip: string | undefined, info?: RemoteIpInfo): ReactNode {
    if (!ip) return undefined;
    const known = info?.ip === ip ? info : undefined;
    return <RemoteAddr addr={ip} info={known} fetchInfo={!known} />;
}

function publicAddress(host: Host, info: HostSysInfo | null, v6: boolean): ReactNode {
    // Older agents reported one address of either family.
    const legacy = host.public_ip && host.public_ip.includes(":") === v6 ? host.public_ip : undefined;
    const ip = v6 ? host.public_ipv6 || info?.public_ipv6 || legacy : host.public_ipv4 || info?.public_ipv4 || legacy;
    const known = [v6 ? host.public_ipv6_info : host.public_ipv4_info, host.public_ip_info].find((i) => i?.ip === ip);
    return address(ip, known) ?? "None";
}

function identityFacts(host: Host, info: HostSysInfo | null): DataListItem[] {
    const known = reported(host, info);
    const type = MACHINE_TYPES[known.machine_type ?? ""];
    // The agent writes "unknown" where the firmware says nothing.
    const product = [known.product_vendor, known.product_name].filter(
        (p) => p && p.toLowerCase() !== "unknown",
    );
    return [
        // The heading has the alias when there is one.
        ...(host.primary_alias && host.hostname ? [{ label: "Hostname", value: host.hostname }] : []),
        { label: "Machine ID", value: machineID(host) },
        { label: "Machine type", value: [type?.label, product.join(" ")].filter(Boolean).join(", ") || undefined },
        { label: "Time zone", value: known.timezone },
        { label: "First seen", value: fromNow(host.first_seen_at) },
        { label: "Primary MAC", value: mono(known.primary_mac) },
        { label: "Gateway", value: address(known.default_gateway) },
        { label: "Egress IP", value: address(host.egress_ip, host.egress_ip_info) },
        { label: "Public IPv4", value: publicAddress(host, info, false) },
        { label: "Public IPv6", value: publicAddress(host, info, true) },
    ];
}

function Interfaces({ sysInfo }: { sysInfo: HostSysInfo | null }) {
    if (!sysInfo?.interfaces?.length) return null;
    return (
        <Section title="Network interfaces">
            <Card flush>
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>Interface</TableHead>
                            <TableHead>MAC</TableHead>
                            <TableHead>Addresses</TableHead>
                            <TableHead>State</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {sysInfo.interfaces.map((i) => (
                            <TableRow key={i.name}>
                                <TableCell className="font-mono">{i.name}</TableCell>
                                <TableCell className="font-mono text-text-secondary">{i.mac || "None"}</TableCell>
                                <TableCell className="font-mono text-text-secondary">{i.addrs?.join(", ") || "None"}</TableCell>
                                <TableCell className="text-text-secondary">{i.is_up ? "Up" : "Down"}</TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            </Card>
        </Section>
    );
}

function Storage({ sysInfo }: { sysInfo: HostSysInfo | null }) {
    if (!sysInfo?.disks?.length) return null;
    return (
        <Section title="Storage">
            <Card flush>
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>Mount</TableHead>
                            <TableHead>Device</TableHead>
                            <TableHead>Filesystem</TableHead>
                            <TableHead>Used</TableHead>
                            <TableHead>Usage</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {sysInfo.disks.map((d) => (
                            <TableRow key={`${d.mountpoint}-${d.device}`}>
                                <TableCell className="font-mono">{d.mountpoint}</TableCell>
                                <TableCell className="font-mono text-text-secondary">{d.device || "—"}</TableCell>
                                <TableCell className="text-text-secondary">{d.fstype || "—"}</TableCell>
                                <TableCell className="text-text-secondary">
                                    {formatBytes(d.used_bytes)} / {formatBytes(d.total_bytes)}
                                </TableCell>
                                <TableCell>
                                    {d.total_bytes ? (
                                        <UsageBar
                                            value={((d.used_bytes ?? 0) / d.total_bytes) * 100}
                                            width={160}
                                            label={`Usage of ${d.mountpoint}`}
                                        />
                                    ) : (
                                        "—"
                                    )}
                                </TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            </Card>
        </Section>
    );
}

function LoggedIn({ sysInfo }: { sysInfo: HostSysInfo | null }) {
    if (!sysInfo?.users?.length) return null;
    return (
        <Section title="Logged-in users">
            <Card flush>
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>User</TableHead>
                            <TableHead>Terminal</TableHead>
                            <TableHead>From</TableHead>
                            <TableHead>Since</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {sysInfo.users.map((u, i) => (
                            <TableRow key={`${u.user}-${u.terminal}-${i}`}>
                                <TableCell className="font-mono">{u.user || "—"}</TableCell>
                                <TableCell className="font-mono text-text-secondary">{u.terminal || "—"}</TableCell>
                                <TableCell className="font-mono text-text-secondary">{u.host || "—"}</TableCell>
                                <TableCell className="text-text-secondary">
                                    {u.started_at ? fromNow(new Date(u.started_at * 1000)) : "—"}
                                </TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            </Card>
        </Section>
    );
}

function DetailsRow({ title, about, children }: { title: string; about: string; children: ReactNode }) {
    return (
        <Disclosure
            arrow="end"
            summary={
                <>
                    <h2 className="text-base font-semibold">{title}</h2>
                    <span className="text-text-secondary">{about}</span>
                </>
            }
        >
            {children}
        </Disclosure>
    );
}

function Hardware({ host, sysInfo }: { host: Host; sysInfo: HostSysInfo | null }) {
    const bios = [sysInfo?.bios_vendor || host.bios_vendor, sysInfo?.bios_version || host.bios_version];
    const gpus = sysInfo?.gpus ?? [];
    return (
        <DetailsRow title="Hardware" about="Chassis, BIOS and GPUs">
            <DataList
                items={[
                    { label: "Container runtime", value: mono(sysInfo?.container_runtime) },
                    { label: "Chassis", value: sysInfo?.chassis_type || host.chassis_type },
                    { label: "BIOS", value: bios.filter(Boolean).join(" ") || undefined },
                    ...(gpus.length === 0 ? [{ label: "GPU", value: host.gpu_summary }] : []),
                    ...gpus.map((g, i) => ({
                        label: gpus.length > 1 ? `GPU ${i + 1}` : "GPU",
                        value: [
                            [g.vendor, g.model].filter(Boolean).join(" "),
                            g.driver && `driver ${g.driver} ${g.driver_version ?? ""}`.trim(),
                            g.vram_total_bytes && `${formatBytes(g.vram_used_bytes)} / ${formatBytes(g.vram_total_bytes)}`,
                            g.utilization_pct && `${Math.round(g.utilization_pct)}% busy`,
                        ]
                            .filter(Boolean)
                            .join(", "),
                    })),
                ]}
            />
        </DetailsRow>
    );
}

function AgentDetails({ host, sysInfo }: { host: Host; sysInfo: HostSysInfo | null }) {
    return (
        <DetailsRow title="Agent details" about="Build, protocol and control proof">
            <div className="grid gap-x-10 gap-y-6 md:grid-cols-2">
                <DataList
                    items={[
                        { label: "Agent ID", value: mono(host.agent_id) },
                        { label: "Fingerprint", value: mono(host.fingerprint) },
                        { label: "Build commit", value: mono(sysInfo?.build_commit || host.build_commit) },
                        { label: "Build date", value: mono(sysInfo?.build_date || host.build_date) },
                        { label: "Protocol version", value: sysInfo?.protocol_version ?? host.protocol_version },
                        { label: "Approval", value: host.approval_status },
                    ]}
                />
                <ControlProof projectID={host.project_id} hostID={host.id} />
            </div>
        </DetailsRow>
    );
}
