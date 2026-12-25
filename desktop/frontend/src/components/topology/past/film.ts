import type { Item } from "./items";

/** A part of a film: for ms it goes from one time to another. */
export interface Step {
    ms: number;
    from: number;
    to: number;
    /** How much time without a change is left out. */
    skips?: number;
}

/** What is skipped in less than this is not worth a word. */
const SAID_MS = 60_000;

/** A film from t to end: each entry slowly, and the time between in a moment. */
export function filmOf(items: readonly Item[], t: number, end: number): Step[] {
    const steps: Step[] = [{ ms: 600, from: t, to: t }];
    let at = t;
    for (const { from, to, kind } of items) {
        if (to <= at || from > end) continue;
        if (from > at) {
            steps.push({ ms: 500, from: at, to: from, ...(from - at > SAID_MS && { skips: from - at }) });
            at = from;
        }
        // Not all of a long one: 1.5 to 8 seconds.
        if (to > at) steps.push({ ms: Math.min(8000, Math.max(1500, (to - at) / 2)), from: at, to });
        steps.push({ ms: kind === "lost" ? 1500 : 1000, from: to, to });
        at = to;
    }
    return steps;
}

/** The time of a film ms after its start; without a step, it is over. still:
 *  it stands at the beginning of each step. */
export function timeIn(steps: readonly Step[], ms: number, still: boolean): { t: number; step?: Step } {
    let left = ms;
    for (const step of steps) {
        if (left < step.ms) return { t: step.from + (step.to - step.from) * (still ? 0 : Math.max(0, left) / step.ms), step };
        left -= step.ms;
    }
    return { t: steps.at(-1)!.to };
}
