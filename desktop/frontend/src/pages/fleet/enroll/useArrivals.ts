import { useEffect, useState } from "react";

import { type Host, listHostPage } from "@/lib/api";

const POLL_MS = 3000;
const STALE_AFTER_MS = 90_000;
const NEWEST = { sort: "first_seen", desc: true };

export type Arrivals = { kind: "waiting" | "stale" } | { kind: "arrived"; first: Host; count: number };

/**
 * useArrivals waits for hosts that were not there when it began: it asks for
 * the newest ones every 3 s until there is one, and says after 90 s that it
 * still waits. It has no errors of its own: the page behind it has the same.
 */
export function useArrivals(projectID: string, active: boolean): Arrivals | null {
    const [state, setState] = useState<Arrivals | null>(null);
    useEffect(() => {
        if (!active) {
            // Synchronising with a polling loop. The reset is the teardown half.
            // oxlint-disable-next-line react/set-state-in-effect
            setState(null);
            return;
        }
        let cancelled = false;
        const startedAt = Date.now();
        // When the newest host there at the start was first seen.
        let newest: number | undefined;
        const tick = async () => {
            try {
                const { items } = await listHostPage(projectID, NEWEST);
                if (cancelled) return;
                const seen = (h: Host) => Date.parse(h.first_seen_at);
                if (newest === undefined) {
                    newest = items[0] ? seen(items[0]) : 0;
                    setState({ kind: "waiting" });
                    return;
                }
                const since = newest;
                const newHosts = items.filter((h) => seen(h) > since);
                const [first] = newHosts;
                if (first) {
                    setState({ kind: "arrived", first, count: newHosts.length });
                    window.clearInterval(id);
                } else if (Date.now() - startedAt > STALE_AFTER_MS) {
                    setState({ kind: "stale" });
                }
            } catch {
                /* network blip — next tick will retry */
            }
        };
        const id = window.setInterval(() => void tick(), POLL_MS);
        void tick();
        return () => {
            cancelled = true;
            window.clearInterval(id);
        };
    }, [active, projectID]);
    return state;
}
