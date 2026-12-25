// transferPace.ts: how fast a transfer runs now, and for how much longer.
//
// The bytes of every running transfer are sampled once a second. All of
// this is pure; components/TransferPace.tsx keeps the samples and shows
// the result. Bytes are source bytes, like total_bytes.

import { formatUptimeSeconds } from "./format";
import { TERMINAL_STATUSES, type TransferItem, transferAverageSpeed } from "./transfers";
import { t } from "@/i18n";

interface Sample {
    at: number;
    bytes: number;
}

/** The samples of each running transfer by its id, oldest first. */
export type TransferSamples = Record<string, Sample[]>;

export interface Pace {
    /** Bytes per second. */
    speed: number | null;
    /** Null where the total is unknown. */
    secondsLeft: number | null;
    stalled: boolean;
}

// The speed is that of the last 8 seconds, and none in all of them is a
// stall. A slow download comes in steps some seconds apart, so a shorter
// window would find it stalled between two of them.
const SPEED_MS = 8_000;
// The time left follows a longer window, so that it does not jump.
const LEFT_MS = 20_000;
// Too short a time to tell a speed from.
const SETTLE_MS = 2_000;

const NONE: Pace = { speed: null, secondsLeft: null, stalled: false };

// since is the samples from the last one that is at least ms old.
function since(samples: Sample[], ms: number): Sample[] {
    const last = samples.at(-1);
    const start = samples.findLastIndex((s) => last && s.at <= last.at - ms);
    return samples.slice(Math.max(0, start));
}

/** Adds the bytes of the running rows, and drops what is not needed. */
export function sampleTransfers(prev: TransferSamples, rows: TransferItem[], at: number): TransferSamples {
    return Object.fromEntries(
        rows
            .filter((it) => it.status === "running")
            .map((it) => [it.id, since([...(prev[it.id] ?? []), { at, bytes: it.bytes_transferred }], LEFT_MS)]),
    );
}

// speedOver is null while the samples say too little.
function speedOver(samples: Sample[], ms: number): number | null {
    const [first, ...rest] = since(samples, ms);
    const last = rest.at(-1);
    if (!first || !last || last.at - first.at < SETTLE_MS) return null;
    const speed = (Math.max(0, last.bytes - first.bytes) * 1000) / (last.at - first.at);
    return speed === 0 && last.at - first.at < ms ? null : speed;
}

/**
 * transferPace is the current speed and time left of a running transfer,
 * by its average until there are samples, as after a reload. A finished
 * one keeps its average.
 */
export function transferPace(it: TransferItem, samples: Sample[] = [], now: Date = new Date()): Pace {
    const average = transferAverageSpeed(it, now);
    if (TERMINAL_STATUSES.has(it.status)) return { ...NONE, speed: average };
    const left = it.total_bytes > 0 ? it.total_bytes - it.bytes_transferred : null;
    // All bytes are there; what remains is for the host to finish.
    if (it.status !== "running" || (left !== null && left <= 0)) return NONE;
    const speed = speedOver(samples, SPEED_MS) ?? average;
    if (speed === 0) return { ...NONE, stalled: true };
    const steady = speedOver(samples, LEFT_MS) ?? average;
    return { speed, secondsLeft: left !== null && steady ? left / steady : null, stalled: false };
}

/** The pace of all running transfers together, without a time left. */
export function totalPace(rows: TransferItem[], samples: TransferSamples, now?: Date): Pace {
    const paces = rows.filter((it) => it.status === "running").map((it) => transferPace(it, samples[it.id], now));
    return {
        speed: paces.reduce((sum, p) => sum + (p.speed ?? 0), 0) || null,
        secondsLeft: null,
        stalled: paces.length > 0 && paces.every((p) => p.stalled),
    };
}

/** "1m 40s left", in steps that suit an estimate. */
export function formatTimeLeft(seconds: number): string {
    const step = seconds < 10 ? 1 : seconds < 600 ? 5 : 60;
    return t("layout:transfers.timeLeft", { time: formatUptimeSeconds(Math.max(1, Math.ceil(seconds / step)) * step) });
}
