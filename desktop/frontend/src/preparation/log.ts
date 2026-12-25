import type { Preparation, PreparationRound, PreparedPlugin } from "@/lib/api";
import type { HostLogEntry } from "@/lib/api/hostLogs";
import { formatBytes } from "@/lib/format";
import { locale, t } from "@/i18n";

import type { Sign } from "@/components/StateSign";
import type { Group } from "./state";
import { lasted, reasonOf } from "./words";

/** The levels of the lines that agents and plugins write. */
type Level = "error" | "warn" | "info" | "debug";

export type Step = "began" | "resumed" | "downloading" | "downloaded" | "installing" | "installed" | "failed" | "done" | "partly" | "interrupted" | Level;

/** One line of a log. Times are Unix milliseconds. */
export interface Line {
    at: number;
    step: Step;
    plugin?: { id: string; version: string; group: Group };
    bytes?: number;
    /** How long it took. */
    ms?: number;
    /** Why it failed, in words and as the host said it. */
    reason?: string;
    detail?: string;
    /** What the agent or the plugin wrote. */
    text?: string;
}

export const SIGN: Record<Step, Sign> = {
    began: "none",
    resumed: "again",
    downloading: "running",
    downloaded: "received",
    installing: "running",
    installed: "done",
    failed: "failed",
    done: "done",
    partly: "failed",
    interrupted: "again",
    error: "error",
    warn: "warn",
    info: "note",
    debug: "note",
};

function linesOfPlugin(p: PreparedPlugin): Line[] {
    const plugin = { id: p.plugin_id, version: p.version, group: p.group };
    const { bytes, started_at: start, received_at: received, ended_at: ended } = p;
    const lines: Line[] = p.attempt > 1 ? [{ at: start, step: "resumed", plugin }] : [];
    if (received) lines.push({ at: received, step: "downloaded", plugin, bytes, ms: received - start });
    else if (!ended) lines.push({ at: start, step: "downloading", plugin, bytes });
    if (ended) {
        const took = { at: ended, plugin, ms: ended - (received ?? start) };
        if (p.state === "installed") lines.push({ ...took, step: "installed" });
        else lines.push({ ...took, step: "failed", reason: reasonOf(p), detail: [p.code, p.error].filter(Boolean).join(": ") });
    } else if (received) lines.push({ at: received, step: "installing", plugin });
    return lines;
}

function linesOfRound(r: PreparationRound, plugins: readonly PreparedPlugin[]): Line[] {
    const own = plugins.filter((p) => p.round === r.id).flatMap(linesOfPlugin);
    const lines: Line[] = [{ at: r.started_at, step: "began" }, ...own];
    if (r.ended_at) lines.push({ at: r.ended_at, step: r.failed > 0 ? "partly" : "done", ms: r.elapsed_ms });
    else if (r.state === "interrupted") lines.push({ at: own.at(-1)?.at ?? r.started_at, step: "interrupted" });
    // Those of a time keep their order.
    return lines.sort((a, b) => a.at - b.at);
}

/** What was done in all rounds that are kept, the oldest first. */
export const preparationLines = (p: Preparation): Line[] => [...p.rounds].reverse().flatMap((r) => linesOfRound(r, p.plugins));

/** What was done with one plugin in these rounds. */
export const pluginLines = (p: Preparation, id: string): Line[] =>
    p.plugins
        .filter((one) => one.plugin_id === id)
        .flatMap(linesOfPlugin)
        .sort((a, b) => a.at - b.at);

const LEVELS: readonly string[] = ["error", "warn", "info", "debug"];
const isLevel = (level: string): level is Level => LEVELS.includes(level);

/** A line that the agent or a plugin wrote. */
export function ownLine({ time, level, message, attrs = {} }: HostLogEntry): Line {
    const text = [message, ...Object.entries(attrs).map(([k, v]) => `${k}=${v}`)].join(" ");
    return { at: Date.parse(time), step: isLevel(level) ? level : "info", text };
}

/** The time of a line: 10:14:05.4 */
export function lineTime(at: number): string {
    const d = new Date(at);
    return `${d.toLocaleTimeString("en-GB")}.${Math.floor(d.getMilliseconds() / 100)}`;
}

export const lineDay = (at: number) => new Date(at).toLocaleDateString(locale("en-GB"), { month: "long", day: "numeric", weekday: "long" });

const isoDay = (at: number) => new Date(at).toLocaleDateString("en-CA");

/** The log as text, with the ids of the plugins. */
export const logText = (lines: readonly Line[]): string =>
    lines
        .map((l) =>
            [
                `${isoDay(l.at)} ${lineTime(l.at)}`,
                t(`hostLog:step.${l.step}`),
                l.plugin?.id,
                l.plugin?.version,
                l.bytes && formatBytes(l.bytes),
                l.ms !== undefined && lasted(l.ms),
                l.text,
                l.reason,
                l.detail,
            ]
                .filter(Boolean)
                .join("  "),
        )
        .join("\n");
