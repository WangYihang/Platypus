import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { t } from "@/i18n";
import type { PastLink } from "@/lib/api";

import type { TreeHost } from "../hostTree";
import { type Item, itemsOf } from "./items";
import { changesOf, linksOf } from "./model";
import { isAfter, slowWay } from "./slow";
import { failedIn, latestOf } from "./story";
import { machinesOf, NIGHT } from "./testdata/links";
import { tell, tellSlow, whyNow } from "./words";

const iso = (s: number) => new Date(NIGHT + s * 1000).toISOString();
const by = (via: string) => (via ? { way: "host" as const, via } : { way: "direct" as const });
/** The line from gw to the server is cut at 0, and all behind it find another way. */
const cut = (host_id: string, was: string, end: number, via: string, why: PastLink["why"], ms = 14): PastLink[] => [
    { host_id, ...by(was), start: iso(-9000), end: iso(0), ended_by: "agent", rtt_ms: 5 },
    { host_id, ...by(via), start: iso(end), why, rtt_ms: ms },
];
const FAULT = [...cut("gw", "", 1.2, "web", "silent"), ...cut("a", "gw", 1.9, "web", "ended"), ...cut("b", "gw", 3.8, "c", "silent"), { host_id: "web", ...by(""), start: iso(-9000) }, { host_id: "c", ...by("web"), start: iso(-9000) }];

function read(rows: PastLink[], until = 60) {
    const links = linksOf({ links: rows.filter((l) => l.start <= iso(until)) }, machinesOf({ links: rows }));
    const changes = changesOf(links, NIGHT - 60_000);
    const speaker = { t, nameOf: (id: string) => id, items: itemsOf(changes), live: true };
    const told = () => { const { title, more } = tell(speaker, latestOf(speaker.items)!); return [title, ...more]; };
    return { links, items: speaker.items, told, why: (host: string) => { const now = whyNow(speaker, links.get(host)?.at(-1), changes); return now && [now.title, ...now.more]; } };
}

beforeEach(() => void vi.useFakeTimers({ toFake: ["Date"], now: NIGHT + 60_000 }));
afterEach(() => void vi.useRealTimers());

it("tells a fault as one line, with the connection that failed and where all went", () => {
    const cause = "gw lost its connection to the server, and with it 2 hosts connected through it";
    expect(read(FAULT, 1.5).told()).toEqual([cause, "1 host came back within 2s, now through web", "2 hosts not back yet"]);
    expect(read(FAULT).told()).toEqual([cause, "3 hosts came back within 4s, 2 hosts now through web, 1 host now through c"]);
    // Nobody knows yet whether the host is gone or only its connection.
    expect(read(FAULT, 0.5).told()).toEqual(["gw went offline, and with it 2 hosts connected through it", "3 hosts not back yet"]);
});

it("tells next what is not a consequence of it", () => {
    const back = { ...FAULT[1]!, end: iso(40) };
    const { links, told } = read([FAULT[0]!, back, ...FAULT.slice(2), { host_id: "gw", ...by(""), start: iso(40), why: "direct", rtt_ms: 5 }]);
    expect(told()).toEqual(["gw changed to a direct connection (before: through web)", "Reason: the server can be reached directly, latency down from 14 ms to 5 ms"]);
    expect([...failedIn(links)].sort()).toEqual(["a", "b"]);
});

