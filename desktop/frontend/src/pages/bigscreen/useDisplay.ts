import { useEffect, useState } from "react";

import type { Display } from "@/lib/api";

export const ASK_EVERY_MS = 15_000;
const ASK_LATEST_MS = 60_000;
/** After three answers that did not come, what is shown is not the present. */
export const LOST_MS = 45_000;

/** How long to wait for the next question: longer the longer the server has not
 *  answered, and never the same for all displays that wait for it. */
export const askAgainIn = (silentMs: number) => Math.min(ASK_LATEST_MS, Math.max(ASK_EVERY_MS, silentMs / 4)) * (0.9 + 0.2 * Math.random());

export interface Shown {
    display?: Display;
    /** The time of the server now, once it has answered. */
    now: Date;
    /** Since when the server has not answered, by its own time. */
    lostSince?: Date;
    /** The server did not answer yet, not even once. */
    unreached: boolean;
    /** The display may not show this any more: nothing of it is kept. */
    ended: boolean;
}

interface Answer {
    display: Display;
    /** By performance.now(), which nobody sets right in between. */
    at: number;
    /** What to add to it for the time of the server. */
    ahead: number;
}

/** An answer can be 10 seconds old: only more than that moves the clock. */
const CLOCK_MS = 15_000;

/** useDisplay asks for the numbers for as long as the page is open. read must
 *  stay the same. Only an error that ends says that there is nothing to come. */
export function useDisplay(read: () => Promise<Display>, ends: (error: unknown) => boolean): Shown {
    const [answer, setAnswer] = useState<Answer>();
    const [state, setState] = useState<"asking" | "failed" | "ended">("asking");
    const tick = useTick();

    useEffect(() => {
        let gone = false;
        let timer: number | undefined;
        let answered = performance.now();
        const ask = async () => {
            try {
                const display = await read();
                if (gone) return;
                const at = (answered = performance.now());
                const ahead = display.at_ms - at;
                setAnswer((last) => ({ display, at, ahead: last && Math.abs(last.ahead - ahead) < CLOCK_MS ? last.ahead : ahead }));
                setState("asking");
            } catch (e) {
                if (gone) return;
                if (ends(e)) {
                    setAnswer(undefined);
                    setState("ended");
                    return;
                }
                setState("failed");
            }
            timer = window.setTimeout(ask, askAgainIn(performance.now() - answered));
        };
        void ask();
        return () => {
            gone = true;
            window.clearTimeout(timer);
        };
    }, [read, ends]);

    const passed = Math.max(tick, answer?.at ?? 0);
    const ahead = answer?.ahead ?? 0;
    return {
        display: answer?.display,
        now: new Date(passed + ahead),
        lostSince: answer && passed - answer.at > LOST_MS ? new Date(answer.at + ahead) : undefined,
        unreached: !answer && state === "failed",
        ended: state === "ended",
    };
}

/** performance.now(), once a second. */
function useTick(): number {
    const [tick, setTick] = useState(() => performance.now());
    useEffect(() => {
        const timer = window.setInterval(() => setTick(performance.now()), 1000);
        return () => window.clearInterval(timer);
    }, []);
    return tick;
}
