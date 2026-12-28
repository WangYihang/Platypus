// @vitest-environment jsdom
import { describe, expect, it } from "vitest";

import { setLanguage } from "@/i18n";
import {
    absoluteTimestamp,
    formatSeconds,
    fromNow,
    fromNowPrecise,
    hostCounts,
    hostState,
} from "./time";

const now = new Date("2026-12-20T15:30:00.000Z");
const ago = (ms: number) => new Date(now.getTime() - ms).toISOString();

const S = 1000;
const MIN = 60 * S;
const H = 60 * MIN;
const D = 24 * H;

describe("fromNowPrecise", () => {
    it("returns an em dash for missing or unparseable input", () => {
        expect(fromNowPrecise(null, now)).toBe("—");
        expect(fromNowPrecise(undefined, now)).toBe("—");
        expect(fromNowPrecise("not a date", now)).toBe("—");
    });

    it("collapses anything within a few seconds to 'just now'", () => {
        expect(fromNowPrecise(now, now)).toBe("just now");
        expect(fromNowPrecise(ago(3 * S), now)).toBe("just now");
    });

    it("takes a time a little ahead for a clock that differs", () => {
        expect(fromNowPrecise(ago(-59 * S), now)).toBe("just now");
        expect(fromNowPrecise(ago(-61 * S), now)).toBe("in 1m 1s");
        expect(fromNow(new Date(Date.now() + 30 * S))).toBe("just now");
        expect(fromNow(new Date(Date.now() + 5 * MIN))).toBe("in 5 minutes");
    });

    it("renders two units for the past, most-significant first", () => {
        expect(fromNowPrecise(ago(45 * S), now)).toBe("45s ago");
        expect(fromNowPrecise(ago(24 * MIN + 12 * S), now)).toBe("24m 12s ago");
        expect(fromNowPrecise(ago(3 * H + 5 * MIN), now)).toBe("3h 5m ago");
        expect(fromNowPrecise(ago(1 * D + 23 * H), now)).toBe("1d 23h ago");
    });

    it("leaves out a second unit that is not the next smaller one", () => {
        expect(fromNowPrecise(ago(3 * H + 7 * S), now)).toBe("3h ago");
        expect(fromNowPrecise(ago(2 * D + 6 * S), now)).toBe("2d ago");
        expect(fromNowPrecise(ago(2 * D + 5 * MIN), now)).toBe("2d ago");
        expect(formatSeconds(3605)).toBe("1h 5s");
    });

    it("does the same in Chinese", async () => {
        await setLanguage("zh-CN");
        try {
            expect(fromNowPrecise(ago(24 * MIN + 12 * S), now)).toBe("24 分钟 12 秒前");
            expect(fromNowPrecise(ago(3 * H + 5 * MIN), now)).toBe("3 小时 5 分钟前");
            expect(fromNowPrecise(ago(3 * H + 7 * S), now)).toBe("3 小时前");
        } finally {
            await setLanguage("en-US");
        }
    });

    it("renders future times with an 'in' prefix", () => {
        const future = new Date(now.getTime() + 2 * H + 10 * MIN).toISOString();
        expect(fromNowPrecise(future, now)).toBe("in 2h 10m");
    });
});

describe("absoluteTimestamp", () => {
    it("shows both local and UTC, with the exact ISO instant", () => {
        const out = absoluteTimestamp("2026-12-20T15:30:00.000Z");
        expect(out).toContain("(local)");
        expect(out).toContain("2026-12-20T15:30:00.000Z (UTC)");
    });

    it("returns an em dash for missing or unparseable input", () => {
        expect(absoluteTimestamp(null)).toBe("—");
        expect(absoluteTimestamp("nope")).toBe("—");
    });
});

describe("host presence", () => {
    it("counts a host waiting for approval as neither online nor offline", () => {
        const hosts = [
            { approval_status: "approved", online: true },
            { approval_status: "approved", online: false },
            { approval_status: "pending", online: true },
        ];
        expect(hostCounts(hosts)).toEqual({ online: 1, offline: 1, pending: 1 });
        expect(hosts.map((h) => hostState(h).tone)).toEqual(["success", "neutral", "warning"]);
        expect(hostState({ approval_status: "approved", online: false, waiting: true })).toEqual({ tone: "info", label: "Reconnecting" });
    });
});
