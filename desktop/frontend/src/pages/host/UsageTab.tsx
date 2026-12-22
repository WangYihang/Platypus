import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { Link } from "react-router-dom";

import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import ViewTabs from "@/components/ViewTabs";
import TimeChart from "@/components/charts/TimeChart";
import { FORMAT, type Series, type Unit } from "@/components/charts/timeSeries";
import { Alert } from "@/components/ui/alert";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref } from "@/layout/nav";
import { palette } from "@/layout/theme";
import { type HostMetrics, type HostMetricsPoint, type MetricsValue, type ServiceUsage, getHostMetrics } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import { useHostContext } from "./HostContext";
import OutOfMemory from "./OutOfMemory";

const HOUR = 3600;
const RANGES = [
    { value: "1h", label: "1 hour", seconds: HOUR },
    { value: "24h", label: "24 hours", seconds: 24 * HOUR },
    { value: "7d", label: "7 days", seconds: 7 * 24 * HOUR },
    { value: "30d", label: "30 days", seconds: 30 * 24 * HOUR },
] as const;
type Range = (typeof RANGES)[number]["value"];

// A host is recorded once a minute.
const REFRESH_MS = 60_000;

type PointSeries = Series<HostMetricsPoint>;

const PRESSURE = "Waiting for";

const series = (name: string, of: (p: HostMetricsPoint) => MetricsValue | undefined): PointSeries => ({
    name,
    value: (p) => of(p)?.avg,
    max: (p) => of(p)?.max,
});

interface Chart {
    title: string;
    unit: Unit;
    series: readonly PointSeries[];
    // What the services of a busy minute are ordered by.
    services?: "cpu" | "memory";
}

const CHARTS: readonly Chart[] = [
    { title: "CPU", unit: "percent", series: [series("CPU", (p) => p.cpu)], services: "cpu" },
    { title: "Memory", unit: "percent", series: [series("Memory", (p) => p.memory), series("Swap", (p) => p.swap)], services: "memory" },
    {
        title: PRESSURE,
        unit: "percent",
        series: [series("CPU", (p) => p.cpu_pressure), series("Memory", (p) => p.memory_pressure), series("Disk", (p) => p.io_pressure)],
    },
    { title: "Load, 1 minute", unit: "number", series: [series("Load", (p) => p.load)] },
    { title: "Network", unit: "rate", series: [series("Received", (p) => p.receive), series("Sent", (p) => p.transmit)] },
];

// UsageTab is what the host used over time (#553).
export default function UsageTab({ active }: { active: boolean }) {
    const { host, hostID } = useHostContext();
    const [range, setRange] = useState<Range>("24h");
    const query = useQuery({
        queryKey: qk.hostMetrics(host.project_id, hostID, range),
        queryFn: () => getHostMetrics(host.project_id, hostID, RANGES.find((r) => r.value === range)!.seconds),
        refetchInterval: REFRESH_MS,
        enabled: active,
        placeholderData: keepPreviousData,
    });
    const data = query.data;
    if (!data) return <StateView state="loading" what="the usage" error={query.error} onRetry={query.refetch} />;
    return (
        <div className="flex flex-col gap-7">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <ViewTabs value={range} onChange={setRange} options={RANGES} data-testid="usage-range" />
                <span className="text-xs text-text-secondary">Line: average. Shade: up to the maximum.</span>
            </div>
            <InlineError error={query.error} what="Could not load newer usage" onRetry={query.refetch} />
            <NotRecording data={data} />
            {host.machine_type === "container" && (
                <Alert>In a container, CPU, memory and load are those of the whole machine.</Alert>
            )}
            {data.points.length > 0 ? (
                <Charts data={data} />
            ) : (
                <StateView state="empty" title="No usage recorded" description="There is nothing from this time." />
            )}
            <OutOfMemory kills={data.oom_kills} />
        </div>
    );
}

// NotRecording says why nothing new comes in.
function NotRecording({ data }: { data: HostMetrics }): ReactNode {
    const project = useCurrentProject();
    const { hostID } = useHostContext();
    if (!data.recording) {
        return <Alert title="Recording is off">An admin switched it off for this host, its project or the server.</Alert>;
    }
    if (data.supported) return null;
    return (
        <Alert tone="warning" title="Recording usage needs a newer agent">
            Upgrade it on{" "}
            <Link className="text-info hover:underline" to={hostHref(project.slug, hostID, "info")}>
                Info
            </Link>
            .
        </Alert>
    );
}

function Charts({ data }: { data: HostMetrics }) {
    const { host } = useHostContext();
    const { points, since, until, step_seconds: step } = data;
    const time = { points, since, until, step };
    // A chart of something the host never reports is left out.
    const has = (s: PointSeries) => points.some((p) => s.value(p) !== undefined);
    const charts = CHARTS.map((c) => ({ ...c, series: c.series.filter(has) })).filter((c) => c.series.length > 0);
    return (
        <div className="grid gap-x-10 gap-y-7 lg:grid-cols-2">
            {charts.map(({ services, ...c }) => (
                <Section key={c.title} title={c.title} aside={c.title === PRESSURE && "Share of the time something had to wait"}>
                    <TimeChart
                        {...c}
                        {...time}
                        marks={c.title === "Memory" ? { label: "Process ended", at: data.oom_kills.map((k) => k.at) } : undefined}
                        detail={services && ((p: HostMetricsPoint) => <Services key={p.at} all={p.services} by={services} />)}
                    />
                </Section>
            ))}
            <Disks {...time} />
            {host.os === "linux" && !charts.some((c) => c.title === PRESSURE) && (
                <p className="text-xs text-text-secondary">
                    This host does not say what it waits for: its agent is older, or its kernel has that switched off (<Mono>psi=1</Mono> turns it on).
                </p>
            )}
        </div>
    );
}

const TOP = 5;

// Services are what used most in a busy minute, in a chart's tooltip.
function Services({ all = [], by }: { all?: readonly ServiceUsage[]; by: "cpu" | "memory" }) {
    const top = all
        .filter((s) => s[by] > 0)
        .sort((a, b) => b[by] - a[by])
        .slice(0, TOP);
    if (top.length === 0) return null;
    return (
        <div className="mt-1 grid gap-1">
            <span className="text-text-secondary">Used most</span>
            {top.map((s) => (
                <span key={`${s.name} ${s.container}`} className="flex gap-1.5 tabular-nums">
                    <span className="w-9 text-right">{FORMAT.percent(s[by])}</span>
                    <Mono>{s.name}</Mono>
                </span>
            ))}
        </div>
    );
}

// Disks draws the fullest file systems, and names the others.
function Disks(time: { points: readonly HostMetricsPoint[]; since: number; until: number; step: number }) {
    const last: Record<string, number> = {};
    for (const p of time.points) Object.assign(last, p.disks);
    const mounts = Object.entries(last).sort((a, b) => b[1] - a[1]);
    if (mounts.length === 0) return null;
    const drawn = mounts.slice(0, palette.chart.length);
    const others = mounts.slice(palette.chart.length);
    return (
        <Section title="Disks">
            <TimeChart title="Disks" unit="percent" mono series={drawn.map(([m]): PointSeries => ({ name: m, value: (p) => p.disks?.[m] }))} {...time} />
            {others.length > 0 && (
                <p className="mt-2 text-xs text-text-secondary">
                    Less full:{" "}
                    {others.map(([m, used], i) => (
                        <span key={m}>
                            {i > 0 && ", "}
                            <Mono>{m}</Mono> {FORMAT.percent(used)}
                        </span>
                    ))}
                </p>
            )}
        </Section>
    );
}
