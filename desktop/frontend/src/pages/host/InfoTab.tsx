import { type ReactNode, Suspense } from "react";

import Card from "@/components/Card";
import DataList, { type DataListItem } from "@/components/DataList";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import OsName from "@/components/OsName";
import RemoteAddr from "@/components/RemoteAddr";
import Section from "@/components/Section";
import UsageBar from "@/components/UsageBar";
import { lazyPart } from "@/components/lazyPart";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import { type Host, type HostSysInfo, type RemoteIpInfo } from "@/lib/api";
import { systemOf } from "@/lib/hostSystem";
import { clockTime, fromNow, fromNowPrecise, hostPending } from "@/lib/time";
import { diskPercent } from "@/lib/usage";

import { MachineIDHolder, SameHardware } from "../fleet/HostConflict";
import ControlProof from "./ControlProof";
import { reported } from "./reported";
import { useHostContext } from "./HostContext";
import HostNote from "./HostNote";
import { HostMuted } from "@/pages/alerts/mutes/later";
import HostProblems from "./HostProblems";
import { HostWork } from "./work/later";
import InfoMetrics from "./InfoMetrics";
import PublicAddresses, { foundAddresses } from "./PublicAddresses";
import { UpgradeAgentButton } from "./UpgradeAgentButton";
import { formatBytes } from "./format";
import { BuildVersionValue, MACHINE_TYPES } from "./pills";
import { agentPlatform, useLatestAgent } from "./useLatestAgent";
import { t, useT, withTexts, word } from "@/i18n";

// Few hosts have them, and the page is large already.
const NewHostScripts = lazyPart(withTexts(() => import("./NewHostScripts"), "plugins", "scripts", "tasks"));

const mono = (v: ReactNode) => (v ? <Mono size="sm">{v}</Mono> : undefined);

