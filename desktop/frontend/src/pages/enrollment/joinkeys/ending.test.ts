import { expect, it } from "vitest";

import type { JoinKey } from "@/lib/api";

import { ending } from "./ending";

const day = 24 * 60 * 60 * 1000;
const at = (days: number) => new Date(days * day).toISOString();
const key = (more: Partial<JoinKey>) => ({ created_at: at(0), status: "pending", uses: 0, ...more }) as JoinKey;

it.each([
    ["a month, a week and an hour left", { expires_at: at(30) }, 23 - 1 / 24, false, false],
    ["a month, less than a week left", { expires_at: at(30) }, 23.1, true, false],
    ["a day, just made", { expires_at: at(1) }, 0, false, false],
    ["a day, nearly over", { expires_at: at(1) }, 0.8, true, false],
    ["89 of 100 hosts", { max_uses: 100, uses: 89 }, 0, false, false],
    ["90 of 100 hosts", { max_uses: 100, uses: 90 }, 0, false, true],
    ["no end and no limit", { uses: 5000 }, 9000, false, false],
    ["already revoked", { expires_at: at(1), status: "revoked" as const }, 0.9, false, false],
])("%s", (_, more, now, time, uses) => {
    expect(ending(key(more), now * day)).toEqual({ time, uses });
});
