// The big screen, and the links of the displays on walls.

import type * as api from "@/lib/api/schema.gen";
import { severityRank } from "@/lib/severity";

import type { Host } from "../world/host";
import { world } from "../world/current";
import { DAY, HOUR, OPENED, iso, now } from "../world/time";
import { hostsIn, perProject, projectOf } from "../world/world";
import { USER, VERSION } from "./about";
import { current } from "./alerts";
import { places } from "./places";
import { type Call, DISPLAY, P, Refusal, type Routes, notFound } from "./server";
import { usage } from "./usage";

const average = (all: number[]) => all.reduce((sum, n) => sum + n, 0) / Math.max(1, all.length);

function useOf(all: { host: string; percent: number }[]): api.DisplayUse {
    const percents = all.map((h) => h.percent);
    return {
        hosts: all.length, average: average(percents), over_80: percents.filter((p) => p >= 80).length, over_90: percents.filter((p) => p >= 90).length,
        top: all.toSorted((a, b) => b.percent - a.percent).slice(0, 5),
    };
}

function used(hosts: Host[]): api.DisplayUsage {
    const until = Math.floor(now() / 60) * 60;
    const courses = hosts.map((h) => ({ host: h.facts.name, points: usage(h, until - HOUR, until).points }));
    const last = (of: (p: api.HostMetricsPoint) => number | undefined) =>
        useOf(courses.flatMap(({ host, points }) => {
            const percent = points.length > 0 ? of(points.at(-1)!) : undefined;
            return percent === undefined ? [] : [{ host, percent }];
        }));
    const times = [...new Set(courses.flatMap(({ points }) => points.map((p) => p.at)))].sort((a, b) => a - b);
    const at = (time: number, what: "cpu" | "memory") => average(courses.flatMap(({ points }) => points.find((p) => p.at === time)?.[what]?.avg ?? []));
    return {
        cpu: last((p) => p.cpu?.avg), memory: last((p) => p.memory?.avg), disk: last((p) => Math.max(...Object.values(p.disks ?? {}))),
        hour: times.map((time) => ({ at_ms: time * 1000, cpu: at(time, "cpu"), memory: at(time, "memory") })),
    };
}

const WHAT: Record<string, api.DisplayAlert["what"]> = { cpu_busy: "cpu", memory_used: "memory", disk_full: "disk" };

function display(project: string, names: boolean): api.Display {
    const hosts = hostsIn(project);
    const open = current(project).filter((a) => a.state === "open");
    const there = places(hosts, open);
    const worst = open.toSorted((a, b) => severityRank(b.severity) - severityRank(a.severity) || b.opened_at_ms - a.opened_at_ms).slice(0, 6);
    const shown = used(hosts.filter((h) => h.online));
    if (!names) for (const use of [shown.cpu, shown.memory, shown.disk]) use.top = [];
    return {
        project: projectOf(project).name, names, at_ms: Date.now(), version: VERSION, hosts: hosts.length, online: hosts.filter((h) => h.online).length,
        places: there.places, elsewhere: there.unknown, usage: shown,
        alerts: {
            open: open.length,
            by_severity: Object.fromEntries([...Map.groupBy(open, (a) => a.severity)].map(([s, all]) => [s, all.length])),
            worst: worst.map((a) => {
                const said = a.texts?.title?.[0];
                const what = WHAT[said?.code ?? ""];
                const place = there.places.find((p) => p.city === hosts.find((h) => h.id === a.host_id)?.facts.place.city);
                return {
                    severity: a.severity, kind: a.kind, opened_at_ms: a.opened_at_ms, place: place?.id, ...(names && { host: a.hostname }),
                    ...(what && { what, percent: Number(said?.values?.percent) }),
                };
            }),
        },
    };
}

/** The secret of a link names its project here, and whether it names the hosts. */
const secretOf = (project: string, names: boolean) => `pdl_demo.${project}.${names ? "names" : "none"}`;

const links = perProject(({ displays }): api.DisplayLinkJSON[] =>
    (displays ?? []).map(({ name, names, from }, i) => ({
        id: `pdl_${i}`, name, names, addresses: [], made_by_id: USER.id, made_by: USER.username, created_at: iso(OPENED - (41 - 9 * i) * DAY), last_used_at: iso(now() - 1500 * (i + 1)), last_used_from: from, ends_at: iso(now() + 90 * DAY),
    })),
);

function linked({ headers }: Call): api.Display {
    const [, project = "", names] = (headers.get("Authorization") ?? "").split(".");
    if (!world.projects.some((p) => p.id === project)) throw new Refusal(403, "display_ended", "this display has no access, or not any more");
    return display(project, names === "names");
}

export const displayRoutes: Routes = {
    [`GET ${DISPLAY}`]: linked,
    [`GET ${P}/display`]: ({ at }) => display(at.project!, true),
    [`GET ${P}/displays`]: ({ at }) => ({ displays: links(at.project) }),
    [`POST ${P}/displays`]: async (c: Call): Promise<api.NewDisplayJSON> => {
        const { name, names, addresses = [] } = await c.json<api.CreateDisplayRequest>();
        const id = `pdl_${Math.round(now())}`;
        links(c.at.project).unshift({ id, name, names: names ?? false, addresses, made_by_id: USER.id, made_by: USER.username, created_at: iso(now()), ends_at: iso(now() + 90 * DAY) });
        return { id, secret: secretOf(c.at.project!, names ?? false) };
    },
    [`DELETE ${P}/displays/:display`]: ({ at }) => {
        const all = links(at.project);
        const i = all.findIndex((d) => d.id === at.display);
        if (i < 0) throw notFound("display");
        all.splice(i, 1);
        return undefined;
    },
};
