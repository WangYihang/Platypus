import assert from "node:assert/strict";
import { test } from "node:test";
import type { UsageWeek } from "../src/lib/data.ts";
import { latest } from "../src/lib/usage.ts";
import { usage } from "./usage.ts";

const week = (day: string, servers: number, fields: UsageWeek["fields"], more: Partial<UsageWeek> = {}): UsageWeek => ({ week: day, servers, fields, ...more });

test("takes only totals", () => {
    const good = { weeks: [week("2027-01-04", 24, { hosts: { "1-10": 24 } })] };
    assert.deepEqual(usage(good, "2027-01-12"), { day: "2027-01-12", ...good });
    assert.deepEqual(usage({ weeks: [] }, "2027-01-12").weeks, []);
    for (const bad of [null, {}, { weeks: {} }, { weeks: [{}] }, { weeks: [week("x", 24, {})] }, { weeks: [week("2027-01-04", 0, {})] }, { weeks: [{ ...week("2027-01-04", 24, {}), fields: { hosts: { "1-10": "<b>" } } }] }]) {
        assert.throws(() => usage(bad, "2027-01-12"));
    }
});

test("the last week, compared with twelve weeks before", () => {
    const weeks = [
        week("2027-01-04", 20, { version: { "2.1.0": 20 } }),
        week("2027-03-01", 40, { version: { "2.1.0": 40 } }),
        week("2027-03-29", 50, { version: { other: 30, "2.1.0": 5, "2.2.0": 15 } }, { stayed_4: 36 }),
    ];
    const now = latest(weeks);
    assert.ok(now);
    assert.deepEqual([now.week, now.servers], ["2027-03-29", 50]);
    assert.deepEqual(now.fields, { version: [
        { value: "2.2.0", share: 0.3, before: 0 },
        { value: "2.1.0", share: 0.1, before: 1 },
        { value: "other", share: 0.6, before: 0 },
    ] });
    assert.deepEqual(now.stayed, [{ after: 4, week: "2027-03-01", of: 40, still: 36 }]);
    assert.equal(latest(weeks.slice(0, 1))?.fields.version?.[0]?.before, undefined);
    assert.equal(latest([]), undefined);
});
