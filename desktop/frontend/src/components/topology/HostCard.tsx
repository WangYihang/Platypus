import { memo, type MouseEvent, type ReactNode } from "react";
import { Handle, type Node, type NodeProps, Position } from "@xyflow/react";
import { Link } from "react-router-dom";
import { Layers, Server } from "lucide-react";

import { OsIcon } from "@/components/OsName";
import StatusDot from "@/components/StatusDot";
import UsageBar from "@/components/UsageBar";
import { type T, useT } from "@/i18n";
import { hostHref, projectHref } from "@/layout/nav";
import { cn } from "@/lib/cn";
import { written } from "@/lib/nouns";
import { osName } from "@/lib/os";
import { fromNowPrecise, hostState } from "@/lib/time";
import { isHighUsage } from "@/lib/usage";

import { LOW, SMALL_WIDTH } from "./arrange";
import type { TreeHost } from "./hostTree";
import { isSlow, rttText, type Traffic, trafficText } from "./quality";

export type HostNode = Node<{ host: TreeHost; through?: string; traffic?: Traffic; slug: string; onOpen: (id: string) => void }, "host">;
export type ServerNode = Node<{ hosts: number; online: number }, "server">;
export type MoreNode = Node<{ hosts: number; online: number; high: number; slug: string }, "more">;

const LOOK =
    "flex size-full flex-col justify-center gap-0.5 rounded-lg border border-border bg-surface px-3 text-xs text-text-secondary";
const PRESSED =
    "outline-none transition-colors hover:border-border-strong hover:bg-surface-hover focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 motion-reduce:transition-none";

/** The library draws a line only between two of these. */
const ENDS = (
    <>
        <Handle type="target" position={Position.Top} isConnectable={false} className="invisible" />
        <Handle type="source" position={Position.Bottom} isConnectable={false} className="invisible" />
    </>
);

function Name({ icon, children }: { icon: ReactNode; children: ReactNode }) {
    return (
        <span className="flex min-w-0 items-center gap-2 text-sm font-medium text-text-primary">
            {icon}
            <span className="truncate">{children}</span>
        </span>
    );
}

interface ConnectionProps extends ReturnType<typeof hostState> {
    /** The latency, or since when it is offline. */
    more?: string;
    slow: boolean;
    rate?: string;
}

function Connection({ tone, label, more, slow, rate }: ConnectionProps) {
    return (
        <span className="flex items-center gap-2">
            <span className="flex size-3.5 shrink-0 items-center justify-center">
                <StatusDot tone={tone} />
            </span>
            {/* What has a latency is online: there is no room for all three. */}
            {!(rate && more) && <span className={more && "shrink-0"}>{label}</span>}
            <span className={cn("truncate tabular-nums", !rate && "ml-auto", slow && "text-warning")}>{more}</span>
            {rate && <span className="ml-auto shrink-0 text-text-primary tabular-nums">{rate}</span>}
        </span>
    );
}

interface Used {
    label: string;
    percent: number;
    text: string;
}

/** What a host that is online uses, as far as it is known; a disk only if it
 *  is nearly full. */
function usageOf(t: T, { state, machine }: TreeHost): Used[] {
    if (state !== "online" || !machine.usage) return [];
    const { cpu, memory, disk } = machine.usage;
    return [
        { label: t("topology:usage.cpu"), percent: cpu },
        { label: t("topology:usage.memory"), percent: memory },
        { label: t("topology:usage.disk"), percent: disk !== undefined && isHighUsage(disk) ? disk : undefined },
    ].flatMap(({ label, percent }) => (percent === undefined ? [] : [{ label, percent, text: `${Math.round(percent)}%` }]));
}

/** Its room stays when nothing is known. A narrow card has none for three:
 *  the least is left out. */
