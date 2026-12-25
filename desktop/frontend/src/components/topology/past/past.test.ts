import { describe, expect, it } from "vitest";

import { nth } from "@/lib/list";
import { t } from "@/i18n";

import { SERVER } from "../hostTree";
import { pictureOfPast } from "../picture";
import { filmOf, timeIn } from "./film";
import { itemsOf } from "./items";
import { changesOf, lastBefore, type Links, linksOf, nextOf, stateAt, wayOf } from "./model";
import { partsOf } from "./parts";
import { placesIn, treeAt } from "./plan";
import { FROM, lab, machinesOf, NIGHT, outage, TO } from "./testdata/links";
import { tell, tellOne, when } from "./words";

const at = (s: number) => NIGHT + s * 1000;
const WINDOW = { from: FROM, to: TO };
const nameOf = (host: string) => host;
const read = (links: ReturnType<typeof outage>["links"]) => linksOf({ links }, machinesOf({ links }));
const said = (links: Links) => {
    const items = itemsOf(changesOf(links, FROM));
    return items.map((item) => [when(t, item), tell({ t, nameOf, items }, item).title, ...tell({ t, nameOf, items }, item).more].join(" | "));
};

describe("an outage of a gateway", () => {
    const links = read(outage().links);

    it("is told in a few entries, with the reason", () => {
        expect(said(links)).toEqual([
            "03:10:00 | gw-01 went offline, and with it 15 hosts connected through it | 14 hosts came back within 9s, now through gw-02 | 2 hosts came back later, the last at 03:40:03",
            "03:10:05 – 03:10:09 | 14 hosts changed to a connection through gw-02 (before: through gw-01) | Reason: gw-01 went offline, interrupted for 5s to 9s, latency up from about 16 ms to about 42 ms",
            "03:40:00 – 03:40:03 | gw-01 came back, and with it 1 host connected through it | Reason: the old connection did not answer, interrupted for 30m",
            "03:41:00 – 03:45:20 | 14 hosts changed to a connection through gw-01 (before: through gw-02) | Reason: a faster way, latency down from about 42 ms to about 16 ms",
        ]);
    });

    it("can be seen at each moment, also who is behind whom", () => {
        const state = stateAt(links, at(603));
        expect([state.get("web-01")?.online, state.get("web-01")?.since, state.get("log-01")?.online]).toEqual([false, at(600), true]);
        expect([...wayOf(stateAt(links, at(700)), "web-01")]).toEqual(["web-01", "gw-02"]);
        expect(stateAt(links, FROM - 1e9).size).toBe(0);
    });

    it("moves no host that keeps its way", () => {
        const [machines, places] = [machinesOf(outage()), placesIn(links, WINDOW)];
        const see = (s: number) => {
            const state = stateAt(links, at(s));
            return { state, ...pictureOfPast(treeAt(state, machines, String), { width: 980, height: 520 }, places).arranged };
        };
        let last = see(0);
        for (const s of [601, 606, 608, 610, 2401, 2500, 2700, 2900]) {
            const next = see(s);
            const strange = next.cards.filter((c) => {
                const old = last.cards.find((o) => o.id === c.id)!;
                return c.id !== SERVER && (old.x !== c.x || old.y !== c.y) && nextOf(last.state.get(c.id)?.link) === nextOf(next.state.get(c.id)?.link);
            });
            expect(strange.map((c) => c.id), `at ${s}`).toEqual([]);
            last = next;
        }
    });

    it("is played from change to change", () => {
        const film = filmOf(itemsOf(changesOf(links, FROM)), at(590), TO);
        expect(film.slice(0, 4)).toEqual([
            { ms: 600, from: at(590), to: at(590) },
            { ms: 500, from: at(590), to: at(600) },
            { ms: 1500, from: at(600), to: at(600) },
            { ms: 500, from: at(600), to: at(605) },
        ]);
        expect(film.find((s) => s.skips)?.skips).toBe(1791_000);
        expect(film.every((s, i) => i === 0 || s.from >= nth(film, i - 1).to)).toBe(true);
        expect([timeIn(film, 850, false).t, timeIn(film, 850, true).t]).toEqual([at(595), at(590)]);
        expect(timeIn(film, 1e9, false)).toEqual({ t: at(2720) });
    });
});

const one = (...links: Partial<ReturnType<typeof outage>["links"][number]>[]) => read(links.map((l) => ({ host_id: "a", way: "direct", start: "", ...l })));
const iso = (s: number) => new Date(at(s)).toISOString();

