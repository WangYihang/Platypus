import { describe, expect, it } from "vitest";

import { arrange, cardIn } from "./arrange";
import { follow } from "./follow";
import { between } from "./glide";
import { type HostTree, SERVER, type TreeHost } from "./hostTree";
import { picture } from "./picture";
import { withPlaces } from "./places";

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

    it("has a dashed place for who is away, and no line to it", () => {
        const all = [{ id: "a", parent: SERVER }, { id: "b", parent: "a" }];
        const { cards, left, lines } = arrange(withPlaces(all, new Map([["b", [SERVER, "a"]]])), ROOM, CARD);
        expect(cards.map((c) => c.id)).toEqual([SERVER, "a", "b"]);
        expect(left.map((l) => l.id)).toEqual(["b"]);
        expect(lines.map((l) => l.to).sort()).toEqual(["a", "b"]);
    });
});

it("takes cards and lines from one picture to the next", () => {
    const from = arrange([{ id: "a", parent: SERVER }, { id: "b", parent: SERVER }], ROOM, CARD);
    const to = arrange([{ id: "a", parent: SERVER }, { id: "b", parent: "a" }], ROOM, CARD);
    expect(between(from, to, 0).cards).toEqual(from.cards);
    const end = between(from, to, 1);
    expect(end.cards).toEqual(to.cards);
    expect(end.lines.map((l) => l.own.at(-1))).toEqual(to.lines.map((l) => l.own.at(-1)));
});
