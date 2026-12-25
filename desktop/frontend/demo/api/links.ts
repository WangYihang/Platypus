import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { hash } from "../world/random";
import { DAY, HOUR, OPENED } from "../world/time";
import { fleet } from "../world/world";

/** A connection of an agent, and through whom it goes. */
export interface Link {
    start: number;
    end?: number;
    through?: string;
    why: NonNullable<api.PastLink["why"]>;
}

const near = (h: Host) => h.project.relayed;
/** The host that another one is connected through while all is well. */
const usual = (h: Host) => (near(h)?.hosts.includes(h.facts.name) ? near(h)!.through : undefined);

/** Those of a host, the last one first. */
export function linksOf(h: Host): Link[] {
    const all = everyDay(h);
    const night = near(h);
    if (!night || night.lost > OPENED - 2 * HOUR || !(usual(h) || h.facts.name === night.through)) return all;
    // What else happened since then is left out, so that the story can be seen.
    const before = all.filter((l) => l.start < night.lost - HOUR).map((l, i) => (i === 0 ? { ...l, end: night.lost } : l));
    const second = night.hosts.indexOf(h.facts.name) + 1;
    if (second === 0) return [{ start: night.back, why: "silent" }, ...before];
    if (night.only.includes(h.facts.name)) return [{ start: night.back + 2 + second, through: usual(h), why: "ended" }, ...before];
    const home = night.back + 140 + second * 34;
    return [{ start: home, through: usual(h), why: "faster" }, { start: night.lost + 4 + second, end: home, through: night.instead, why: "silent" }, ...before];
}

/** Without that night: some lines are worse than others, from a few times a day to once in a week. */
function everyDay(h: Host): Link[] {
    const n = fleet.indexOf(h);
    const newest = Math.max(h.facts.bootedAt + 23, (h.facts.offlineSince ?? OPENED) - Math.floor((0.7 + hash(n, 9) * 19) * HOUR));
    const starts = [newest];
    const days = 0.1 + 3 * hash(h.seed, 10) ** 2;
    for (let i = 1; i < 10; i++) starts.push(starts[i - 1]! - Math.floor((0.6 + hash(n, i)) * days * DAY));
    return starts.filter((at) => at > h.facts.installedAt).map((start, i): Link => {
        // Longer than the moment that it usually takes.
        const away = h.facts.lineFailed && i === 2 ? 47 * 60 : 0;
        return { start, end: i === 0 ? h.facts.offlineSince : starts[i - 1]! - away - 4 - Math.floor(hash(n, i, 3) * 38), through: usual(h), why: "ended" };
    });
}
