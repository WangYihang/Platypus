import type { Preparation, PreparationMilestone, PreparedPlugin } from "@/lib/api";

// What the pages read from the state of a preparation.

export type Group = PreparationMilestone["group"];

const attempt = (p: PreparedPlugin) => `${p.round} ${p.plugin_id} ${p.attempt}`;

/** The answer with the plugins of the one before, of which it has only those that changed. */
export function merge(before: Preparation | undefined, next: Preparation): Preparation {
    if (!before) return next;
    const kept = new Set(next.rounds.map((r) => r.id));
    const all = new Map([...before.plugins, ...next.plugins].map((p) => [attempt(p), p]));
    return { ...next, plugins: [...all.values()].filter((p) => kept.has(p.round)) };
}

/** The host may still get the plugins of these groups, or of any. */
export function waitsFor(p: Preparation | undefined, group: Group): boolean {
    const m = p?.state === "running" ? p.milestones.find((x) => x.group === group) : undefined;
    return !!m && m.done + m.failed < m.total;
}

/** The host gets its first plugins. */
export const isNew = (p: Preparation | undefined) => p?.state === "running" && p.milestones.length > 0;

/** The plugins that a new host has so far. */
export const installedSoFar = (p: Preparation) =>
    p.plugins.filter((x) => x.round === p.round?.id && x.state === "installed").map((x) => x.plugin_id);

/** How far apart two marks are at least, of the whole bar. */
const APART = 15;

export interface Mark {
    /** Without a group: the host is connected. */
    group?: Group;
    /** Where it is on the bar, 0 to 100. */
    place: number;
    state: "done" | "running" | "failed" | "waiting";
    /** How many of its plugins could not be installed. */
    failed: number;
}

/** The marks of the bar and how far it is filled. The server has them by
 *  bytes; close ones are moved apart, and the bar fills in between. */
export function bar(p: Preparation): { filled: number; marks: Mark[] } {
    const stones = p.milestones;
    if (stones.length === 0) return { filled: p.state === "running" ? p.percent : 100, marks: [] };
    const places: number[] = [];
    stones.forEach((m, i) => {
        const room = 100 - APART * (stones.length - 1 - i);
        places.push(Math.min(Math.max(m.percent, (places[i - 1] ?? 0) + APART), room));
    });
    const reached = (m: PreparationMilestone) => m.done === m.total;
    const next = p.state === "running" ? stones.findIndex((m) => m.done + m.failed < m.total) : -1;
    const marks: Mark[] = [
        { place: 0, state: "done", failed: 0 },
        ...stones.map((m, i): Mark => ({
            group: m.group,
            place: places[i]!,
            state: reached(m) ? "done" : i === next ? "running" : m.failed > 0 ? "failed" : "waiting",
            failed: m.failed,
        })),
    ];
    if (next < 0) return { filled: 100, marks };
    const [from, to] = [stones[next - 1]?.percent ?? 0, stones[next]!.percent];
    const [left, right] = [places[next - 1] ?? 0, places[next]!];
    const part = to > from ? Math.min(Math.max((p.percent - from) / (to - from), 0), 1) : 0;
    return { filled: left + (right - left) * part, marks };
}
