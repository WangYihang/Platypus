import { useCallback, useEffect, useRef, useState } from "react";

/** Pixels a mouse moves at least; a wall shakes, and a new picture below a still one counts as none. */
const MOVED = 3;
/** So long after the last movement the controls go, and the turns go on. */
const IDLE_MS = 4_000;
/** Nobody stays at a wall: a pause that was forgotten ends by itself. */
const LONGEST_PAUSE_MS = 10 * 60_000;

/** useRotation shows one of views after the other, each for ms. */
export function useRotation<V extends string>(views: readonly V[], ms: number) {
    const [current, setCurrent] = useState<V>();
    const [stopped, setStopped] = useState(false);
    const attended = useAttended();
    const shown = current && views.includes(current) ? current : views[0];
    const paused = stopped || attended;

    const go = useCallback(
        (by: number) => {
            const at = shown ? views.indexOf(shown) : 0;
            setCurrent(views[(at + by + views.length) % views.length]);
        },
        [views, shown],
    );

    // What is left of the time of this view, which a pause does not use up.
    const left = useRef({ shown, ms });
    useEffect(() => {
        if (left.current.shown !== shown) left.current = { shown, ms };
        if (paused || views.length < 2) return;
        const since = performance.now();
        const timer = window.setTimeout(() => go(1), left.current.ms);
        return () => {
            window.clearTimeout(timer);
            left.current.ms = Math.max(0, left.current.ms - (performance.now() - since));
        };
    }, [shown, paused, views.length, go, ms]);

    useEffect(() => {
        if (!stopped) return;
        const timer = window.setTimeout(() => setStopped(false), LONGEST_PAUSE_MS);
        return () => window.clearTimeout(timer);
    }, [stopped]);

    return { shown, go, paused, stopped, attended, toggle: () => setStopped((s) => !s) };
}

/** Whether somebody moves the mouse, or did a moment ago. */
function useAttended(): boolean {
    const [attended, setAttended] = useState(false);
    useEffect(() => {
        let timer: number | undefined;
        const move = (e: PointerEvent) => {
            if (Math.abs(e.movementX) + Math.abs(e.movementY) < MOVED) return;
            setAttended(true);
            window.clearTimeout(timer);
            timer = window.setTimeout(() => setAttended(false), IDLE_MS);
        };
        window.addEventListener("pointermove", move);
        return () => {
            window.clearTimeout(timer);
            window.removeEventListener("pointermove", move);
        };
    }, []);
    return attended;
}
