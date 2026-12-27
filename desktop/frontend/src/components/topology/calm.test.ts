import { describe, expect, it } from "vitest";

import { arrange, arrangeIn, cardIn } from "./arrange";
import { brokenOf, waitsForMore } from "./broken";
import { follow } from "./follow";
import { type HostTree, SERVER, type TreeHost } from "./hostTree";
import { picture } from "./picture";
import { withPlaces } from "./places";
import { between, END_MS, GLIDE_MS, HOLD_MS, stageOf } from "./stage";

const ROOM = { width: 1260, height: 560 };
const CARD = cardIn(ROOM, false);
const host = (id: string, parent = SERVER, state: TreeHost["state"] = "online") =>
    ({ id, name: id, parent, state, machine: { last_seen_at: "" }, link: state === "online" ? {} : undefined }) as TreeHost;
const names = (what: string, n: number) => Array.from({ length: n }, (_, i) => `${what}-${String(i + 1).padStart(2, "0")}`);
const tree = (...hosts: TreeHost[]): HostTree => ({ hosts: hosts.toSorted((a, b) => (a.name < b.name ? -1 : 1)), others: [] });

const DIRECT = names("app", 4).map((id) => host(id));
const FIRST = [host("gw-01"), host("gw-02"), ...DIRECT, ...names("db", 4).map((id) => host(id, "gw-02")), ...names("web", 14).map((id) => host(id, "gw-01"))];
/** gw-01 is lost, and the first n behind it are at gw-02. */
const fault = (n: number) =>
    tree(...FIRST.map((h) => {
        if (h.id === "gw-01") return host("gw-01", SERVER, "offline");
        if (h.parent !== "gw-01") return h;
        return Number(h.id.slice(-2)) <= n ? host(h.id, "gw-02") : host(h.id, SERVER, "offline");
    }));

describe("a topology that changes", () => {
    it("keeps what is offline where it was, and lights only what changed", () => {
        const now = follow(fault(1), follow(tree(...FIRST), undefined, new Map(), 0), new Map(), 1000);
        const of = (id: string) => now.tree.hosts.find((h) => h.id === id)!;
        expect([of("web-01").parent, of("web-02").parent]).toEqual(["gw-02", "gw-01"]);
        expect(now.places.get("web-01")).toEqual(["gw-01", "gw-02"]);
        expect([now.news.get("web-01")?.kind, now.news.get("web-02")?.kind, now.news.get("db-01")]).toEqual(["moved", "lost", undefined]);
        const later = follow(fault(1), now, new Map(), 60_000);
        expect([later.news.size, later.places]).toEqual([0, now.places]);
    });

    it("does not light a stop of the server, but who has not come back after it", () => {
        const all = (state: TreeHost["state"]) => tree(host("a", SERVER, state), host("b", SERVER, state === "waiting" ? state : "offline"));
        const start = follow(tree(host("a"), host("b")), undefined, new Map(), 0);
        const stopped = follow(all("waiting"), start, new Map(), 1);
        const after = follow(all("online"), stopped, new Map(), 2);
        expect([stopped.news.size, [...after.news].map(([id, n]) => `${id} ${n.kind}`)]).toEqual([0, ["b lost"]]);
    });

    it("puts what was offline from the start behind whom it was last, but in no circle", () => {
        const was = new Map([["a", "b"], ["b", "a"], ["c", "gone"], ["d", "a"]]);
        const { hosts } = follow(tree(...["a", "b", "c", "d"].map((id) => host(id, SERVER, "offline"))), undefined, was, 0).tree;
        expect(hosts.map((h) => h.parent)).toEqual(["b", SERVER, SERVER, "a"]);
    });

    it("keeps the place of a host for an hour, and until something moves", () => {
        const start = follow(tree(host("a"), host("b")), undefined, new Map(), 0);
        const away = follow(tree(host("a"), host("b", "a")), start, new Map(), 0);
        const quiet = follow(tree(host("a"), host("b", "a")), away, new Map(), 5e6);
        expect(quiet.places.get("b")).toEqual([SERVER, "a"]);
        const moved = follow(tree(host("a"), host("b", "a"), host("c")), quiet, new Map(), 5e6);
        expect(moved.places.get("b")).toEqual(["a"]);
    });

    it("moves only the hosts that go elsewhere, unless the picture would become too small", () => {
        let known = follow(tree(...FIRST), undefined, new Map(), 0);
        let last = picture(known.tree, ROOM, false, new Set(), known).arranged;
        const strange = [0, 1, 5, 9, 14].map((n) => {
            known = follow(fault(n), known, new Map(), n);
            const next = picture(known.tree, ROOM, false, new Set(), { places: known.places, last }).arranged;
            const moved = next.cards.filter((c) => {
                const old = last.cards.find((o) => o.id === c.id)!;
                return old.x !== c.x || old.y !== c.y;
            });
            last = next;
            // The server stays above the middle.
            return moved.filter((c) => c.id !== SERVER && !known.news.has(c.id)).length;
        });
        expect(strange).toEqual([0, 0, 0, 5, 0]);
    });

    it("moves nobody else when a host goes with all that were behind it", () => {
        const home = [host("a"), host("a-1", "a"), host("a-2", "a"), host("b"), host("b-1", "b"), host("c"), host("c-1", "c"), host("c-2", "c")];
        const start = follow(tree(...home), undefined, new Map(), 0);
        const gone = follow(tree(...home.map((h) => (h.id.startsWith("a") ? host(h.id, "c") : h))), start, new Map(), 1);
        const [before, after] = [start, gone].map(({ tree: { hosts }, places }) => arrangeIn(withPlaces(hosts, places), 4, CARD));
        const at = ({ cards }: typeof before & object, id: string) => { const { x, y } = cards.find((c) => c.id === id)!; return { x, y }; };
        expect(["b", "b-1", "c", "c-1"].map((id) => at(after!, id))).toEqual(["b", "b-1", "c", "c-1"].map((id) => at(before!, id)));
        expect(after!.left.map(({ id, x, y }) => ({ id, x, y }))).toEqual(["a", "a-1", "a-2"].map((id) => ({ id, ...at(before!, id) })));
    });

    it("keeps a carrier in its column when all behind it have gone to the next one", () => {
        const behind = names("web", 9);
        const at = (n: number) => tree(host("ci-01"), host("gw-01"), host("gw-02"), ...behind.map((id, i) => host(id, i < n ? "gw-02" : "gw-01")));
        const room = { width: 1264, height: 456 };
        let known = follow(at(0), undefined, new Map(), 0);
        let last = picture(known.tree, room, true, new Set(), known).arranged;
        for (const n of [4, 9]) {
            known = follow(at(n), known, new Map(), n);
            last = picture(known.tree, room, true, new Set(), { places: known.places, last }).arranged;
            const [ci, one, two] = ["ci-01", "gw-01", "gw-02"].map((id) => last.cards.find((c) => c.id === id)!);
            expect([one!.y, two!.y]).toEqual([ci!.y, ci!.y]);
            expect([ci!.x < one!.x, one!.x < two!.x]).toEqual([true, true]);
        }
    });

    it("has a dashed place for who is away, and no line to it", () => {
        const all = [{ id: "a", parent: SERVER }, { id: "b", parent: "a" }];
        const { cards, left, lines } = arrange(withPlaces(all, new Map([["b", [SERVER, "a"]]])), ROOM, CARD);
        expect(cards.map((c) => c.id)).toEqual([SERVER, "a", "b"]);
        expect(left.map((l) => l.id)).toEqual(["b"]);
        expect(lines.map((l) => l.to).sort()).toEqual(["a", "b"]);
    });
});

