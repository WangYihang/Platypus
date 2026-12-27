import { describe, expect, it } from "vitest";

import { type Arranged, scaleOf } from "./arrange";
import { SERVER, type TreeHost } from "./hostTree";
import { MORE, picture } from "./picture";
import { troubledIn } from "./useTroubled";
import { nth } from "@/lib/list";

// The full page says what the hosts use, the overview does not.
const FULL = { width: 1260, height: 560, usage: true };
const CARD = { width: 880, height: 320, usage: false };
const PHONE = { width: 318, height: 430, usage: true };
const draw = (hosts: TreeHost[], room: typeof FULL, high: string[] = []) => picture({ hosts }, room, room.usage, new Set(high));

const host = (id: string, parent = SERVER, state: TreeHost["state"] = "online", last_seen_at = "2026-01-01T00:00:00Z") =>
    ({ id, name: id, parent, state, machine: { last_seen_at } }) as TreeHost;
const many = (n: number) => Array.from({ length: n }, (_, i) => host(`h${String(i).padStart(4, "0")}`));
const ids = (a: Arranged) => a.cards.map((c) => c.id);
const at = (a: Arranged, id: string) => a.cards.find((c) => c.id === id)!;

/** No two cards touch, all are inside, and each line ends at its card. */
function expectTidy(a: Arranged) {
    const { width, height } = a.card;
    for (const [i, c] of a.cards.entries()) {
        expect(c.x).toBeGreaterThanOrEqual(0);
        expect(c.x + width).toBeLessThanOrEqual(a.width);
        expect(c.y + height).toBeLessThanOrEqual(a.height);
        for (const d of a.cards.slice(i + 1)) {
            expect(Math.abs(c.x - d.x) >= width || Math.abs(c.y - d.y) >= height, `${c.id} on ${d.id}`).toBe(true);
        }
    }
    expect(a.lines.map((l) => l.to).sort()).toEqual(ids(a).filter((id) => id !== SERVER).sort());
    for (const { to, shared, own } of a.lines) {
        const card = at(a, to);
        const end = own.at(-1)!;
        expect([{ x: card.x, y: card.y + height / 2 }, { x: card.x + width / 2, y: card.y }]).toContainEqual(end);
        if (shared.length > 0) expect(own[0]).toEqual(shared.at(-1));
        // Only across and down.
        const way = [...shared, ...own.slice(shared.length > 0 ? 1 : 0)];
        way.slice(1).forEach((p, i) => expect(p.x === nth(way, i).x || p.y === nth(way, i).y).toBe(true));
    }
}

