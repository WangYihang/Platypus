import type * as api from "@/lib/api/schema.gen";

import { baseMAC, macOf, networkOf } from "../world/address";
import type { Host } from "../world/host";
import { ADA, BEN } from "../world/people";
import { hash } from "../world/random";
import { DAY, HOUR, MINUTE, OPENED, now } from "../world/time";
import { fleet } from "../world/world";
import { USER } from "./about";
import { type Audit, auditRoutes, collectedAt } from "./audits";
import { has, lets, page } from "./pages";
import { P, type Routes, notFound } from "./server";

interface Machine {
    ip: string;
    mac: string;
    router?: boolean;
    /** Phones and laptops make one up. */
    madeUp?: boolean;
    note?: string;
    by?: string;
    markedAt?: number;
    firstSeen: number;
    /** How long ago it last answered. */
    quiet: number;
}

const other = (ip: string, more: Partial<Machine> = {}): Machine => ({ ip, mac: macOf(ip), firstSeen: OPENED - 203 * DAY + Math.floor(hash(ip.length, Number(ip.split(".")[3])) * 9 * DAY), quiet: 40, ...more });
const known = (ip: string, note: string, days: number, more: Partial<Machine> = {}) => other(ip, { note, by: ADA.name, markedAt: OPENED - days * DAY - 5123, ...more });

/** What is on the networks and has no agent. Of two of them nobody has said yet what they are. */
const others: Machine[] = [
    other("192.0.2.1", { router: true, quiet: 11 }), known("192.0.2.53", "DNS of the provider", 176, { quiet: 23 }), other("192.0.2.99", { firstSeen: OPENED - 3 * DAY - 9341, quiet: 17 * MINUTE }),
    other("198.51.100.1", { router: true, quiet: 9 }), known("198.51.100.70", "Printer, 2nd floor", 175, { quiet: 26 * MINUTE }), known("198.51.100.71", "Label printer of the warehouse", 175, { quiet: 7 * MINUTE }), known("198.51.100.81", "Camera at the loading dock", 88, { firstSeen: OPENED - 88 * DAY - 8011, quiet: 51 }),
    known(ADA.ip, "Laptop of ada", 141, { mac: "02:00:5e:00:53:4d", madeUp: true, quiet: 3 * MINUTE }), known(BEN.ip, "Computer of ben", 141, { quiet: 95 }), other("198.51.100.112", { mac: "02:00:5e:00:53:70", madeUp: true, firstSeen: OPENED - DAY - 7 * HOUR - 1290, quiet: 5 * HOUR + 771 }),
    other("203.0.113.1", { router: true, quiet: 14 }), other("192.168.1.1", { router: true, quiet: 12 }), known("192.168.1.23", "Tablet at the desk of the pickup point", 118, { firstSeen: OPENED - 121 * DAY, quiet: 4 * MINUTE }),
];

/** Those that run an agent are neighbours too. */
const agents = (): (Machine & { host: Host })[] => fleet.map((host) => ({ ...other(host.facts.ip), mac: baseMAC(host), host, firstSeen: Math.max(host.facts.installedAt, OPENED - 205 * DAY + host.seed * 3331), quiet: now() - host.lastSeen() + 20 + host.seed * 7 }));

const all = (): (Machine & { host?: Host })[] => [...agents(), ...others];
const stateOf = ({ host, router, note }: Machine & { host?: Host }) => (host ? "agent" : router ? "router" : note ? "expected" : "no_agent");
const seen = (h: Host, m: Machine) => networkOf(m.ip) === networkOf(h.facts.ip) && m.ip !== h.facts.ip;
const facts = (m: Machine & { host?: Host }) => ({ mac: m.mac, state: stateOf(m), ...(m.madeUp && { made_up: true }), ...(m.router && { router: true }), ...(m.note && { note: m.note }), ...(m.host && { host_id: m.host.id, host_name: m.host.facts.name }) }) satisfies Partial<api.NetworkMachine>;

const neighboursOf = (h: Host): api.Neighbour[] =>
    all().filter((m) => seen(h, m)).map((m) => {
        const last = Math.min(collectedAt(h), now() - m.quiet) - (m.ip.length % 7);
        return { ...facts(m), interface: "eth0", addresses: [{ address: m.ip, last_seen_unix: last }], last_seen_unix: last };
    });

const neighbours: Audit<api.Neighbour & { flags?: api.AuditFlag[]; user?: string }> = { name: "neighbours", path: "neighbours", list: "items", items: neighboursOf, type: () => "neighbour", evidence: () => "" };

function machines(query: URLSearchParams): api.NetworkMachines {
    const views = all().flatMap((m): (api.NetworkMachine & { state: string })[] => {
        const by = fleet.filter((h) => seen(h, m));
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
    return { machines: items, next_cursor, counts, kept: all().length, limit: 10_000, collecting: true, can_mark: true };
}

export const neighbourRoutes: Routes = {
    ...auditRoutes(neighbours),
    [`GET ${P}/network-machines`]: ({ query }) => machines(query),
    [`PUT ${P}/network-machines/:mac`]: async (c) => {
        const { expected, note } = await c.json<{ expected: boolean; note: string }>();
        const machine = others.find((m) => m.mac === c.at.mac);
        if (!machine) throw notFound("machine");
        Object.assign(machine, expected ? { note: note || " ", by: USER.username, markedAt: now() } : { note: undefined, by: undefined, markedAt: undefined });
        return {};
    },
};
