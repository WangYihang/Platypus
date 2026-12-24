import type * as api from "@/lib/api/schema.gen";

import { hash } from "../world/random";
import { DAY, HOUR, OPENED, iso, now } from "../world/time";
import { fleet, hostsIn } from "../world/world";
import { VERSION } from "./about";
import { has, lets, page } from "./pages";
import { type Call, HOST, P, type Routes } from "./server";

/** The connections of the agents: the open one of each, and earlier ones that ended for a moment. */
export const sessions: api.SessionView[] = fleet.flatMap((h, n) => {
    const newest = Math.max(h.facts.bootedAt + 23, (h.facts.offlineSince ?? OPENED) - Math.floor((0.7 + hash(n, 9) * 19) * HOUR));
    const starts = [newest];
    // Some lines are worse than others: from a few times a day to once in a week.
    const days = 0.1 + 3 * hash(h.seed, 10) ** 2;
    for (let i = 1; i < 10; i++) starts.push(starts[i - 1]! - Math.floor((0.6 + hash(n, i)) * days * DAY));
    return starts.filter((at) => at > h.facts.installedAt).map((at, i): api.SessionView => {
        // Longer than the moment that it usually takes.
        const away = h.facts.lineFailed && i === 2 ? 47 * 60 : 0;
        const end = i === 0 ? h.facts.offlineSince : starts[i - 1]! - away - 4 - Math.floor(hash(n, i, 3) * 38);
        return {
            id: `session-${h.facts.name}-${i}`, project_id: h.project.id, host_id: h.id, host_name: h.facts.name, group_dispatch: false,
            ingress_addr: "platypus.example.com:443", user: "root", remote_addr: `${h.facts.publicIP ?? h.facts.ip}:${34_000 + Math.floor(hash(n, i, 4) * 26_000)}`, version: VERSION, connected_at: iso(at),
            ...(end !== undefined && { disconnected_at: iso(end) }),
        };
    });
}).sort((a, b) => (a.connected_at < b.connected_at ? 1 : -1));

function stats(project?: string): api.SessionStats {
    const hosts = hostsIn(project);
    const since = now() - DAY;
    const recent = sessions.filter((s) => s.project_id === project && Date.parse(s.connected_at) / 1000 > since);
    const hour = Math.floor(now() / HOUR);
    const count = (id: string) => recent.filter((s) => s.host_id === id).length;
    return {
        since: iso(since), total: recent.length, live: hosts.filter((h) => h.online).length,
        hourly: Array.from({ length: 24 }, (_, i) => {
            const start = (hour - 23 + i) * HOUR;
            return { start: iso(start), count: recent.filter((s) => Math.floor(Date.parse(s.connected_at) / 1000 / HOUR) * HOUR === start).length };
        }),
        top_hosts: hosts.map((h) => ({ host_id: h.id, hostname: h.facts.name, alias: "", count: count(h.id) })).filter((h) => h.count > 0).sort((a, b) => b.count - a.count).slice(0, 5),
        recent: recent.slice(0, 5).map((s) => ({ session_id: s.id, host_id: s.host_id, hostname: s.host_name ?? "", alias: "", closed: !!s.disconnected_at, at: s.disconnected_at ?? s.connected_at })),
    };
}

function list({ at, query }: Call) {
    const live = query.get("live");
    const since = Date.parse(query.get("since") ?? "") || 0;
    const found = sessions.filter(
        (s) => s.project_id === at.project && (live === null || (live === "true") === !s.disconnected_at) && Date.parse(s.connected_at) >= since && lets(query, "host_id", s.host_id) && lets(query, "user", s.user) && has(query, s.host_name, s.remote_addr, s.id),
    );
    if (query.get("sort") === "connected_at" && query.get("desc") !== "true") found.reverse();
    const { items, ...more } = page(found, query);
    return { sessions: items, ...more };
}

export const sessionRoutes: Routes = {
    [`GET ${P}/sessions`]: list,
    [`GET ${P}/sessions/stats`]: ({ at }) => stats(at.project),
    [`GET ${HOST}/sessions`]: ({ at }) => ({ sessions: sessions.filter((s) => s.host_id === at.host) }),
};
