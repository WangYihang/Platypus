import { useSyncExternalStore } from "react";

const TICK_MS = 15_000;

const listeners = new Set<() => void>();
let ticks = 0;
let timer: number | undefined;

function subscribe(listener: () => void) {
    listeners.add(listener);
    timer ??= window.setInterval(() => {
        ticks++;
        for (const l of listeners) l();
    }, TICK_MS);
    return () => {
        listeners.delete(listener);
        if (listeners.size > 0) return;
        window.clearInterval(timer);
        timer = undefined;
    };
}

/** Renders the component again every 15 s, for a text such as "5m ago".
 *  One timer serves the whole page. */
export function useTick(): void {
    useSyncExternalStore(subscribe, () => ticks);
}
