import type { Preparation, PreparationMilestone, PreparationRound, PreparedPlugin } from "@/lib/api";

// Made-up preparations for tests.

export const START = Date.parse("2026-12-24T02:14:05.400Z");

export const milestone = (group: PreparationMilestone["group"], percent: number, total: number): PreparationMilestone => ({
    group,
    percent,
    total,
    done: 0,
    failed: 0,
});

export const plugin = (id: string, over: Partial<PreparedPlugin> = {}): PreparedPlugin => ({
    round: "r1",
    plugin_id: id,
    version: "1.0.0",
    group: "files",
    bytes: 1000,
    attempt: 1,
    state: "installed",
    started_at: START,
    received_at: START + 100,
    ended_at: START + 300,
    ...over,
});

export const round = (over: Partial<PreparationRound> = {}): PreparationRound => ({
    id: "r1",
    kind: "first",
    state: "running",
    started_at: START,
    elapsed_ms: 2000,
    total: 31,
    done: 15,
    failed: 0,
    ...over,
});

/** One of a new host that runs for 2 s. */
export const preparation = ({ state = "running", ...over }: Partial<Preparation> = {}): Preparation => ({
    state,
    percent: 40,
    milestones: [],
    details: true,
    failures: [],
    plugins: [],
    next: 1,
    ...(state !== "none" && { round: round({ state }), rounds: [round({ state })] }),
    rounds: state === "none" ? [] : [round({ state })],
    ...over,
});
