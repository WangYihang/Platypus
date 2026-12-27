import { expect, it } from "vitest";

import { hopsOf, hopText } from "./hops";
import { SERVER, type TreeHost } from "./hostTree";

const tree = (...hosts: [id: string, parent: string, ms: number][]) => ({
    hosts: hosts.map(([id, parent, ms]) => ({ id, parent, state: "online", link: { a: "", b: "", up: true, rtt_ns: ms * 1e6 } }) as TreeHost),
});
const ms = (hops: ReturnType<typeof hopsOf>) => Object.fromEntries([...hops].map(([id, h]) => [id, h.ns / 1e6]));

it("says of each line how long it takes, not of the whole way", () => {
    expect(ms(hopsOf(tree(["gw", SERVER, 9], ["db", "gw", 242], ["app", "db", 254]), undefined, 0))).toEqual({ gw: 9, db: 233, app: 12 });
    // It cannot be faster than the host in front of it.
    expect(ms(hopsOf(tree(["gw", SERVER, 90], ["db", "gw", 20]), undefined, 0))).toEqual({ gw: 90 });
    expect([hopText(233e6, true), hopText(2e6, true), hopText(2e6, false)]).toEqual(["≈ 233 ms", "<5 ms", "2 ms"]);
});

it("does not blame a line for one in front of it that is measured later", () => {
    const start = hopsOf(tree(["gw", SERVER, 9], ["db", "gw", 12]), undefined, 0);
    const half = hopsOf(tree(["gw", SERVER, 9], ["db", "gw", 242]), start, 60_000);
    expect(ms(half)).toEqual({ gw: 9, db: 3 });
    expect(ms(hopsOf(tree(["gw", SERVER, 239], ["db", "gw", 242]), half, 80_000))).toEqual({ gw: 239, db: 3 });
    // But it is so if it stays.
    expect(ms(hopsOf(tree(["gw", SERVER, 9], ["db", "gw", 243]), half, 120_000)).db).toBe(234);
});