describe("picture", () => {
    it.each([1, 2, 3, 12, 50, 300, 5000])("is tidy and the same each time, for %i hosts in every room", (n) => {
        for (const room of [FULL, CARD, PHONE]) {
            const { arranged, rest } = draw(many(n), room);
            expectTidy(arranged);
            expect(draw(many(n), room).arranged).toEqual(arranged);
            const own = ids(arranged).filter((id) => id !== SERVER && id !== MORE);
            expect(own.length + rest.length).toBe(n);
            expect(ids(arranged).includes(MORE)).toBe(rest.length > 0);
            expect(scaleOf(arranged, room)).toBeGreaterThanOrEqual(0.75);
        }
    });

    it("puts three hosts in a row below the middle of the server", () => {
        const { arranged } = draw(many(3), CARD);
        const [a, b, c] = [at(arranged, "h0000"), at(arranged, "h0001"), at(arranged, "h0002")];
        expect(new Set([a.y, b.y, c.y]).size).toBe(1);
        expect(at(arranged, SERVER).x).toBe(b.x);
        expect(b.x - a.x).toBe(c.x - b.x);
    });

    it("has room for eight hosts on the overview of a phone, two behind another", () => {
        const hosts = [...many(6), host("x", "h0005"), host("y", "h0005")];
        expect(draw(hosts, { width: 316, height: 360, usage: false }).rest).toEqual([]);
    });

    it("fills columns of the same height in the order given", () => {
        const { arranged } = draw(many(12), CARD);
        const columns = [...Map.groupBy(arranged.cards.slice(1), (c) => c.x).values()];
        expect(columns.map((c) => c.length)).toEqual([4, 4, 4]);
        expect(columns.flat().map((c) => c.id)).toEqual(many(12).map((h) => h.id));
    });

    it("shows all of 36 hosts on the full page of a laptop", () => {
        expect(draw(many(36), FULL).rest).toEqual([]);
    });

    it("puts the hosts behind another one below it and to its right", () => {
        const { arranged } = draw([host("a"), host("b", "a"), host("c", "b"), host("d")], CARD);
        expectTidy(arranged);
        const [a, b, c] = [at(arranged, "a"), at(arranged, "b"), at(arranged, "c")];
        expect([b.x > a.x, b.y > a.y, c.x > b.x, c.y > b.y]).toEqual([true, true, true, true]);
    });

    it("gives many hosts behind one more than one column", () => {
        const { arranged, rest } = draw([host("gw"), ...many(12).map((h) => ({ ...h, parent: "gw" }))], FULL);
        expectTidy(arranged);
        expect(rest).toEqual([]);
        expect(new Set(arranged.cards.map((c) => c.x)).size).toBeGreaterThan(3);
    });

    it("gives a host all of its line that no other shares", () => {
        const own = (a: Arranged, id: string) => a.lines.find((l) => l.to === id)!;
        const one = draw(many(1), CARD).arranged;
        expect(one.lines[0]?.shared).toEqual([]);
        expect(one.lines[0]?.own[0]?.y).toBe(one.card.height);
        // From the branch to the card, also below another host.
        const { arranged } = draw([...many(12), host("x", "h0003"), host("y", "h0003")], FULL);
        for (const id of ["h0000", "h0001", "x", "y"]) {
            const line = own(arranged, id);
            expect(at(arranged, id).x - nth(line.own, 0).x).toBe(36);
            expect(line.shared.length).toBeGreaterThan(1);
        }
    });

    it("shows who waits, then who uses much, then who went offline last, when not all fit, each with its way", () => {
        const gone = (id: string, day: string, parent = SERVER) => host(id, parent, "offline", `2026-01-${day}T00:00:00Z`);
        const hosts = [gone("a", "03"), gone("b", "09"), ...many(300), gone("x", "05", "h0200"), host("y", SERVER, "pending")];
        const { arranged, rest } = draw(hosts, CARD, ["h0100", "h0007"]);
        const order = ids(arranged);
        expect(order.slice(1, 6)).toEqual(["y", "h0007", "h0100", "b", "a"]);
        // By name as ever when all fit.
        expect(ids(draw(many(12), CARD, ["h0009"]).arranged).slice(1)).toEqual(many(12).map((h) => h.id));
        expect(order).toEqual(expect.arrayContaining(["x", "h0200"]));
        expect(order.at(-1)).toBe(MORE);
        expect(rest.every((h) => h.state === "online")).toBe(true);
        expectTidy(arranged);
    });

    it("shows on a phone the carriers in trouble, of many hosts", () => {
        const hosts = [...many(300), ...["gw-1", "gw-2", "gw-3"].map((id) => host(id)), host("x", "gw-1"), host("y", "gw-3"), host("z", "h0000", "offline")];
        const at = (over: Partial<Parameters<typeof troubledIn>[0]> = {}) => troubledIn({ tree: { hosts }, places: new Map([["y", ["gw-2", "gw-3"]]]), news: new Map(), hops: new Map(), ...over });
        expect(at()).toEqual(new Set());
        const slow = at({ hops: new Map([["gw-1", { parent: SERVER, ns: 380e6 }], ["h0009", { parent: SERVER, ns: 380e6 }]]) });
        expect([...slow]).toEqual(["gw-1"]);
        const change = at({ news: new Map([["y", { kind: "moved", at: 0 }]]) });
        expect([...change].sort()).toEqual(["gw-2", "gw-3"]);
        const first = new Set([...slow, ...change]);
        expect(ids(picture({ hosts }, PHONE, true, new Set(), { places: new Map(), first }).arranged)).toEqual(expect.arrayContaining(["gw-1", "gw-2", "gw-3"]));
    });
});
