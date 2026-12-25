import { type ComponentProps, type ReactNode, useContext } from "react";
import { Area, CartesianGrid, ComposedChart, Line, ReferenceLine, Tooltip, XAxis, YAxis } from "recharts";

import Mono from "@/components/Mono";
import { PairContext, usePairMax } from "@/hosttabs/pair";
import { font, palette } from "@/layout/theme";

import ChartContainer from "./ChartContainer";
import { FORMAT, type Row, type Series, type Unit, chartRows, timeLabel, timeTicks, valueTicks } from "./timeSeries";
import { locale, useT } from "@/i18n";

interface Props<P> {
    title: string;
    unit: Unit;
    // At most as many as palette.chart.
    series: readonly Series<P>[];
    points: readonly P[];
    // The time shown, and what one point stands for, in seconds.
    since: number;
    until: number;
    step: number;
    // The names are mount points and the like.
    mono?: boolean;
    // Moments to mark, and what happened then.
    marks?: { label: string; at: readonly number[] };
    // More about a point, shown under its values.
    detail?: (p: P) => ReactNode;
}

const DAY = 86_400;

// TimeChart draws values over time as lines, broken where nothing was
// recorded, with their maximum as a shade.
export default function TimeChart<P extends { at: number }>({ title, unit, series, points, since, until, step, mono, marks, detail }: Props<P>) {
    const t = useT();
    const format = FORMAT[unit];
    const rows = chartRows(points, series, step);
    const highest = Math.max(0, ...points.flatMap((p) => series.map((s) => s.max?.(p) ?? s.value(p) ?? 0)));
    // Two hosts side by side have the same scale, and the pointer marks the time on both.
    const ticks = valueTicks(unit, usePairMax(`chart ${title}`, highest));
    const paired = useContext(PairContext) !== null;
    const long = until - since > 2 * DAY;
    const last = series.map((s) => points.map((p) => s.value(p)).findLast((v) => v !== undefined));
    const Name = mono ? Mono : "span";
    const summary = series.map((s, i) => t("common:chart.last", { name: s.name, value: last[i] === undefined ? t("common:chart.unknown") : format(last[i]) }));
    return (
        <figure aria-label={t("common:chart.summary", { title, last: summary.join(t("common:comma")), highest: format(highest) })} className="m-0 min-w-0">
            <figcaption className="mb-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-text-secondary">
                {series.map((s, i) => (
                    <span key={s.name} className="flex min-w-0 items-center gap-1.5">
                        <Swatch index={i} />
                        <Name className="truncate">{s.name}</Name>
                        {last[i] !== undefined && <span className="text-text-primary tabular-nums">{format(last[i])}</span>}
                    </span>
                ))}
                {!!marks?.at.length && (
                    <span className="flex items-center gap-1.5">
                        <span aria-hidden className="h-3 w-0.5 shrink-0 rounded-full bg-danger" />
                        {marks.label}
                    </span>
                )}
            </figcaption>
            <ChartContainer height={180}>
                <ComposedChart data={rows} syncId={paired ? title : undefined} syncMethod={nearest} margin={{ top: 6, right: 8, bottom: 0, left: 0 }}>
                    <CartesianGrid vertical={false} stroke={palette.border} />
                    <XAxis
                        dataKey="t"
                        type="number"
                        domain={[since, until]}
                        allowDataOverflow
                        ticks={timeTicks(since, until)}
                        tickFormatter={(t: number) => timeLabel(t, long)}
                        tick={TICK}
                        tickLine={false}
                        axisLine={{ stroke: palette.borderStrong }}
                        minTickGap={16}
                    />
                    <YAxis
                        width={unit === "rate" ? 72 : 44}
                        domain={[0, Math.max(...ticks)]}
                        ticks={ticks}
                        tickFormatter={format}
                        tick={TICK}
                        tickLine={false}
                        axisLine={false}
                    />
                    <Tooltip
                        isAnimationActive={false}
                        cursor={{ stroke: palette.borderStrong }}
                        content={({ active, label }) =>
                            active && (
                                <Readings row={rows.find((r) => r.t === label)} series={series} format={format}>
                                    {detail && points.filter((p) => p.at === label).map(detail)}
                                </Readings>
                            )
                        }
                    />
                    {marks?.at.map((at, i) => (
                        <ReferenceLine key={i} x={at} stroke={palette.danger} />
                    ))}
                    {series.map((s, i) => (
                        <Area
                            key={`${s.name}-max`}
                            dataKey={`r${i}`}
                            stroke="none"
                            fill={palette.chart[i]}
                            fillOpacity={0.22}
                            activeDot={false}
                            isAnimationActive={false}
                        />
                    ))}
                    {series.map((s, i) => (
                        <Line
                            key={s.name}
                            dataKey={`v${i}`}
                            stroke={palette.chart[i]}
                            strokeWidth={2}
                            dot={(p: { index: number; cx?: number; cy?: number }) => <Lone key={p.index} rows={rows} series={i} {...p} />}
                            isAnimationActive={false}
                        />
                    ))}
                </ComposedChart>
            </ChartContainer>
        </figure>
    );
}

/** The point of the other chart that is nearest in time: hosts record at moments of their own. */
const nearest: Exclude<ComponentProps<typeof ComposedChart>["syncMethod"], string | undefined> = (ticks, { activeLabel }) => {
    const away = ticks.map((tick) => Math.abs(Number(tick.value) - Number(activeLabel)));
    return away.indexOf(Math.min(...away));
};

const TICK = { fill: palette.textMuted, fontSize: font.size.xs };

const Swatch = ({ index }: { index: number }) => (
    <span aria-hidden className="h-0.5 w-3 shrink-0 rounded-full" style={{ background: palette.chart[index] }} />
);

// Lone is a dot for a point between two gaps, which has no line.
function Lone({ rows, series, index, cx, cy }: { rows: readonly Row[]; series: number; index: number; cx?: number; cy?: number }) {
    const has = (n: number) => typeof rows[n]?.[`v${series}`] === "number";
    if (!has(index) || has(index - 1) || has(index + 1)) return null;
    return <circle cx={cx} cy={cy} r={2} fill={palette.chart[series]} />;
}

interface ReadingsProps<P> {
    row?: Row;
    series: readonly Series<P>[];
    format: (v: number) => string;
    children?: ReactNode;
}

function Readings<P>({ row, series, format, children }: ReadingsProps<P>) {
    const t = useT();
    if (!row) return null;
    const shown = series.flatMap((s, i) => {
        const value = row[`v${i}`];
        const range = row[`r${i}`];
        return typeof value === "number" ? [{ name: s.name, index: i, value, max: Array.isArray(range) ? range[1] : undefined }] : [];
    });
    return (
        <div className="grid gap-1 rounded-md border border-border-strong bg-surface px-3 py-2 text-xs">
            <span className="text-text-secondary">
                {new Date(row.t * 1000).toLocaleString(locale("en-GB"), { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })}
            </span>
            {shown.length === 0 && <span>{t("common:chart.nothing")}</span>}
            {shown.map((s) => (
                <span key={s.name} className="flex items-center gap-1.5 text-text-primary tabular-nums">
                    <Swatch index={s.index} />
                    {format(s.value)}
                    <span className="text-text-secondary">
                        {s.name}
                        {s.max !== undefined && t("common:chart.atMost", { value: format(s.max) })}
                    </span>
                </span>
            ))}
            {children}
        </div>
    );
}
