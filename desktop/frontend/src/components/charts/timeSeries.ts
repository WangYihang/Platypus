import { locale } from "@/i18n";
import { formatBytes } from "@/pages/host/format";

// One series of a TimeChart. With max, a shade reaches from the value up to
// it.
export interface Series<P> {
    name: string;
    value: (p: P) => number | undefined;
    max?: (p: P) => number | undefined;
}

export type Unit = "percent" | "number" | "rate";

export const FORMAT: Record<Unit, (v: number) => string> = {
    percent: (v) => `${v < 10 ? Number(v.toFixed(1)) : Math.round(v)}%`,
    number: (v) => String(Number(v.toFixed(2))),
    // Below a byte a second there is nothing to say.
    rate: (v) => (v < 1 ? "0 B/s" : `${formatBytes(v).replace(/\.0+ /, " ")}/s`),
};

// A row of the chart: v0, v1, … are the values and r0, r1, … the shades.
export type Row = { t: number } & Record<string, number | [number, number] | null>;

// chartRows are the points as the chart draws them. Where points are
// further apart than a step, nothing was recorded: an empty row breaks the
// lines there.
export function chartRows<P extends { at: number }>(points: readonly P[], series: readonly Series<P>[], step: number): Row[] {
    const empty = Object.fromEntries(series.flatMap((_, i) => [[`v${i}`, null], [`r${i}`, null]]));
    return points.flatMap((p, n) => {
        const row: Row = { ...empty, t: p.at };
        series.forEach((s, i) => {
            const value = s.value(p);
            const max = s.max?.(p);
            if (value !== undefined) row[`v${i}`] = value;
            if (value !== undefined && max !== undefined) row[`r${i}`] = [value, max];
        });
        const before = points[n - 1]?.at;
        return before !== undefined && p.at - before > step ? [{ ...empty, t: before + step }, row] : [row];
    });
}

const STEPS = [0.25, 0.5, 1, 2, 5, 10, 25, 50, 100, 250];

// valueTicks are five round marks from 0 up to at least max.
export function valueTicks(unit: Unit, max: number): number[] {
    if (unit === "percent") return [0, 25, 50, 75, 100];
    // Bytes are round in powers of 1024.
    const scale = unit === "rate" ? 1024 ** Math.max(0, Math.floor(Math.log(Math.max(max, 1)) / Math.log(1024))) : 1;
    const step = STEPS.find((s) => (unit !== "rate" || scale > 1 || s >= 1) && s * 4 * scale >= max) ?? Math.ceil(max / scale / 4);
    return [0, 1, 2, 3, 4].map((i) => i * step * scale);
}

const MIN = 60;
const DAY = 86_400;
const TIME_STEPS = [10 * MIN, 30 * MIN, 60 * MIN, 4 * 60 * MIN, DAY, 5 * DAY, 15 * DAY];

// timeTicks are marks at round local times, at most about seven.
export function timeTicks(since: number, until: number): number[] {
    const step = TIME_STEPS.find((s) => (until - since) / s <= 7) ?? 30 * DAY;
    const zone = new Date(since * 1000).getTimezoneOffset() * MIN;
    const ticks: number[] = [];
    for (let t = Math.ceil((since - zone) / step) * step + zone; t <= until; t += step) ticks.push(t);
    return ticks;
}

// timeLabel is a mark's text: the time of day, or the day on a long axis.
export function timeLabel(at: number, long: boolean): string {
    const d = new Date(at * 1000);
    return long
        ? d.toLocaleDateString(locale("en-GB"), { day: "numeric", month: "short" })
        : d.toLocaleTimeString(locale("en-GB"), { hour: "2-digit", minute: "2-digit" });
}
