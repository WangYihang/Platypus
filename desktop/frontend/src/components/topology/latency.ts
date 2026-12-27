import { palette } from "@/layout/theme";

/** The colours of a line by how long it takes, in ms: exact at these, mixed
 *  between them. A server on another continent, at 200 ms, is no fault. */
const STEPS = [
    [50, palette.latency[0]],
    [150, palette.latency[1]],
    [300, palette.latency[2]],
    [400, palette.latency[3]],
] as const;

/** One colour of each step, for the legend. */
export const LATENCIES = STEPS.map(([ms, color], i) => ({ color, text: `${i === 0 ? "<" : i === STEPS.length - 1 ? ">" : ""}${ms}` }));

/** Below this a line is in the quiet colour and needs no number. */
export const isQuick = (ns: number | undefined) => (ns ?? 0) < STEPS[0][0] * 1e6;

export function latencyColor(ns: number): string {
    const ms = ns / 1e6;
    const next = STEPS.findIndex(([at]) => ms < at);
    if (next < 0) return STEPS.at(-1)![1];
    if (next === 0) return STEPS[0][1];
    const [[from, a], [to, b]] = [STEPS[next - 1]!, STEPS[next]!];
    const part = Math.round(((ms - from) / (to - from)) * 100);
    // i18n-ignore: a colour in CSS
    return part === 0 ? a : `color-mix(in oklab, ${b} ${part}%, ${a})`;
}