describe("a single host", () => {
    it.each([
        ["took another way at once", [{ start: iso(-9999), end: iso(10) }, { start: iso(10), way: "another", why: "shorter" }], ["03:00:10 | a changed to a connection through another host (before: direct) | Reason: a way through fewer hosts"]],
        ["was away for less than a second to take another way", [{ start: iso(-9999), end: iso(10) }, { start: iso(10.4), way: "another", why: "lighter" }], ["03:00:10 | a changed to a connection through another host (before: direct) | Reason: a way through a host that carries fewer others, interrupted for less than 1s"]],
        ["was replaced at once by a link of the same way", [{ way: "another", start: iso(-9999), end: iso(10) }, { start: iso(10), way: "another", why: "slow" }], ["03:00:10 | a took another way, still through another host | Reason: the old way had become slow"]],
        ["started again", [{ start: iso(-9999), end: iso(10) }, { start: iso(48), why: "started" }], ["03:00:10 | a went offline | for 38s", "03:00:48 | a came back, connected directly | Reason: the agent started again, interrupted for 38s"]],
        ["is still away, which the server noticed late", [{ start: iso(-9999), end: iso(10), ended_by: "notice" }], ["about 03:00:10 | a went offline | did not come back in this time"]],
        ["is from before the ways were kept", [{ way: "unknown", start: iso(-9999), end: iso(10) }, { way: "unknown", start: iso(10), end: iso(20) }, { start: iso(25) }], ["03:00:20 | a went offline | for 5s", "03:00:25 | a came back | Reason: not known, interrupted for 5s"]],
        ["is new", [{ start: iso(10) }], ["03:00:10 | a connected for the first time"]],
    ] as const)("%s", (_, links, words) => expect(said(one(...links))).toEqual(words));

    it("changed last before the time that is shown", () => {
        expect(lastBefore(one({ start: iso(-9999), end: iso(-5000) }, { start: iso(-4990) }), at(-4000))).toBe(at(-4990));
    });
});

it("a gateway without power was lost when those behind it last heard of it, not when the server noticed", () => {
    const via = { way: "host" as const, via: "gw", start: iso(-9000) };
    const rows = [
        { host_id: "gw", way: "direct" as const, start: iso(-9999), end: iso(40), ended_by: "notice" as const },
        { host_id: "a", ...via, end: iso(6), ended_by: "agent" as const },
        { host_id: "a", way: "direct" as const, start: iso(9), why: "silent" as const },
        { host_id: "b", ...via, end: iso(41), ended_by: "notice" as const },
    ];
    expect(said(read(rows))).toEqual([
        "about 03:00:06 | gw went offline, and with it 2 hosts connected through it | 1 host came back within 3s, now directly connected | 2 hosts did not come back in this time",
        "03:00:09 | a changed to a direct connection (before: through gw) | Reason: gw went offline, interrupted for 3s",
    ]);
});

describe("agents that say what cannot be", () => {
    const late = (host_id: string, via: string, end: number) => ({ host_id, way: "host" as const, via, start: iso(1), end: iso(end), ended_by: "notice" as const });
    const early = { host_id: "z", way: "host" as const, via: "a", start: iso(-9000), end: iso(0), ended_by: "agent" as const };
    it.each([
        ["a host is behind itself", [late("a", "a", 10)]],
        ["two hosts are behind each other", [late("a", "b", 10), late("b", "a", 11)]],
        ["three are in a circle", [late("a", "b", 10), late("b", "c", 11), late("c", "a", 12)]],
    ])("%s", (_, rows) => {
        const links = read([early, ...rows]);
        expect(links.get("a")!.at(-1)!.to).toBe(at(1));
        expect(said(links).length).toBeGreaterThan(0);
        expect(treeAt(stateAt(links, at(1)), machinesOf({ links: rows }), String).hosts).toHaveLength(rows.length);
    });
});

it("a host with too many links is not new with the first one that is told", () => {
    const rows = [{ host_id: "a", way: "direct" as const, start: iso(10), end: iso(20), ended_by: "peer" as const }, { host_id: "a", way: "direct" as const, start: iso(25), why: "ended" as const }];
    const links = linksOf({ links: rows, cut: ["a"] }, machinesOf({ links: rows }));
    expect(said(links).map((s) => s.slice(0, 27))).toEqual(["03:00:20 | a went offline |", "03:00:25 | a came back, con"]);
});

