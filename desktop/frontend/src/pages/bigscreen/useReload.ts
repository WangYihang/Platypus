import { useEffect, useRef } from "react";

import { WAIT, fetchWithin } from "@/lib/answer";
import type { Display } from "@/lib/api";
import { buildOf } from "@/lib/build";

const KEY = "platypus.display.loaded";
/** Two versions behind one balancer must not make a loop. */
const AGAIN_AFTER_MS = 10 * 60_000;
/** Many displays do not ask for the page at the same moment. */
const WITHIN_MS = 60_000;
const HOUR = 3_600_000;

/** Whether the server gives the page: without it a reload would leave the
 *  error of the browser on the wall, which never goes away. */
const pageIsThere = () => fetchWithin("/", { method: "HEAD", cache: "no-store", waitMs: WAIT.normal }, (r) => r.ok).catch(() => false);

/** The time from now to the next night, at a random moment between 3 and 5. */
export function untilNight(now: Date): number {
    const at = new Date(now);
    at.setHours(3, 0, 0, 0);
    // At least half a day, so that one that has just been loaded is not.
    while (at.getTime() - now.getTime() < 12 * HOUR) at.setDate(at.getDate() + 1);
    return at.getTime() - now.getTime() + Math.random() * 2 * HOUR;
}

/** Whether build is another than the first one, and the page was not loaded again a moment ago. */
const outdated = (first: string | undefined, build: string | undefined) => {
    const before = Number(sessionStorage.getItem(KEY) ?? 0);
    return first !== undefined && build !== undefined && build !== first && Date.now() - before > AGAIN_AFTER_MS;
};

export async function reload() {
    if (!(await pageIsThere())) return;
    sessionStorage.setItem(KEY, String(Date.now()));
    window.location.reload();
}

/** useReload loads the page again after an update of the server, and once a
 *  night, as a browser that is open for months does not give all memory back.
 *  display is the last answer. */
export function useReload(display: Display | undefined) {
    const first = useRef<string>(undefined);
    const timer = useRef<number>(undefined);
    useEffect(() => {
        const build = display && buildOf(display);
        first.current ??= build;
        if (timer.current !== undefined || !outdated(first.current, build)) return;
        // Without the page, one of the next answers tries it again.
        timer.current = window.setTimeout(() => void reload().finally(() => (timer.current = undefined)), Math.random() * WITHIN_MS);
    }, [display]);
    useEffect(() => {
        let night: number;
        // Without the page it is tried again in the next night.
        const wait = () => {
            night = window.setTimeout(() => {
                wait();
                void reload();
            }, untilNight(new Date()));
        };
        wait();
        return () => {
            window.clearTimeout(night);
            window.clearTimeout(timer.current);
        };
    }, []);
}
