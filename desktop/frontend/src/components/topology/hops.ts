import { type HostTree, SERVER } from "./hostTree";
import { rttText } from "./quality";

/** How long one line takes, there and back. The server only measures the whole
 *  way to a host. Of a line that begins at a host, this is by how much the way
 *  to its other end is longer. */
export interface Hop {
    /** Where the line begins. */
    parent: string;
    ns: number;
    /** Another value, which is not certain yet, and since when. */
    next?: { ns: number; at: number };
}

/** The server measures each host every 20 s, at its own time: when a line in
 *  front becomes slow, that shows at one host behind it before the other. */
const STEADY_MS = 25_000;
/** Two ways measured one after the other may differ by this for no reason. */
const NOISE_NS = 5e6;

const alike = (a: number, b: number) => Math.abs(a - b) <= Math.max(2 * NOISE_NS, 0.3 * Math.max(a, b));

/** "12 ms", or "≈ 230 ms" for a difference, which below the noise is only "<5 ms". */
export const hopText = (ns: number, isDifference: boolean) => (!isDifference ? rttText(ns)! : ns < NOISE_NS ? `<${rttText(NOISE_NS)}` : `≈ ${rttText(ns)}`);

/** The time of the line to each host, as far as it is known. */
export function hopsOf({ hosts }: Pick<HostTree, "hosts">, before: ReadonlyMap<string, Hop> | undefined, now: number): Map<string, Hop> {
    const whole = new Map(hosts.flatMap((h) => (h.state === "online" && h.link?.rtt_ns ? [[h.id, h.link.rtt_ns] as const] : [])));
    const out = new Map<string, Hop>();
    for (const { id, parent, link } of hosts) {
        const all = whole.get(id);
        if (all === undefined || link?.through_another) continue;
        if (parent === SERVER) {
            out.set(id, { parent, ns: all });
            continue;
        }
        const first = whole.get(parent);
        const ns = first === undefined || all < first - NOISE_NS ? undefined : Math.max(all - first, 1);
        const last = before?.get(id);
        const hop = hopAfter(last?.parent === parent ? last : undefined, parent, ns, now);
        if (hop) out.set(id, hop);
    }
    return out;
}

/** The line now, with the new difference, if there is one, and what it was. */
function hopAfter(last: Hop | undefined, parent: string, ns: number | undefined, now: number): Hop | undefined {
    if (ns === undefined) return last && { parent, ns: last.ns };
    if (!last || alike(last.ns, ns)) return { parent, ns };
    const next = last.next && alike(last.next.ns, ns) ? last.next : { ns, at: now };
    return now - next.at >= STEADY_MS ? { parent, ns } : { ...last, next };
}