describe("a stop of the server", () => {
    const stopped = { start: iso(-9999), end: iso(0), ended_by: "server" as const };
    const again = (s: number) => ({ start: iso(s), why: "ended" as const });
    const links = read([
        ...["gw", "b"].flatMap((host_id, i) => [{ host_id, way: "direct" as const, ...stopped }, { host_id, way: "direct" as const, ...again(2 + i) }]),
        { host_id: "behind", way: "host", via: "gw", ...stopped }, { host_id: "behind", way: "direct", ...again(4) },
        { host_id: "late", way: "direct", ...stopped }, { host_id: "late", way: "direct", ...again(300) },
        { host_id: "gone", way: "direct", ...stopped },
        // Later, and not because of the stop.
        { host_id: "own", way: "host", via: "gw", start: iso(-9999), end: iso(60) }, { host_id: "own", way: "direct", start: iso(60), why: "direct" },
    ]);

    it("is one entry, besides who takes another way or is long away", () => {
        expect(said(links)).toEqual([
            "03:00:00 – 03:00:04 | The server stopped, which ended the connections of 5 hosts | 3 hosts came back within 4s | 1 host came back later, the last at 03:05:00 | 1 host did not come back in this time",
            "03:00:04 | behind changed to a direct connection (before: through gw) | Reason: the server stopped, interrupted for 4s",
            "03:01:00 | own changed to a direct connection (before: through gw) | Reason: the server can be reached directly",
            "03:05:00 | late came back, connected directly | Reason: the server stopped, interrupted for 5m",
        ]);
    });

    it("leaves the hosts waiting, and offline only those that are not back a minute after the first", () => {
        const see = (s: number) => treeAt(stateAt(links, at(s)), machinesOf({ links: [...links.keys()].map((host_id) => ({ host_id, way: "direct", start: "" })) }), String).hosts.filter((h) => h.id !== "own").map((h) => h.state);
        // b, behind, gone, gw, late
        expect(see(1)).toEqual(["waiting", "waiting", "waiting", "waiting", "waiting"]);
        expect(see(2)).toEqual(["waiting", "waiting", "waiting", "online", "waiting"]);
        expect(see(62)).toEqual(["online", "online", "offline", "online", "offline"]);
    });
});

describe("the lab run with 272 hosts", () => {
    const { links: rows, networks } = lab();
    const links = read(rows);
    const netOf = (host: string) => networks[host]!;
    const items = itemsOf(changesOf(links, FROM), netOf);

    it("is a list that one can read, by network", () => {
        expect(links.size).toBe(272);
        const changes = changesOf(links, FROM);
        expect(items.length).toBeLessThan(changes.length / 10);
        expect(items.reduce((n, i) => n + i.changes.length, 0)).toBe(changes.length);
        const speaker = { t, nameOf, items };
        for (const item of items) {
            expect(tell(speaker, item).title).toMatch(/^Network \S+: \d+ hosts? /);
            for (const c of item.changes) expect(tellOne(speaker, c, item)).not.toBe("");
        }
    });

    it("has a box for each network, none on another, with all hosts", () => {
        const { parts, width, height } = partsOf(links, netOf, WINDOW, { width: 1000, height: 560 });
        expect(parts.flatMap((p) => p.hosts)).toHaveLength(272);
        for (const [i, a] of parts.entries()) {
            expect(a.x >= 0 && a.x + a.width <= width && a.y + a.height <= height).toBe(true);
            for (const b of parts.slice(i + 1)) expect(Math.abs(a.x - b.x) >= a.width || a.y >= b.y + b.height || b.y >= a.y + a.height, `${a.net} on ${b.net}`).toBe(true);
        }
    });
});

it("puts very many networks in rows, which scroll", () => {
    const links = read(Array.from({ length: 200 }, (_, i) => ({ host_id: `h${i}`, way: "direct" as const, start: iso(0) })));
    const { parts, tree, width } = partsOf(links, (h) => `10.0.${h.slice(1)}.0/24`, WINDOW, { width: 1000, height: 560 });
    expect([parts.length, tree, width <= 1000]).toEqual([200, false, true]);
});

it("draws nobody behind himself, whatever the clocks say", () => {
    const rows = [
        { host_id: "a", way: "host" as const, via: "b", start: iso(0) },
        { host_id: "b", way: "host" as const, via: "a", start: iso(0) },
    ];
    const { hosts } = treeAt(stateAt(read(rows), at(1)), machinesOf({ links: rows }), String);
    expect(hosts.map((h) => h.parent)).toContain(SERVER);
});
