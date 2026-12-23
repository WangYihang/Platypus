import { mkdirSync, writeFileSync } from "node:fs";
import * as path from "node:path";

import type { CDPSession, Page } from "@playwright/test";

import { REPO_ROOT } from "../fixtures/env";

// What the measurements share: a slow line, a slow machine, and counters
// inside the page.

/** "Fast 3G" of the browser's developer tools. */
const FAST_3G = {
    offline: false,
    latency: 562.5,
    downloadThroughput: (1.44 * 1024 * 1024) / 8,
    uploadThroughput: (675 * 1024) / 8,
};

/** How much slower than this machine the browser computes. */
export const SLOWER = 4;

interface Counters {
    commits: number;
    long: { start: number; duration: number }[];
    /** From an input to the next frame. */
    inputs: number[];
}

declare global {
    interface Window {
        __perf: Counters;
    }
}

export interface Probe {
    cdp: CDPSession;
    slowLine: () => Promise<void>;
    slowMachine: (on?: boolean) => Promise<void>;
    /** Starts counting from here. */
    reset: () => Promise<void>;
    /** Script, style and layout work of the page since it was opened, in seconds. */
    busy: () => Promise<number>;
    counters: () => Promise<Counters>;
    /** What is left after a garbage collection. */
    memory: () => Promise<{ heapMB: number; nodes: number; listeners: number }>;
}

// openProbe counts the page's React commits, long tasks and slow inputs.
// The hook is the one that the React developer tools use; React calls it
// in a production build too.
export async function openProbe(page: Page): Promise<Probe> {
    await page.addInitScript(() => {
        const perf: Counters = { commits: 0, long: [], inputs: [] };
        window.__perf = perf;
        Object.assign(window, {
            __REACT_DEVTOOLS_GLOBAL_HOOK__: {
                supportsFiber: true,
                renderers: new Map(),
                inject: () => 1,
                checkDCE: () => {},
                onCommitFiberRoot: () => perf.commits++,
                onCommitFiberUnmount: () => {},
            },
        });
        new PerformanceObserver((list) => {
            for (const e of list.getEntries()) perf.long.push({ start: e.startTime, duration: e.duration });
        }).observe({ type: "longtask", buffered: true });
        new PerformanceObserver((list) => {
            for (const e of list.getEntries()) perf.inputs.push(e.duration);
        }).observe({ type: "event", durationThreshold: 16, buffered: true } as PerformanceObserverInit);
    });
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Performance.enable");
    await cdp.send("Network.enable");
    const metrics = async () => {
        const { metrics } = await cdp.send("Performance.getMetrics");
        return Object.fromEntries(metrics.map((m) => [m.name, m.value]));
    };
    return {
        cdp,
        slowLine: async () => void (await cdp.send("Network.emulateNetworkConditions", FAST_3G)),
        slowMachine: async (on = true) => void (await cdp.send("Emulation.setCPUThrottlingRate", { rate: on ? SLOWER : 1 })),
        reset: () => page.evaluate(() => void Object.assign(window.__perf, { commits: 0, long: [], inputs: [] })),
        busy: async () => (await metrics()).TaskDuration,
        counters: () => page.evaluate(() => window.__perf),
        memory: async () => {
            for (let i = 0; i < 3; i++) await cdp.send("HeapProfiler.collectGarbage");
            const m = await metrics();
            return { heapMB: round(m.JSHeapUsedSize / 1e6), nodes: m.Nodes, listeners: m.JSEventListeners };
        },
    };
}

export const round = (n: number, digits = 1) => Number(n.toFixed(digits));

/** The longest an input waited for its frame; under 16 ms it is not told. */
export const slowest = (c: Counters) => Math.max(0, ...c.inputs);
export const longest = (c: Counters) => Math.round(Math.max(0, ...c.long.map((t) => t.duration)));

type Row = Record<string, string | number>;

// One file per run, one part per measurement, so that a run of a single
// one leaves the others.
const DIR = process.env.PLATYPUS_PERF_OUT ?? path.join(REPO_ROOT, "build/perf/web");

/** Prints rows as a table and keeps them as JSON in build/perf/web. */
export function report(name: string, title: string, rows: Row[]): void {
    const columns = [...new Set(rows.flatMap((r) => Object.keys(r)))];
    const line = (cells: unknown[]) => `| ${cells.map((c) => c ?? "").join(" | ")} |`;
    const table = [line(columns), line(columns.map(() => "---")), ...rows.map((r) => line(columns.map((c) => r[c])))];
    console.log(`\n### ${title}\n\n${table.join("\n")}\n`);
    mkdirSync(DIR, { recursive: true });
    writeFileSync(path.join(DIR, `${name}.json`), JSON.stringify({ title, rows }, null, 2));
}
