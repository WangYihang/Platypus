import { useEffect, useState } from "react";

import type { HostActPayload } from "@/lib/notify";

/** One that is shown until then, in ms of this browser. */
export type ShownAct = HostActPayload & { until: number };

// More would hide what they are shown above.
const MAX_ACTS = 3;

/** How long it is still told after its end. */
export const ENDED_MS = 10_000;

const MINUTE = 60_000;

/** Longer than the server waits for it: then its end was not heard of. */
export const longest = (action: string) => (action === "install_updates" ? 80 : 12) * MINUTE;

/** acts with one more, without the oldest if there are too many. */
export const withAct = (acts: ShownAct[] = [], act: HostActPayload): ShownAct[] =>
    [...acts, { ...act, until: Date.now() + longest(act.action) }].slice(-MAX_ACTS);

const same = (a: HostActPayload, b: HostActPayload) =>
    a.at === b.at && a.action === b.action && a.target === b.target && a.user_id === b.user_id && a.host_id === b.host_id;

/** acts after act ended. Nothing is left to say if nobody knows how. */
export const withEnd = (acts: ShownAct[] = [], act: HostActPayload): ShownAct[] =>
    acts.flatMap((a) => (!same(a, act) ? a : act.end === "unknown" ? [] : { ...act, until: Date.now() + ENDED_MS }));

/** Those that are still to be shown. */
export function useShown(acts: ShownAct[] = []): ShownAct[] {
    const [now, setNow] = useState(Date.now);
    const shown = acts.filter((a) => a.until > now);
    const next = Math.min(...shown.map((a) => a.until));
    useEffect(() => {
        if (next === Infinity) return;
        const timer = setTimeout(() => setNow(Math.max(Date.now(), next)), next - Date.now());
        return () => clearTimeout(timer);
    }, [next]);
    return shown;
}
