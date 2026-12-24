// Hosts side by side: every section is a list of names with a value for each host.

import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { packagesOf } from "../world/packages";
import { GB, now } from "../world/time";
import { hostByID } from "../world/world";
import { VERSION } from "./about";
import { collectedAt } from "./audits";
import { csvOf } from "./csv";
import { variablesOf } from "./environment";
import { cpuModel } from "./hosts";
import { listeners } from "./listeners";
import { has, lets, page } from "./pages";
import { P, type Routes } from "./server";
import { USUAL_SSH, sshSetting } from "./ssh";

interface Fact {
    kind?: string;
    group?: string;
    name: string;
    value: string;
}

export function factsOf(h: Host): Fact[] {
    const { system, place, cores, memory, hardware } = h.facts;
    return Object.entries({
        "Operating system": "linux", Platform: system.platform, "Platform version": system.version, Kernel: system.kernel, Architecture: system.arch, "Time zone": place.timezone, CPU: cpuModel(h), "CPU cores": String(cores), Memory: `${(memory / GB).toFixed(1)} GiB`,
        "Machine type": hardware ? "physical" : "vm", Vendor: hardware?.vendor ?? "Example Cloud", Product: hardware?.model ?? "Virtual Machine", "Agent version": VERSION, "Agent runs as": "root",
    }).map(([name, value]) => ({ name, value }));
}

const SECTIONS: Record<string, (h: Host) => Fact[]> = {
    facts: factsOf,
    tags: (h) => h.tags.map((t) => ({ name: t.key, value: t.value ?? "" })),
    environment: (h) => variablesOf(h).map((v) => ({ kind: v.source, group: v.process ?? v.path, name: v.name, value: v.value })),
    processes: (h) => h.processes().map((p) => ({ name: p.name, value: `${p.user}: ${p.command}` })),
    ssh: (h) => ["any user", "root"].flatMap((group) => Object.keys(USUAL_SSH).map((name) => ({ group, name, value: sshSetting(h, name) }))),
    packages: (h) => packagesOf(h).map((p) => ({ name: p.name, value: p.version })),
    services: (h) => h.services.map((s) => ({ name: s.name, value: `loaded, ${s.state}` })),
    listeners: (h) => listeners(h).map((l) => ({ name: `${l.protocol}/${l.port}`, value: l.address })),
};
/** Those that are read from the agents only when somebody asks, and when that was. */
const ON_REQUEST = new Set(["packages", "services", "listeners"]);
const read = new Map<string, number>();

const ORDER: api.CompareStatus[] = ["different", "missing", "hidden", "unknown", "same"];

function statusOf(cells: api.ComparedCell[]): api.CompareStatus {
    if (cells.some((c) => c.state === "absent")) return "missing";
    const there = cells.filter((c) => c.state === "present").map((c) => JSON.stringify(c.values));
    if (new Set(there).size > 1) return "different";
    return cells.some((c) => c.state === "unknown") ? "unknown" : "same";
}

interface Side {
    host: Host;
    at?: number;
    /** By the kind, group and name of the row. */
    values: Map<string, string[]>;
    /** Of a process that does not run, nothing is known. */
    groups: Set<string>;
}

function sideOf(host: Host, section: string): Side {
    const at = ON_REQUEST.has(section) ? read.get(`${section} ${host.id}`) : section === "facts" ? host.lastSeen() : collectedAt(host);
    const values = new Map<string, string[]>();
    const all = at ? (SECTIONS[section]?.(host) ?? []) : [];
    for (const f of all) {
        const key = JSON.stringify([f.kind, f.group, f.name]);
        const known = values.get(key) ?? [];
        if (!known.includes(f.value)) values.set(key, [...known, f.value].sort());
    }
    return { host, at, values, groups: new Set(all.map((f) => JSON.stringify([f.kind, f.group]))) };
}

const MOST = 3;

function rowsOf(sides: Side[]): api.ComparedRow[] {
    const keys = [...new Set(sides.flatMap((s) => [...s.values.keys()]))];
    return keys.map((key): api.ComparedRow => {
        const [kind, group, name] = JSON.parse(key) as [string | null, string | null, string];
        const cells = sides.map(({ at, values, groups }): api.ComparedCell => {
            const mine = values.get(key);
            if (mine) return { state: "present", values: mine };
            const covered = at && !(kind === "process" && !groups.has(JSON.stringify([kind, group])));
            return { state: covered ? "absent" : "unknown" };
        });
        return { ...(kind && { kind }), ...(group && { group }), name, key, status: statusOf(cells), cells };
    }).sort((a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status) || (a.group ?? "").localeCompare(b.group ?? ""));
}

/** A cell with many values has a few of them in the list, and all in its row. */
const short = (row: api.ComparedRow): api.ComparedRow => {
    const long = row.cells.some((c) => (c.values?.length ?? 0) > MOST);
    return { ...row, key: long ? row.key : undefined, cells: row.cells.map((c) => ((c.values?.length ?? 0) > MOST ? { ...c, values: c.values!.slice(0, MOST), values_omitted: c.values!.length - MOST, count: c.values!.length } : c)) };
};

function compared(query: URLSearchParams) {
    const section = query.get("section") ?? "facts";
    const sides = query.getAll("host").flatMap((id) => hostByID(id) ?? []).map((h) => sideOf(h, section));
    const all = rowsOf(sides).filter((r) => has(query, r.name, r.group));
    return { section, sides, all, rows: all.filter((r) => lets(query, "status", r.status)) };
}

function compare(query: URLSearchParams): api.Comparison {
    const { section, sides, all, rows } = compared(query);
    const key = query.get("row");
    const counts = Object.fromEntries(ORDER.map((s) => [s, all.filter((r) => r.status === s).length]));
    const { items, next_cursor } = page(rows, query);
    const packages = (h: Host) => (h.facts.system.family === "rhel" ? "dnf" : "apt");
    return {
        section, counts, redaction: "none", next_cursor: key ? undefined : next_cursor, rows: key ? all.filter((r) => r.key === key) : items.map(short),
        hosts: sides.map(({ host, at }) => ({ host_id: host.id, hostname: host.facts.name, os: "linux", collected: !!at, incomplete: false, ...(section !== "tags" && { collected_at_unix: at }), ...(section === "packages" && at && { source: packages(host) }) })),
    };
}

function exported(query: URLSearchParams): Response {
    const { sides, rows } = compared(query);
    const lines = rows.map((r) => ({ status: r.status, group: r.group, name: r.name, ...Object.fromEntries(sides.map((s, i) => [s.host.facts.name, r.cells[i]!.values?.join("; ")])) }));
    return csvOf<Record<string, string | undefined>>(lines, ["status", "group", "name", ...sides.map((s) => s.host.facts.name)], query);
}

export const compareRoutes: Routes = {
    [`GET ${P}/inventory/compare`]: ({ query }) => compare(query),
    [`GET ${P}/inventory/compare/export`]: ({ query }) => exported(query),
    [`POST ${P}/inventory/compare/read`]: async (c) => {
        const { section, host_ids: ids } = await c.json<{ section: string; host_ids: string[] }>();
        const online = ids.filter((id) => hostByID(id)?.online);
        for (const id of online) read.set(`${section} ${id}`, now());
        return { hosts: ids.map((host_id) => ({ host_id, ...(!online.includes(host_id) && { error: "agent is offline" }) })) };
    },
};
