import { keepPreviousData, useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import ViewTabs from "@/components/ViewTabs";
import TimeChart from "@/components/charts/TimeChart";
import { FORMAT, type Series, type Unit } from "@/components/charts/timeSeries";
import { Alert } from "@/components/ui/alert";
import { usePairState } from "@/hosttabs/pair";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref } from "@/layout/nav";
import { palette } from "@/layout/theme";
import { type DiskForecast, type HostMetrics, type HostMetricsPoint, type MetricsValue, type ServiceUsage, getHostMetrics } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { systemOf } from "@/lib/hostSystem";

import DiskForecastLine from "./DiskForecastLine";
import { useHostContext } from "./HostContext";
import OutOfMemory from "./OutOfMemory";
import { type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const HOUR = 3600;
const RANGES = [
    { value: "1h", seconds: HOUR },
    { value: "24h", seconds: 24 * HOUR },
    { value: "7d", seconds: 7 * 24 * HOUR },
    { value: "30d", seconds: 30 * 24 * HOUR },
] as const;
type Range = (typeof RANGES)[number]["value"];

// A host is recorded once a minute.
const REFRESH_MS = 60_000;

type PointSeries = Series<HostMetricsPoint>;


const series = (name: string, of: (p: HostMetricsPoint) => MetricsValue | undefined): PointSeries => ({
    name,
    value: (p) => of(p)?.avg,
    max: (p) => of(p)?.max,
});

interface Chart {
    id: "cpu" | "memory" | "pressure" | "load" | "network";
    title: string;
    unit: Unit;
    series: readonly PointSeries[];
    // What the services of a busy minute are ordered by.
    services?: "cpu" | "memory";
}

function allCharts(t: T, os?: string): Chart[] {
    const [cpu, memory] = [t("host:usage.cpu"), t("host:usage.memory")];
    return [
        { id: "cpu", title: cpu, unit: "percent", series: [series(cpu, (p) => p.cpu)], services: "cpu" },
        {
            id: "memory",
            title: memory,
            unit: "percent",
            series: [series(memory, (p) => p.memory), series(t(systemOf(os).posix ? "host:usage.swap" : "host:usage.pageFile"), (p) => p.swap)],
            services: "memory",
        },
        {
            id: "pressure",
            title: t("host:usage.pressure"),
            unit: "percent",
            series: [
                series(cpu, (p) => p.cpu_pressure),
                series(memory, (p) => p.memory_pressure),
                series(t("host:usage.disk"), (p) => p.io_pressure),
            ],
        },
        { id: "load", title: t("host:usage.load1"), unit: "number", series: [series(t("host:usage.load"), (p) => p.load)] },
        {
            id: "network",
            title: t("host:usage.network"),
            unit: "rate",
            series: [series(t("host:usage.received"), (p) => p.receive), series(t("host:usage.sent"), (p) => p.transmit)],
        },
    ];
}

// UsageTab is what the host used over time (#553).
export default function UsageTab({ active }: { active: boolean }) {
    const t = useT();
    const { host, hostID } = useHostContext();
    const [range, setRange] = usePairState<Range>("usage.range", "24h");
    const query = useQuery({
        queryKey: qk.hostMetrics(host.project_id, hostID, range),
        queryFn: () => getHostMetrics(host.project_id, hostID, RANGES.find((r) => r.value === range)!.seconds),
        refetchInterval: REFRESH_MS,
        enabled: active,
        placeholderData: keepPreviousData,
    });
    const data = query.data;
    if (!data) return <StateView state="loading" what={t("host:usage.this")} error={query.error} onRetry={query.refetch} />;
    return (
        <div className="flex flex-col gap-7">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <ViewTabs value={range} onChange={setRange} options={RANGES.map(({ value }) => ({ value, label: t(`host:usage.range.${value}`) }))} data-testid="usage-range" />
                <span className="text-xs text-text-secondary">{t("host:usage.legend")}</span>
            </div>
            <InlineError error={query.error} what={t("host:usage.failed")} onRetry={query.refetch} />
            <NotRecording data={data} />
            {host.machine_type === "container" && (
                <Alert>{t("host:usage.inContainer")}</Alert>
            )}
            {data.points.length > 0 ? (
                <Charts data={data} />
            ) : (
                <StateView state="empty" title={t("host:usage.none")} description={t("host:usage.noneWhy")} />
            )}
            <OutOfMemory kills={data.oom_kills} />
        </div>
    );
}

// NotRecording says why nothing new comes in.
function NotRecording({ data }: { data: HostMetrics }): ReactNode {
    const t = useT();
    const project = useCurrentProject();
    const { hostID } = useHostContext();
    if (!data.recording) {
        return <Alert title={t("host:usage.off")}>{t("host:usage.offWhy")}</Alert>;
    }
    if (data.supported) return null;
    return (
        <Alert tone="warning" title={t("host:usage.oldAgent")}>
            <Trans
                k="host:usage.oldAgentFix"
                parts={{ info: <Link className="text-info hover:underline" to={hostHref(project.slug, hostID, "info")} /> }}
            />
        </Alert>
    );
}

function Charts({ data }: { data: HostMetrics }) {
    const t = useT();
    const { host } = useHostContext();
    const { points, since, until, step_seconds: step } = data;
    const time = { points, since, until, step };
    // A chart of something the host never reports is left out.
    const has = (s: PointSeries) => points.some((p) => s.value(p) !== undefined);
    const charts = allCharts(t, host.os).map((c) => ({ ...c, series: c.series.filter(has) })).filter((c) => c.series.length > 0);
    return (
        <div className="grid gap-x-10 gap-y-7 @min-[792px]:grid-cols-2">
            {charts.map(({ id, services, ...c }) => (
                <Section key={id} title={c.title} aside={id === "pressure" && t("host:usage.pressureHint")}>
                    <TimeChart
                        {...c}
                        {...time}
                        marks={id === "memory" ? { label: t("host:usage.ended"), at: data.oom_kills.map((k) => k.at) } : undefined}
                        detail={services && ((p: HostMetricsPoint) => <Services key={p.at} all={p.services} by={services} />)}
                    />
                </Section>
            ))}
            <Disks {...time} forecasts={data.disk_forecasts} />
            {systemOf(host.os).linux && !charts.some((c) => c.id === "pressure") && (
                <p className="text-xs text-text-secondary">
                    <Trans k="host:usage.noPressure" parts={{ code: <Mono /> }} />
                </p>
            )}
        </div>
    );
}

const TOP = 5;

// Services are what used most in a busy minute, in a chart's tooltip.
function Services({ all = [], by }: { all?: readonly ServiceUsage[]; by: "cpu" | "memory" }) {
    const t = useT();
    const top = all
        .filter((s) => s[by] > 0)
        .sort((a, b) => b[by] - a[by])
        .slice(0, TOP);
    if (top.length === 0) return null;
    return (
        <div className="mt-1 grid gap-1">
            <span className="text-text-secondary">{t("host:usage.usedMost")}</span>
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
// An older server sends no forecasts.
function Disks({ forecasts = [], ...time }: { points: readonly HostMetricsPoint[]; since: number; until: number; step: number; forecasts?: readonly DiskForecast[] }) {
    const t = useT();
    const last: Record<string, number> = {};
    for (const p of time.points) Object.assign(last, p.disks);
    const mounts = Object.entries(last).sort((a, b) => b[1] - a[1]);
    if (mounts.length === 0) return null;
    const drawn = mounts.slice(0, palette.chart.length);
    const others = mounts.slice(palette.chart.length);
    return (
        <Section title={t("host:usage.disks")}>
            <TimeChart title={t("host:usage.disks")} unit="percent" mono series={drawn.map(([m]): PointSeries => ({ name: m, value: (p) => p.disks?.[m] }))} {...time} />
            {forecasts.length > 0 && (
                <div className="mt-2 flex flex-col gap-1">
                    {forecasts.map((f) => (
                        <DiskForecastLine key={f.mountpoint} of={f} />
                    ))}
                </div>
            )}
            {others.length > 0 && (
                <p className="mt-2 text-xs text-text-secondary">
                    {t("host:usage.lessFull")}
                    {others.map(([m, used], i) => (
                        <span key={m}>
                            {i > 0 && t("common:comma")}
                            <Mono>{m}</Mono> {FORMAT.percent(used)}
                        </span>
                    ))}
                </p>
            )}
        </Section>
    );
}
