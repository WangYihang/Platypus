import type { AuthEvent, Page } from "@/lib/api";

export interface PastBoot {
    ts_us: number;
    /** When it was shut down before; undefined when no log says so. */
    shutdown_us?: number;
    /** The host records shutdowns, but none before this start. */
    unexpected: boolean;
}

// pastBoots pairs each start with the shutdown before it. Both lists are the
// newest events of the login timeline. The oldest start, and those before the
// first known shutdown, say nothing about what came before.
export function pastBoots(boots: Page<AuthEvent>, shutdowns: Page<AuthEvent>): PastBoot[] {
    const starts = boots.items.filter((e) => !e.duplicate_of).map((e) => e.ts_us).toSorted((a, b) => b - a);
    const stops = shutdowns.items.map((e) => e.ts_us);
    const since = Math.min(...stops);
    return starts.map((ts_us, i) => {
        const before = starts[i + 1];
        const between = stops.filter((s) => s <= ts_us && s > (before ?? -Infinity));
        const shutdown_us = between.length > 0 ? Math.max(...between) : undefined;
        return { ts_us, shutdown_us, unexpected: shutdown_us === undefined && before !== undefined && before >= since };
    });
}