// InfoTab is what is known about the host. The agent's live answer comes
// first; what it leaves out, or all of it while the host is offline, is what
// the server stored.
export default function InfoTab() {
    const t = useT();
    const { host, hostID, access, live, sysInfo, sysInfoError, sysInfoAt, refreshSysInfo } = useHostContext();
    const pending = hostPending(host);
    const fresh = live && sysInfoAt > 0 ? t("host:info.updated", { time: fromNowPrecise(new Date(sysInfoAt)) }) : undefined;
    return (
        <div className="flex flex-col gap-7">
            {!pending && (
                <>
                    <HostMuted host={host} />
                    <HostWork host={host} access={access} />
                    <HostProblems host={host} access={access} />
                    <Suspense fallback={null}>
                        <NewHostScripts host={host} access={access} />
                    </Suspense>
                    <InfoMetrics host={host} sysInfo={sysInfo} />
                    <HostNote projectID={host.project_id} hostID={hostID} />
                </>
            )}
            {live && (
                <InlineError
                    error={sysInfoError}
                    what={t("host:info.notLive")}
                    onRetry={refreshSysInfo}
                />
            )}
            <div className="grid gap-x-10 gap-y-7 md:grid-cols-2">
                <Section
                    title={t("host:info.system")}
                    aside={pending ? undefined : (fresh ?? (live ? undefined : t("host:info.from", { time: clockTime(host.last_seen_at) ?? "" })))}
                >
                    <Facts items={systemFacts(host, sysInfo)} />
                </Section>
                <Section title={pending ? t("host:info.identity") : t("host:info.identityAndNetwork")}>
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
    const cores = [num_cpu && t("host:info.logical", { n: num_cpu }), num_cpu_physical && t("host:info.physical", { n: num_cpu_physical })];
    return [cpu_model, cores.filter(Boolean).join(" / ")].filter(Boolean).join(t("common:comma"));
}

function systemFacts(host: Host, info: HostSysInfo | null): DataListItem[] {
    const known = reported(host, info);
    const { posix } = systemOf(host.os);
    const facts: DataListItem[] = [
        { label: t("host:info.label.platform"), value: <OsName host={known} more={known.platform_family && `(${known.platform_family})`} /> },
        { label: t("host:info.label.architecture"), value: [known.os, known.arch].filter(Boolean).join(t("common:comma")) || undefined },
        { label: t(posix ? "host:info.label.kernel" : "host:info.label.build"), value: mono(known.kernel_version) },
    ];
    const version: DataListItem = { label: t("host:info.label.agentVersion"), value: <AgentVersion host={host} info={info} /> };
    if (hostPending(host)) return [...facts, version];
    return [
        ...facts,
        { label: t("host:info.label.virtualization"), value: mono(known.virtualization) },
        { label: t("host:info.label.cpu"), value: cpu(host, info) || undefined },
        // Live, it is one of the metrics.
        ...(info ? [] : [{ label: t("host:info.label.memory"), value: host.mem_total_bytes && formatBytes(host.mem_total_bytes) }]),
        { label: t(posix ? "host:info.label.swap" : "host:usage.pageFile"), value: info && (info.swap_total ? `${formatBytes(info.swap_used)} / ${formatBytes(info.swap_total)}` : t("host:info.none")) },
        { label: t("host:info.label.processes"), value: known.process_count },
        { label: t("host:info.label.agentUser"), value: mono(known.current_user) },
        version,
    ];
}

function AgentVersion({ host, info }: { host: Host; info: HostSysInfo | null }) {
    // The newest release of the channel, to say whether this one is old.
    // Without a release server there is nothing to compare with.
    const platform = agentPlatform(host);
    const { latest, missing } = useLatestAgent(platform);
    // The stored one first: it is polled, info is asked for once and stays
    // the answer of the agent before an upgrade.
    const version = host.build_version || info?.build_version;
    return (
        <span className="flex flex-wrap items-center gap-3">
            <BuildVersionValue version={version} latest={latest} missingFor={missing ? platform : undefined} />
            {!hostPending(host) && !missing && (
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

function machineID(host: Host): ReactNode {
    if (host.machine_id_holder) return <MachineIDHolder host={host} />;
    const known = host.machine?.hardware_id || host.machine?.hidden;
    return mono(host.machine_id) ?? t(known ? "host:info.machine.noID" : "host:info.machine.newHost");
}

// hardwareFacts are what tells the machine, or why nothing does.
function hardwareFacts(host: Host): DataListItem[] {
    const m = host.machine;
    if (!m) return [];
    const label = t("host:info.label.hardwareID");
    const muted = (text: string) => <span className="text-text-secondary">{text}</span>;
    if (m.hidden) return [{ label, value: muted(t("host:info.machine.hidden")) }];
    if (m.missing) return [{ label, value: muted(t(`host:info.machine.missing.${m.missing}`)) }];
    const same = <SameHardware host={host} />;
    return [
        { label, value: m.hardware_id && <>{mono(m.hardware_id)} {host.conflict_field === "hardware_id" && same}</> },
        {
            label: t("host:info.label.serialNumber"),
            value: m.serial_number
                ? <>{mono(m.serial_number)} {host.conflict_field === "serial_number" && same}</>
                : host.machine_type === "vm" ? muted(t("host:info.machine.vmSerial")) : undefined,
        },
    ];
}

function pendingFacts(host: Host): DataListItem[] {
    return [
        { label: t("host:info.label.hostname"), value: host.hostname },
        { label: t("host:info.label.machineID"), value: machineID(host) },
        ...hardwareFacts(host),
        { label: t("host:info.label.fingerprint"), value: mono(host.fingerprint) },
        { label: t("host:info.label.egressIP"), value: address(host.egress_ip, host.egress_ip_info) },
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
    const found = foundAddresses(host, info, v6);
    if (found.length > 0) return <PublicAddresses host={host} found={found} />;
    // Older agents reported one address of either family.
    const legacy = host.public_ip && host.public_ip.includes(":") === v6 ? host.public_ip : undefined;
    const ip = v6 ? host.public_ipv6 || info?.public_ipv6 || legacy : host.public_ipv4 || info?.public_ipv4 || legacy;
    const known = [v6 ? host.public_ipv6_info : host.public_ipv4_info, host.public_ip_info].find((i) => i?.ip === ip);
    return address(ip, known) ?? t("host:info.none");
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
        ...(host.primary_alias && host.hostname ? [{ label: t("host:info.label.hostname"), value: host.hostname }] : []),
        { label: t("host:info.label.machineID"), value: machineID(host) },
        ...hardwareFacts(host),
        { label: t("host:info.label.machineType"), value: [type?.label, product.join(" ")].filter(Boolean).join(t("common:comma")) || undefined },
        { label: t("host:info.label.timeZone"), value: known.timezone },
        { label: t("host:info.label.firstSeen"), value: fromNow(host.first_seen_at) },
        { label: t("host:info.label.primaryMAC"), value: mono(known.primary_mac) },
        { label: t("host:info.label.gateway"), value: address(known.default_gateway) },
        { label: t("host:info.label.egressIP"), value: address(host.egress_ip, host.egress_ip_info) },
        { label: t("host:info.label.publicIPv4"), value: publicAddress(host, info, false) },
        { label: t("host:info.label.publicIPv6"), value: publicAddress(host, info, true) },
    ];
}

function Interfaces({ sysInfo }: { sysInfo: HostSysInfo | null }) {
    const t = useT();
    if (!sysInfo?.interfaces?.length) return null;
    return (
        <Section title={t("host:info.interfaces")}>
            <Card flush>
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>{t("host:info.table.interface")}</TableHead>
                            <TableHead>{t("host:info.table.mac")}</TableHead>
                            <TableHead>{t("host:info.table.addresses")}</TableHead>
                            <TableHead>{t("host:info.table.state")}</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {sysInfo.interfaces.map((i) => (
                            <TableRow key={i.name}>
                                <TableCell className="font-mono">{i.name}</TableCell>
                                <TableCell className="font-mono text-text-secondary">{i.mac || t("host:info.none")}</TableCell>
                                <TableCell className="font-mono text-text-secondary">{i.addrs?.join(", ") || t("host:info.none")}</TableCell>
                                <TableCell className="text-text-secondary">{i.is_up ? t("host:info.up") : t("host:info.down")}</TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            </Card>
        </Section>
    );
}

function Storage({ sysInfo }: { sysInfo: HostSysInfo | null }) {
    const t = useT();
    if (!sysInfo?.disks?.length) return null;
    return (
        <Section title={t("host:info.storage")}>
            <Card flush>
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>{t("host:info.table.mount")}</TableHead>
                            <TableHead>{t("host:info.table.device")}</TableHead>
                            <TableHead>{t("host:info.table.filesystem")}</TableHead>
                            <TableHead>{t("host:info.table.used")}</TableHead>
                            <TableHead>{t("host:info.table.usage")}</TableHead>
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
                                            value={diskPercent(d)}
                                            width={160}
                                            label={t("host:info.usageOf", { mount: d.mountpoint ?? "" })}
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
    const t = useT();
    if (!sysInfo?.users?.length) return null;
    return (
        <Section title={t("host:info.loggedIn")}>
            <Card flush>
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>{t("host:info.table.user")}</TableHead>
                            <TableHead>{t("host:info.table.terminal")}</TableHead>
                            <TableHead>{t("host:info.table.from")}</TableHead>
                            <TableHead>{t("host:info.table.since")}</TableHead>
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
    const t = useT();
    const bios = [sysInfo?.bios_vendor || host.bios_vendor, sysInfo?.bios_version || host.bios_version];
    const gpus = sysInfo?.gpus ?? [];
    return (
        <DetailsRow title={t("host:info.hardware")} about={t("host:info.hardwareAbout")}>
            <DataList
                items={[
                    { label: t("host:info.label.containerRuntime"), value: mono(sysInfo?.container_runtime) },
                    { label: t("host:info.label.chassis"), value: sysInfo?.chassis_type || host.chassis_type },
                    { label: t("host:info.label.bios"), value: bios.filter(Boolean).join(" ") || undefined },
                    ...(gpus.length === 0 ? [{ label: "GPU", value: host.gpu_summary }] : []),
                    ...gpus.map((g, i) => ({
                        label: gpus.length > 1 ? `GPU ${i + 1}` : "GPU",
                        value: [
                            [g.vendor, g.model].filter(Boolean).join(" "),
                            g.driver && t("host:info.driver", { driver: `${g.driver} ${g.driver_version ?? ""}`.trim() }),
                            g.vram_total_bytes && `${formatBytes(g.vram_used_bytes)} / ${formatBytes(g.vram_total_bytes)}`,
                            g.utilization_pct && t("host:info.busy", { n: Math.round(g.utilization_pct) }),
                        ]
                            .filter(Boolean)
                            .join(t("common:comma")),
                    })),
                ]}
            />
        </DetailsRow>
    );
}

function AgentDetails({ host, sysInfo }: { host: Host; sysInfo: HostSysInfo | null }) {
    const t = useT();
    return (
        <DetailsRow title={t("host:info.agent")} about={t("host:info.agentAbout")}>
            <div className="grid gap-x-10 gap-y-6 md:grid-cols-2">
                <DataList
                    items={[
                        { label: t("host:info.label.agentID"), value: mono(host.agent_id) },
                        { label: t("host:info.label.fingerprint"), value: mono(host.fingerprint) },
                        { label: t("host:info.label.buildCommit"), value: mono(host.build_commit || sysInfo?.build_commit) },
                        { label: t("host:info.label.buildDate"), value: mono(host.build_date || sysInfo?.build_date) },
                        { label: t("host:info.label.protocolVersion"), value: host.protocol_version ?? sysInfo?.protocol_version },
                        { label: t("host:info.label.approval"), value: word("common:approval", host.approval_status) },
                    ]}
                />
                {!host.look_only && <ControlProof projectID={host.project_id} hostID={host.id} />}
            </div>
        </DetailsRow>
    );
}
