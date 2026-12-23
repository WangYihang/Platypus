import { describe, expect, it } from "vitest";

import { FORMAT, type Series, chartRows, timeTicks, valueTicks } from "./timeSeries";

interface P {
    at: number;
    v?: number;
    max?: number;
}
const SERIES: Series<P>[] = [{ name: "v", value: (p) => p.v, max: (p) => p.max }];

describe("chartRows", () => {
    it("breaks the line where a step has no point", () => {
        const rows = chartRows([{ at: 0, v: 1, max: 2 }, { at: 60, v: 0, max: 0 }, { at: 240, v: 3, max: 4 }], SERIES, 60);
        expect(rows).toEqual([
            { t: 0, v0: 1, r0: [1, 2] },
            { t: 60, v0: 0, r0: [0, 0] },
            { t: 120, v0: null, r0: null },
            { t: 240, v0: 3, r0: [3, 4] },
        ]);
    });

    it("keeps a value that was not reported apart from zero", () => {
        expect(chartRows([{ at: 0 }], SERIES, 60)).toEqual([{ t: 0, v0: null, r0: null }]);
    });
});

describe("valueTicks", () => {
    it.each([
        ["percent", 3, [0, 25, 50, 75, 100]],
        ["number", 0, [0, 0.25, 0.5, 0.75, 1]],
        ["number", 7, [0, 2, 4, 6, 8]],
        ["rate", 0, [0, 1, 2, 3, 4]],
        ["rate", 1500, [0, 512, 1024, 1536, 2048]],
        ["number", 5000, [0, 1250, 2500, 3750, 5000]],
    ] as const)("%s up to %d", (unit, max, want) => {
        expect(valueTicks(unit, max)).toEqual(want);
    });
});

it("timeTicks are few and inside the time shown", () => {
    for (const seconds of [3600, 86_400, 7 * 86_400, 30 * 86_400]) {
        const since = 1_790_000_123;
        const ticks = timeTicks(since, since + seconds);
        expect(ticks.length).toBeGreaterThan(4);
        expect(ticks.length).toBeLessThan(9);
        expect(ticks[0]).toBeGreaterThanOrEqual(since);
        expect(ticks.at(-1)).toBeLessThanOrEqual(since + seconds);
    }
});

it("FORMAT says little about little", () => {
    expect([FORMAT.percent(0), FORMAT.percent(4.26), FORMAT.percent(81.6)]).toEqual(["0%", "4.3%", "82%"]);
    expect([FORMAT.rate(0), FORMAT.rate(2048)]).toEqual(["0 B/s", "2 KB/s"]);
});
