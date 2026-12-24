import type * as api from "@/lib/api/schema.gen";

import { baseMAC, macOf, networkOf } from "../world/address";
import type { Host } from "../world/host";
import { type Machine, machine } from "../world/machines";
import { DAY, OPENED, now } from "../world/time";
import { hostsIn, linuxIn, perProject } from "../world/world";
import { USER } from "./about";
import { type Audit, auditRoutes, collectedAt } from "./audits";
import { has, lets, page } from "./pages";
import { type Call, P, type Routes, notFound } from "./server";

/** What is on the networks of a project and has no agent. */
const othersIn = perProject((p) => p.machines);

/** Those that run an agent are neighbours too. */
const agents = (project: string): (Machine & { host: Host })[] => hostsIn(project).map((host) => ({ ...machine(host.facts.ip), mac: baseMAC(host), host, firstSeen: Math.max(host.facts.installedAt, OPENED - 205 * DAY + host.seed * 3331), quiet: now() - host.lastSeen() + 20 + host.seed * 7 }));

const all = (project = ""): (Machine & { host?: Host })[] => [...agents(project), ...othersIn(project)];
const stateOf = ({ host, router, note }: Machine & { host?: Host }) => (host ? "agent" : router ? "router" : note ? "expected" : "no_agent");
const seen = (h: Host, m: Machine) => networkOf(m.ip) === networkOf(h.facts.ip) && m.ip !== h.facts.ip;
const macOfMachine = ({ ip, mac }: Machine) => mac ?? macOf(ip);
const facts = (m: Machine & { host?: Host }) => ({ mac: macOfMachine(m), state: stateOf(m), ...(m.madeUp && { made_up: true }), ...(m.router && { router: true }), ...(m.note && { note: m.note }), ...(m.host && { host_id: m.host.id, host_name: m.host.facts.name }) }) satisfies Partial<api.NetworkMachine>;

const neighboursOf = (h: Host): api.Neighbour[] =>
    all(h.project.id).filter((m) => seen(h, m)).map((m) => {
        const last = Math.min(collectedAt(h), now() - m.quiet) - (m.ip.length % 7);
        return { ...facts(m), interface: "eth0", addresses: [{ address: m.ip, last_seen_unix: last }], last_seen_unix: last };
    });

const neighbours: Audit<api.Neighbour & { flags?: api.AuditFlag[]; user?: string }> = { name: "neighbours", path: "neighbours", list: "items", items: neighboursOf, type: () => "neighbour", evidence: () => "" };

function machines({ at, query }: Call): api.NetworkMachines {
    const views = all(at.project).flatMap((m): (api.NetworkMachine & { state: string })[] => {
        const by = linuxIn(at.project).filter((h) => seen(h, m));
        if (by.length === 0) return [];
        const last = now() - m.quiet;
        return [{
            ...facts(m), addresses: [{ address: m.ip, first_seen_unix: m.firstSeen, last_seen_unix: last }], first_seen_unix: m.firstSeen, last_seen_unix: last,
            seen_by: by.slice(0, 5).map((h) => ({ id: h.id, name: h.facts.name })), seen_by_total: by.length, ...(m.markedAt && { marked_by: m.by, marked_at_unix: m.markedAt }),
        }];
    }).filter((m) => has(query, m.mac, m.note, m.host_name, ...m.addresses.map((a) => a.address)));
    const by = query.get("sort") === "first_seen" ? "first_seen_unix" : "last_seen_unix";
    const down = query.get("desc") === "false" ? -1 : 1;
    const { items, next_cursor } = page(views.filter((m) => lets(query, "state", m.state)).sort((a, b) => down * (b[by] - a[by])), query);
    const counts = Object.fromEntries([...Map.groupBy(views, (m) => m.state)].map(([state, of]) => [state, of.length]));
    return { machines: items, next_cursor, counts, kept: all(at.project).length, limit: 10_000, collecting: true, can_mark: true };
}

export const neighbourRoutes: Routes = {
    ...auditRoutes(neighbours),
    [`GET ${P}/network-machines`]: machines,
    [`PUT ${P}/network-machines/:mac`]: async (c) => {
        const { expected, note } = await c.json<{ expected: boolean; note: string }>();
        const found = othersIn(c.at.project).find((m) => macOfMachine(m) === c.at.mac);
        if (!found) throw notFound("machine");
        Object.assign(found, expected ? { note: note || " ", by: USER.username, markedAt: now() } : { note: undefined, by: undefined, markedAt: undefined });
        return {};
    },
};
