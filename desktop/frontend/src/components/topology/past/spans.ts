const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

export type Span = "minute" | "hour" | "day" | "week" | "month" | "quarter";

/** From the shortest on. step: between two times on the bar; small: what an
 *  arrow key with Shift moves. */
export const SPANS: Record<Span, { ms: number; step: number; small: number }> = {
    minute: { ms: MINUTE, step: MINUTE / 6, small: 1000 },
    hour: { ms: HOUR, step: 10 * MINUTE, small: MINUTE },
    day: { ms: DAY, step: 3 * HOUR, small: 10 * MINUTE },
    week: { ms: 7 * DAY, step: DAY, small: HOUR },
    month: { ms: 30 * DAY, step: 5 * DAY, small: 4 * HOUR },
    // Closed links are kept so long, if the server keeps its default.
    quarter: { ms: 90 * DAY, step: 15 * DAY, small: 12 * HOUR },
};
export const ALL_SPANS = Object.keys(SPANS) as Span[];
export const shorter = (span: Span) => ALL_SPANS[Math.max(0, ALL_SPANS.indexOf(span) - 1)]!;

/** What the bar shows. */
export interface Window {
    from: number;
    to: number;
}

/** A window of the span with t in its middle, and not after now. */
export function windowAt(t: number, span: Span, now: number): Window {
    const { ms } = SPANS[span];
    const to = Math.min(now, t + ms / 2);
    return { from: to - ms, to };
}

/** The whole hours, days and so on in a window, by the clock here. */
export function ticksOf({ from, to }: Window, span: Span): number[] {
    const { step } = SPANS[span];
    const zone = new Date(from).getTimezoneOffset() * MINUTE;
    const out: number[] = [];
    for (let at = Math.ceil((from - zone) / step) * step + zone; at < to; at += step) out.push(at);
    return out;
}