describe("a change on its way", () => {
    const parents = (...pairs: [string, string][]) => new Map(pairs);
    const pictureOf = (of: ReadonlyMap<string, string>) => arrange([...of].map(([id, parent]) => ({ id, parent })), ROOM, CARD);
    const before = parents(["a", SERVER], ["b", SERVER], ["c", "a"], ["d", "a"], ["e", "c"]);
    const after = parents(["a", "b"], ["b", SERVER], ["c", "b"], ["d", "b"], ["e", "c"]);
    const [from, to] = [pictureOf(before), pictureOf(after)];
    const stage = stageOf(from, to, before, after, false);

    it("holds who goes in its place, and then takes one after the other to the new one", () => {
        expect([...stage.goes.keys()]).toHaveLength(3);
        expect(Math.min(...stage.goes.values())).toBeGreaterThanOrEqual(HOLD_MS);
        expect(new Set(stage.goes.values()).size).toBe(3);
        // Who is behind one that goes comes with it.
        expect(stage.starts.get("e")).toBe(stage.goes.get("c"));
        const held = between(from, to, stage, HOLD_MS);
        expect(held.cards.toSorted((a, b) => (a.id < b.id ? -1 : 1))).toEqual(from.cards.toSorted((a, b) => (a.id < b.id ? -1 : 1)));
        expect(between(from, to, stage, stage.end)).toEqual(to);
    });

    it("is over soon, however many go", () => {
        const many = names("web", 80);
        const [a, b] = ["gw-01", "gw-02"].map((gw) => parents(["gw-01", SERVER], ["gw-02", SERVER], ...many.map((id): [string, string] => [id, gw])));
        expect(stageOf(pictureOf(a!), pictureOf(b!), a!, b!, false).end).toBeLessThanOrEqual(END_MS);
    });

    it("does not hold anything if no host goes elsewhere, or in the past", () => {
        expect(stageOf(from, to, after, after, false)).toMatchObject({ room: 0, end: GLIDE_MS });
        expect(stageOf(from, to, before, after, true)).toMatchObject({ room: 0, end: GLIDE_MS });
    });

    it("draws the connection that failed first apart from those that failed with it, and none that left for a better one", () => {
        const hosts = [host("a", "b"), host("b"), host("c", "a", "offline"), host("d", "b")];
        const seen = { tree: tree(...hosts), news: new Map([["a", { kind: "moved", at: 0 }], ["c", { kind: "lost", at: 0 }], ["d", { kind: "moved", at: 0 }]] as const), failed: new Set(["a", "b"]), held: parents(["a", SERVER], ["d", "a"]) };
        expect([...brokenOf(seen, 1)]).toEqual([["a", { first: true, at: undefined }], ["c", { first: false, at: 0 }]]);
        expect(waitsForMore(seen)).toBe(true);
        expect(waitsForMore({ ...seen, failed: new Set() })).toBe(false);
    });
});
