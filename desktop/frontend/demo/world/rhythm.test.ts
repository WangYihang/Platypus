import { describe, expect, it } from "vitest";

import { grown, rhythm, written } from "./rhythm";
import { DAY, HOUR, MINUTE } from "./time";

const MONDAY = Date.UTC(2026, 2, 2) / 1000;
const mean = (read: (at: number) => number, from: number, to: number) => {
    let [sum, count] = [0, 0];
    for (let at = from; at < to; at += 10 * MINUTE, count++) sum += read(at);
    return sum / count;
};

describe("rhythm", () => {
    const office = rhythm(8, "office", "UTC").visits;
    const shop = rhythm(1, "shop", "UTC").visits;

    it("is about 1 on average", () => {
        expect(mean(shop, MONDAY, MONDAY + 28 * DAY)).toBeCloseTo(1, 0);
        expect(mean(office, MONDAY, MONDAY + 5 * DAY)).toBeCloseTo(1, 0);
    });
    it("knows the working day and the weekend", () => {
        const [work, night, sunday] = [9, 1, 6 * 24 + 9].map((h) => mean(office, MONDAY + h! * HOUR, MONDAY + (h! + 3) * HOUR));
        expect(work!).toBeGreaterThan(5 * night!);
        expect(work!).toBeGreaterThan(5 * sunday!);
    });
    it("has the evening of the place", () => {
        const singapore = rhythm(1, "shop", "Asia/Singapore").visits;
        expect(singapore(MONDAY + 12 * HOUR)).toBeCloseTo(shop(MONDAY + 20 * HOUR), -1);
        expect(mean(singapore, MONDAY + 11 * HOUR, MONDAY + 14 * HOUR)).toBeGreaterThan(4 * mean(singapore, MONDAY + 18 * HOUR, MONDAY + 21 * HOUR));
    });
    it("writes a day's worth each day, and never takes back", () => {
        expect(written(MONDAY + DAY) - written(MONDAY)).toBeCloseTo(1);
        for (let h = 0; h < 48; h++) expect(written(MONDAY + (h + 1) * HOUR)).toBeGreaterThan(written(MONDAY + h * HOUR));
    });
    it("adds about a day's worth of data each day, and never takes back", () => {
        expect((grown(MONDAY + 70 * DAY) - grown(MONDAY)) / 70).toBeCloseTo(1, 1);
        for (let h = 0; h < 200; h++) expect(grown(MONDAY + (h + 1) * HOUR)).toBeGreaterThan(grown(MONDAY + h * HOUR));
    });
});
