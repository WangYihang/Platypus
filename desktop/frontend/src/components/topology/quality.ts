/** From here on the way to a host is slow enough to notice in a terminal. */
const SLOW_NS = 200e6;

export const isSlow = (rttNs: number | undefined) => (rttNs ?? 0) >= SLOW_NS;

/** "12 ms", or nothing where it was not measured. */
export function rttText(rttNs: number | undefined): string | undefined {
    if (!rttNs) return undefined;
    return rttNs < 1e6 ? "<1 ms" : `${Math.round(rttNs / 1e6)} ms`;
}
