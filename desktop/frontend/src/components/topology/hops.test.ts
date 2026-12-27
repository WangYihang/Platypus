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

it("says nothing of a line behind a host that changed its way, until the host behind it has followed", () => {
    const at = (z: number, m: number, ms: number) => {
        const { hosts } = tree(["g1", SERVER, 52], ["g2", SERVER, 1], ["m", "g2", 2], ["z", "m", ms]);
        const since = { m, z } as Record<string, number>;
        return { hosts: hosts.map((h) => ({ ...h, machine: { sessions: [{ active: true, connected_at: new Date((since[h.id] ?? 1) * 1000).toISOString() }] } }) as TreeHost) };
    };
    // z is still behind g1, which is slow.
    const old = hopsOf(at(100, 1000, 53), undefined, 1_100_000);
    expect(ms(old)).toEqual({ g1: 52, g2: 1, m: 1 });
    expect(ms(hopsOf(at(1120, 1000, 3), old, 1_121_000)).z).toBe(1);
    // After a restart of the server z may have been there before m.
    expect(ms(hopsOf(at(998, 1000, 3), old, 1_300_000)).z).toBe(1);
});