it("leads with who is back, and then with those that returned to it", () => {
    const gone = [cut("gw", "", 900, "", "silent", 5), cut("a", "gw", 0.9, "web", "ended"), cut("b", "gw", 3, "web", "ended")].flat();
    const rest = FAULT.slice(6);
    expect(read([...gone.filter((l) => l.host_id !== "gw" || l.end), ...rest]).told()).toEqual([
        "gw went offline, and with it 2 hosts connected through it", "2 hosts came back within 3s, now through web", "1 host not back yet",
    ]);
    const back = cut("gw", "", 20, "", "silent", 5);
    const others = gone.filter((l) => l.host_id !== "gw");
    expect(read([...back, ...others, ...rest]).told()).toEqual(["gw came back, connected directly", "Reason: the old connection did not answer, interrupted for 20s"]);
    const home = others.map((l, i) => (l.end ? l : { ...l, end: iso(25 + i) }));
    const returned = ["a", "b"].map((host_id, i): PastLink => ({ host_id, ...by("gw"), start: iso(26 + 2 * i), why: "faster", rtt_ms: 5 }));
    const all = [...back, ...home, ...returned, ...rest];
    expect(read(all).told()).toEqual(["gw came back, and 2 hosts returned to it", "interrupted for 20s", "Reason: a faster way, latency down from about 14 ms to about 5 ms"]);
    // The same hosts go there a second time: another entry, not the end of the first one.
    const again = all.map((l) => (returned.includes(l) ? { ...l, end: iso(40) } : l));
    const second = ["a", "b"].map((host_id): PastLink => ({ host_id, ...by("web"), start: iso(40), why: "slow", better: { was_rtt_ms: 380, rtt_ms: 25, was_load: 1, load: 1 } }));
    expect(read([...again, ...second]).told()).toEqual(["2 hosts changed to a connection through web (before: through gw)", "Reason: the old way had become slow, latency down from about 380 ms to about 25 ms"]);
});

it("tells of a slow way that nobody has left, until something else happens", () => {
    const rows: PastLink[] = [{ host_id: "gw", ...by(""), start: iso(-9000), rtt_ms: 6 }, { host_id: "a", ...by("gw"), start: iso(-9000), rtt_ms: 8 }];
    const { links, items } = read(rows);
    const slow = (gw: number, behind = "gw") => {
        const hosts = [{ id: "gw", parent: "", link: { rtt_ns: gw * 1e6 } }, { id: "a", parent: behind, link: { rtt_ns: (gw + 2) * 1e6 } }] as TreeHost[];
        return slowWay({ hosts }, new Map([["gw", { parent: "", ns: gw * 1e6 }]]), links);
    };
    const now = slow(380)!;
    expect(tellSlow({ t, nameOf: (id) => id, items }, now)).toEqual({ title: "The connection of gw is slow, and with it that of 1 host connected through it", more: ["6 ms when it was made, now 380 ms"] });
    expect([slow(90), slow(380, "")]).toEqual([undefined, undefined]);
    const item = { from: 0, to: 10, changes: [] } as unknown as Item;
    expect([isAfter(undefined, now, 5), isAfter(item, now, 20), isAfter(item, now, 5)]).toEqual([false, false, true]);
});

it("tells a slow way with what was measured, also as one line", () => {
    const slow = (host: string, was: string, end: number, via: string, a: number, b: number): PastLink[] =>
        cut(host, was, end, via, "slow", b).map((l, i) => (i === 0 ? { ...l, end: iso(end) } : { ...l, better: { was_rtt_ms: a, rtt_ms: b, was_load: 5, load: 3 } }));
    const gw = slow("gw", "", 0, "web", 238, 14);
    expect(read([...gw, ...slow("a", "gw", 2, "web", 240, 15), ...slow("b", "gw", 3, "c", 250, 22), ...FAULT.slice(6)]).told()).toEqual([
        "gw took another way, and so did 2 hosts connected through it",
        "Reason: the old way had become slow, latency down from about 240 ms to about 15 ms",
        "2 hosts now through web, 1 host now through c",
    ]);
    // An older agent does not say it, and the server had not noticed yet.
    const { better: _, ...older } = gw[1]!;
    expect(read([gw[0]!, older, ...FAULT.slice(6)]).told()[1]).toBe("Reason: the old way had become slow");
    const lighter = { ...gw[1]!, why: "lighter" as const, better: { was_rtt_ms: 14, rtt_ms: 14, was_load: 40, load: 12 } };
    expect(read([gw[0]!, lighter, ...FAULT.slice(6)]).told()[1]).toBe("Reason: a way through a host that carries fewer others, the busiest host on the way carries 12 connections, before 40");
});

it("says of a host why it is on its way, and never guesses", () => {
    const { why } = read(FAULT);
    expect(why("a")).toEqual(["On this way since 03:00:01", "Reason: gw lost its connection", "before: through gw", "interrupted for 1s", "latency up from 5 ms to 14 ms"]);
    expect(why("web")!.slice(1)).toEqual(["Reason: not known"]);
    expect(read(FAULT, 0.5).why("a")).toBeUndefined();
});
