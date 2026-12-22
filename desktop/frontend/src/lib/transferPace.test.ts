import { describe, expect, it } from "vitest";

import { type TransferSamples, formatTimeLeft, sampleTransfers, totalPace, transferPace } from "./transferPace";
import type { TransferItem } from "./transfers";

const START = Date.parse("2026-01-01T00:00:00Z");
const MB = 1024 * 1024;

const row = (over: Partial<TransferItem> = {}): TransferItem => ({
    id: "ft-1",
    project_id: "p1",
    host_id: "h1",
    user_id: "u1",
    direction: "download",
    kind: "file",
    format: "",
    paths: ["/big"],
    status: "running",
    bytes_transferred: 0,
    wire_bytes: 0,
    total_bytes: 1000 * MB,
    started_at: new Date(START).toISOString(),
    ...over,
});

// play samples a row whose bytes at each second are these.
function play(bytes: number[], over: Partial<TransferItem> = {}) {
    let samples: TransferSamples = {};
    let it = row(over);
    bytes.forEach((bytes_transferred, sec) => {
        it = row({ ...over, bytes_transferred });
        samples = sampleTransfers(samples, [it], START + sec * 1000);
    });
    const now = new Date(START + (bytes.length - 1) * 1000);
    return { samples, it, now, pace: transferPace(it, samples[it.id], now) };
}

const steps = (n: number, by: number, from = 0) => Array.from({ length: n }, (_, i) => from + i * by);

describe("transferPace", () => {
    it("gives the speed and time left of a steady transfer", () => {
        const { pace } = play(steps(31, 10 * MB));
        expect(pace).toEqual({ speed: 10 * MB, secondsLeft: 70, stalled: false });
    });

    it("follows a change of speed in seconds, the time left more slowly", () => {
        const fast = steps(31, 10 * MB);
        const { pace } = play([...fast, ...steps(8, MB, 301 * MB)]);
        expect(pace.speed).toBe(MB);
        expect(pace.secondsLeft).toBeGreaterThan(692 / 10);
        expect(pace.secondsLeft).toBeLessThan(692);
    });

    it("does not let the time left jump between steps of bytes", () => {
        // 1 MB every 5 s, as a slow download comes in.
        const bytes = steps(60, 1).map((s) => Math.floor(s / 5) * MB);
        const left = steps(8, 1).map((i) => play(bytes.slice(0, 50 + i)).pace);
        expect(left.every((p) => !p.stalled && p.speed! > 0)).toBe(true);
        const secs = left.map((p) => p.secondsLeft!);
        expect(Math.max(...secs) / Math.min(...secs)).toBeLessThan(1.3);
    });

    it("is stalled after 8 seconds without bytes, not before, and recovers", () => {
        const moving = steps(11, MB);
        const still = (n: number) => [...moving, ...Array<number>(n).fill(10 * MB)];
        expect(play(still(7)).pace.stalled).toBe(false);
        expect(play(still(8)).pace).toEqual({ speed: null, secondsLeft: null, stalled: true });
        expect(play([...still(30), 11 * MB]).pace).toMatchObject({ stalled: false, speed: MB / 8 });
    });

    it("has no time left while the total is unknown", () => {
        const { pace } = play(steps(11, MB), { total_bytes: 0 });
        expect(pace).toEqual({ speed: MB, secondsLeft: null, stalled: false });
    });

    it("uses the average until there are samples, as after a reload", () => {
        const it = row({ bytes_transferred: 500 * MB });
        const pace = { speed: 5 * MB, secondsLeft: 100, stalled: false };
        const now = new Date(START + 100_000);
        expect(transferPace(it, undefined, now)).toEqual(pace);
        const one = sampleTransfers({}, [it], START + 99_000);
        expect(transferPace(it, sampleTransfers(one, [it], START + 100_000)[it.id], now)).toEqual(pace);
    });

    it("keeps the average of a finished transfer", () => {
        const { samples } = play(steps(11, MB));
        const done = row({ status: "done", bytes_transferred: 1000 * MB, finished_at: new Date(START + 50_000).toISOString() });
        expect(transferPace(done, samples["ft-1"])).toEqual({ speed: 20 * MB, secondsLeft: null, stalled: false });
    });

    it("counts source bytes, not wire bytes", () => {
        const { pace } = play(steps(11, MB), { kind: "archive", format: "tar.gz", wire_bytes: 5, total_bytes: 20 * MB });
        expect(pace.secondsLeft).toBe(10);
    });

    it("says nothing while the host finishes, or before the start", () => {
        const none = { speed: null, secondsLeft: null, stalled: false };
        expect(play(Array<number>(20).fill(1000 * MB)).pace).toEqual(none);
        expect(transferPace(row({ status: "pending" }))).toEqual(none);
    });
});

describe("sampleTransfers", () => {
    it("keeps the running rows, and no more than the window needs", () => {
        const { samples, it: last } = play(steps(100, MB));
        expect(samples["ft-1"]).toHaveLength(21);
        expect(sampleTransfers(samples, [{ ...last, status: "done" }], START)).toEqual({});
    });
});

describe("totalPace", () => {
    it("adds the speeds, and is stalled only when all are", () => {
        const a = play(steps(11, MB));
        const b = play(Array<number>(11).fill(MB), { id: "ft-2" });
        const samples = { ...a.samples, ...b.samples };
        expect(totalPace([a.it, b.it], samples, a.now)).toEqual({ speed: MB, secondsLeft: null, stalled: false });
        expect(totalPace([b.it], samples, a.now).stalled).toBe(true);
        expect(totalPace([], {}).stalled).toBe(false);
    });
});

describe("formatTimeLeft", () => {
    it.each([
        [0.2, "1s left"],
        [7.1, "8s left"],
        [41, "45s left"],
        [97, "1m 40s left"],
        [3605, "1h 1m left"],
    ])("%d s reads %s", (secs, text) => expect(formatTimeLeft(secs)).toBe(text));
});
