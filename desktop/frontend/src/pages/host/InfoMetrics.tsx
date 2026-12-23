import type { ReactNode } from "react";

import UsageBar from "@/components/UsageBar";
import type { Host, HostSysInfo } from "@/lib/api";
import { cn } from "@/lib/cn";
import { systemOf } from "@/lib/hostSystem";

import { formatBytes, renderUptime } from "./format";
import { reported } from "./reported";
import { locale, t } from "@/i18n";
import Trans from "@/i18n/Trans";

interface Metric {
    label: string;
    value: ReactNode;
    hint?: ReactNode;
    // Draws a bar.
    percent?: number;
    high?: boolean;
}

// From here a gauge reads as something to look at.
const HIGH_PERCENT = 80;

const gauge = (label: string, percent: number, hint?: ReactNode): Metric => ({
    label,
    value: `${Math.round(percent)}%`,
    hint,
    percent,
    high: percent >= HIGH_PERCENT,
});

// InfoMetrics is how the host is doing at a glance. What the agent has not
// reported is left out; an offline host may have none of it.
export default function InfoMetrics({ host, sysInfo }: { host: Host; sysInfo: HostSysInfo | null }) {
    const metrics = collect(host, sysInfo);
    if (metrics.length === 0) return null;
    return (
        <dl
            data-testid="host-metrics"
            className="grid grid-cols-2 gap-px overflow-hidden rounded-lg border border-border bg-border md:auto-cols-fr md:grid-flow-col md:grid-cols-none"
        >
            {metrics.map((m) => (
                <div key={m.label} className="flex min-w-0 flex-col gap-2 bg-main p-4 last:odd:col-span-full md:last:odd:col-auto">
                    <dt className="text-text-secondary">{m.label}</dt>
                    <dd className={cn("text-lg font-semibold tabular-nums", m.high && "text-warning")}>{m.value}</dd>
                    <dd className="flex h-1 items-center">
                        {m.percent !== undefined && (
                            <UsageBar value={m.percent} width="100%" showText={false} label={m.label} style={{ width: "100%" }} />
                        )}
                    </dd>
                    <dd className="truncate text-xs text-text-secondary">{m.hint}</dd>
                </div>
            ))}
        </dl>
    );
}

type Known = ReturnType<typeof reported>;

function cpu({ cpu_percent, num_cpu }: Known) {
    if (cpu_percent === undefined) return undefined;
    return gauge(t("host:usage.cpu"), cpu_percent, num_cpu && t("host:info.cores", { count: num_cpu }));
}

function memory({ mem_used, mem_total_bytes, mem_total = mem_total_bytes }: Known) {
    if (mem_used === undefined || !mem_total) return undefined;
    return gauge(t("host:usage.memory"), (mem_used / mem_total) * 100, `${formatBytes(mem_used)} / ${formatBytes(mem_total)}`);
}

// Windows has no load average; the agent can only make one up.
function load({ os, load1, load5, load15, num_cpu }: Known): Metric | undefined {
    if (load1 === undefined || !systemOf(os).posix) return undefined;
    return {
        label: t("host:info.load1"),
        value: load1.toFixed(2),
        hint: t("host:info.load", { five: load5?.toFixed(2) ?? "—", fifteen: load15?.toFixed(2) ?? "—" }),
        // More work than cores.
        high: load1 > (num_cpu || 1),
    };
}

function disk({ disks = [] }: Known) {
    const [fullest] = disks
        .filter((d) => d.total_bytes)
        .map((d) => ({ at: d.mountpoint, percent: ((d.used_bytes ?? 0) / (d.total_bytes ?? 1)) * 100 }))
        .sort((a, b) => b.percent - a.percent);
    if (!fullest) return undefined;
    return gauge(
        t("host:usage.disk"),
        fullest.percent,
        <Trans k="host:info.fullest" parts={{ mount: <span className="font-mono">{fullest.at}</span> }} />,
    );
}

function uptime({ uptime_seconds, boot_time_unix }: Known): Metric | undefined {
    const value = renderUptime(uptime_seconds, boot_time_unix);
    if (value === "—") return undefined;
    const booted =
        boot_time_unix && new Date(boot_time_unix * 1000).toLocaleDateString(locale(), { day: "numeric", month: "long" });
    return { label: t("host:info.uptime"), value, hint: booted ? t("host:info.booted", { day: booted }) : undefined };
}

function collect(host: Host, info: HostSysInfo | null): Metric[] {
    if (!info) return [];
    // A zero is a reading here, not an answer left out.
    const known = { ...reported(host, info), cpu_percent: info.cpu_percent, load1: info.load1, mem_used: info.mem_used };
    return [cpu(known), memory(known), load(known), disk(known), uptime(known)].filter((m) => m !== undefined);
}