function Usage({ used, narrow }: { used: Used[]; narrow: boolean }) {
    const least = narrow && used.length === 3 ? Math.min(...used.map((u) => u.percent)) : -1;
    return (
        <span aria-hidden className="mt-1 flex h-5 gap-2 leading-3.5">
            {used
                .filter((u) => u.percent !== least)
                .map(({ label, percent, text }) => (
                    <span key={label} className="flex min-w-0 flex-1 flex-col justify-between">
                        <span className={cn("flex justify-between whitespace-nowrap tabular-nums", isHighUsage(percent) && "text-warning")}>
                            <span>{label}</span>
                            {text}
                        </span>
                        <UsageBar value={percent} width="100%" showText={false} style={{ width: "100%" }} />
                    </span>
                ))}
        </span>
    );
}

/** Not one that opens a link elsewhere. */
const isPlain = (e: MouseEvent) => e.button === 0 && !(e.metaKey || e.ctrlKey || e.shiftKey || e.altKey);

/** A host. It is a link to it; a plain click shows its details beside the
 *  graph instead. */
export const HostCard = memo(function HostCard({ data: { host, through, traffic, slug, onOpen }, width, height = LOW }: NodeProps<HostNode>) {
    const t = useT();
    const { id, name, state, machine, link } = host;
    const os = { ...machine.sys_info, os: machine.os };
    const { tone, label } = hostState(machine);
    const by = link?.through_another ? t("topology:graph.another") : through;
    const rtt = state === "online" ? link?.rtt_ns : undefined;
    const more = state === "offline" ? fromNowPrecise(machine.last_seen_at) : rttText(rtt);
    const rate = trafficText(traffic);
    const roomy = height > LOW;
    const usage = roomy ? usageOf(t, host) : [];
    const used = usage.map((u) => `${u.label} ${u.text}`);
    const spoken = [name, osName(os), label, more, rate, ...used, by && t("topology:graph.through", { host: by })];
    return (
        <>
            {ENDS}
            <Link
                to={hostHref(slug, id)}
                draggable={false}
                title={`${name} · ${osName(os)}`}
                aria-label={spoken.filter(Boolean).join(", ")}
                aria-haspopup="dialog"
                className={cn(LOOK, PRESSED, state === "offline" && "border-dashed bg-main")}
                onClick={(e) => {
                    if (!isPlain(e)) return;
                    e.preventDefault();
                    onOpen(id);
                }}
            >
                <Name icon={<OsIcon host={os} className="text-text-secondary" />}>
                    <span className={cn(state === "offline" && "text-text-secondary")}>{name}</span>
                </Name>
                <Connection tone={tone} label={label} more={more} slow={isSlow(rtt)} rate={rate} />
                {roomy && <Usage used={usage} narrow={width === SMALL_WIDTH} />}
            </Link>
        </>
    );
});

/** The server, which is not a host and cannot be opened. */
export const ServerCard = memo(function ServerCard({ data: { hosts, online } }: NodeProps<ServerNode>) {
    const t = useT();
    return (
        <>
            {ENDS}
            <div className={cn(LOOK, "border-border-strong")}>
                <Name icon={<Server aria-hidden className="size-3.5 shrink-0 text-info" />}>{t("topology:graph.server")}</Name>
                <span className="truncate pl-5.5">{t("topology:places.online", { online: written(online), all: written(hosts) })}</span>
            </div>
        </>
    );
});

/** The hosts there is no room for. It leads to the list of all. */
export const MoreCard = memo(function MoreCard({ data: { hosts, online, high, slug }, height = LOW }: NodeProps<MoreNode>) {
    const t = useT();
    return (
        <>
            {ENDS}
            <Link to={projectHref(slug, "hosts")} draggable={false} className={cn(LOOK, PRESSED)}>
                <Name icon={<Layers aria-hidden className="size-3.5 shrink-0 text-text-secondary" />}>
                    {t("topology:graph.more", { count: hosts, n: written(hosts) })}
                </Name>
                {/* A low card has room for one of both. */}
                {(high === 0 || height > LOW) && (
                    <span className="truncate pl-5.5">
                        {online === hosts ? t("topology:graph.allOnline") : t("topology:places.online", { online: written(online), all: written(hosts) })}
                    </span>
                )}
                {high > 0 && <span className="truncate pl-5.5 text-warning">{t("topology:graph.high", { count: high, n: written(high) })}</span>}
            </Link>
        </>
    );
});
