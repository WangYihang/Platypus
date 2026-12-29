// What is known to be wrong with the installed packages. The lists are what Debian, Ubuntu and Rocky
// publish about these very versions (demo/world/distributions/vulnerabilities), and come with the page.

import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { packagesOf } from "../world/packages";
import { HOUR, MINUTE, now } from "../world/time";
import { hostByID, hostsIn } from "../world/world";
import { collectedAt, readAgain } from "./audits";
import { countSeverities } from "./findings";
import { hasTag } from "./host_tags";
import { has, lets, page } from "./pages";
import { expectedOn } from "./problems";
import { type Call, HOST, P, type Routes } from "./server";

type Severity = NonNullable<api.VulnerableHost["severity"]>;
/** One of a package, on every host with that version. */
interface Known {
    id: string;
    severity?: Severity;
    fixed?: string;
    pro?: string;
}
interface Source {
    name: string;
    release: string;
    load: () => Promise<{ default: string }>;
}
interface Found extends Known {
    host: Host;
    package: string;
    installed: string;
    expected?: api.ProblemExpected;
    waits?: api.VulnerableHost["waits"];
    services?: string[];
}

const SOURCES: Record<string, Source> = {
    debian: { name: "Debian", release: "12", load: () => import("../world/distributions/vulnerabilities/debian.txt?raw") },
    ubuntu: { name: "Ubuntu", release: "24.04", load: () => import("../world/distributions/vulnerabilities/ubuntu.txt?raw") },
    rocky: { name: "Rocky Linux", release: "9", load: () => import("../world/distributions/vulnerabilities/rocky.txt?raw") },
};
const RANKS: (Severity | undefined)[] = ["critical", "high", "medium", "low", undefined];
const sourceOf = (h: Host) => (h.linux ? SOURCES[h.facts.system.platform] : undefined);
const isKernel = (name: string) => name === "linux" || name === "kernel";

/** By the source package: of what was built from it in which version, and what that has. */
function read(text: string): { source: string; built: Map<string, string>; known: Known[] }[] {
    const given = (word: string | undefined) => (word === "-" ? undefined : word);
    return text.split(/^@/m).slice(1).map((block) => {
        const [head = "", ...rows] = block.trimEnd().split("\n");
        const [source = "", ...built] = head.split(" ");
        const known = rows.flatMap((row) => {
            const [severity, fixed, pro, ...ids] = row.split(" ");
            return ids.map((id): Known => ({ id: `CVE-${id}`, severity: given(severity) as Severity | undefined, fixed: given(fixed), pro: given(pro) }));
        });
        return { source, built: new Map(built.map((b) => b.split("=") as [string, string])), known };
    });
}

const lists = new Map<Source, ReturnType<typeof read>>();
async function listOf(source: Source) {
    const list = lists.get(source) ?? read((await source.load()).default);
    lists.set(source, list);
    return list;
}

/** Repaired by an update, but in use until a restart, which the demo has not. */
const waiting = new Map<string, Found[]>();

/** The binary packages of a host that were built from the source packages. */
export async function builtFrom(host: Host, sources: readonly string[]): Promise<Set<string>> {
    const source = sourceOf(host);
    const list = source ? await listOf(source) : [];
    return new Set(list.filter((g) => sources.includes(g.source)).flatMap((g) => [...g.built.keys()]));
}

/** What a host has of a vulnerability, unless it was updated. */
export const vulnerabilityOn = async (host: Host, id: string, packages: readonly string[]) =>
    (await foundOn(host)).find((f) => f.id === id && packages.includes(f.package) && !f.waits);

/** The update is installed, and services still use the old version of these. */
export function waitFor(host: Host, before: Found[], services: string[]) {
    waiting.set(host.id, [...(waiting.get(host.id) ?? []), ...before.map((f) => ({ ...f, waits: "services" as const, services }))]);
}

export async function foundOn(host: Host): Promise<Found[]> {
    const source = sourceOf(host);
    if (!source) return [];
    const list = await listOf(source);
    const packages = packagesOf(host);
    // Of two kernels the newer one counts, which is further down.
    const groups = new Map(list.flatMap((g) => {
        const one = packages.find((p) => g.built.get(p.name) === p.version);
        return one ? [[g.source, { ...g, installed: one.version }] as const] : [];
    }));
    const now = [...groups.values()].flatMap((g) => g.known.map((k) => ({ ...k, host, package: g.source, installed: g.installed, expected: expectedOn(host.project.id, { host_id: host.id, kind: "vulnerabilities", item: g.source, problem: k.id }) })));
    return [...now, ...(waiting.get(host.id) ?? [])];
}

const distinct = (texts: (string | undefined)[]) => [...new Set(texts.filter((t) => t !== undefined))].sort();

/** The same on several hosts as one, with the worst that its releases say. */
function merged(all: [Found, ...Found[]], onHost: boolean): api.OperationsVulnerability {
    const [{ id, package: name, host }] = all;
    const [versions, fixes, pros] = [distinct(all.map((f) => f.installed)), distinct(all.map((f) => f.fixed)), distinct(all.map((f) => f.pro))];
    const marks = all.filter((f) => f.expected);
    return {
        id, package: name, severity: RANKS[Math.min(...all.map((f) => RANKS.indexOf(f.severity)))], hosts: all.length, installed: versions.at(-1)!, versions: versions.length, fixed: fixes.at(-1), fixes: fixes.length,
        unfixed: all.filter((f) => !f.fixed).length, pro: pros.at(-1), only_pro: all.filter((f) => !f.fixed && f.pro).length || undefined, expected_hosts: marks.length, waiting: all.filter((f) => f.waits).length || undefined,
        expected: onHost ? marks[0]?.expected : expectedOn(host.project.id, { kind: "vulnerabilities", item: name, problem: id }),
    };
}

const states = (h: Host): api.HostVulnerabilityCheck["state"] => (sourceOf(h) ? "compared" : "no_data");
/** The server compares a new list within a minute. */
const comparedAt = (h: Host) => Math.min(collectedAt(h) + 40, now());
const checkOf = (h: Host): api.HostVulnerabilityCheck => ({ state: states(h), compared_unix: comparedAt(h), list_unix: collectedAt(h), packages: sourceOf(h) ? packagesOf(h).length : 0, unknown: 0 });

const inProject = async ({ at, query }: Call) => {
    const tag = query.get("tag");
    const hosts = hostsIn(at.project).filter((h) => lets(query, "host_id", h.id) && (!tag || hasTag(h, tag)));
    return (await Promise.all(hosts.map(foundOn))).flat();
};

async function list(c: Call): Promise<api.Vulnerabilities> {
    const { at, query } = c;
    const on = (name: string) => query.get(name) === "true";
    const found = (await inProject(c)).filter((f) => (!on("repaired") || f.fixed) && !(on("no_kernel") && isKernel(f.package)) && lets(query, "package", f.package) && lets(query, "severity", f.severity) && has(query, f.id, f.package));
    const host = hostByID(query.get("host_id") ?? "");
    const all = [...Map.groupBy(found, (f) => `${f.id} ${f.package}`).values()].map((of) => merged(of as [Found, ...Found[]], !!host));
    const [open, expected] = [all.filter((v) => v.expected_hosts < v.hosts), all.filter((v) => v.expected_hosts === v.hosts)];
    const worst = (a: { severity?: Severity }, b: { severity?: Severity }) => RANKS.indexOf(a.severity) - RANKS.indexOf(b.severity);
    const by = (query.get("desc") === "true" ? -1 : 1) as number;
    const shown = (on("expected") ? all : open).sort((a, b) => by * (query.get("sort") === "hosts" ? a.hosts - b.hosts || worst(b, a) : worst(a, b) || b.hosts - a.hosts) || a.package.localeCompare(b.package) || a.id.localeCompare(b.id));
    const hosts = hostsIn(at.project);
    const { items, next_cursor } = page(shown, query);
    const packages = [...Map.groupBy([...open].sort(worst), (v) => v.package)];
    return {
        enabled: true, can_mark: true, vulnerabilities: items, next_cursor, total: open.length, expected: expected.length, counts: countSeverities(open),
        packages: packages.slice(0, 100).map(([name, of]) => ({ package: name, total: of.length, counts: countSeverities(of) })),
        states: Object.fromEntries([...Map.groupBy(hosts, states)].map(([state, of]) => [state, of.length])), host: host && checkOf(host),
        sources: Object.entries(SOURCES).filter(([, s]) => hosts.some((h) => sourceOf(h) === s)).map(([id, s]) => ({ id, name: s.name, releases: [s.release], read_unix: now() - 5 * HOUR - 17 * MINUTE, checked_unix: now() - 41 * MINUTE, failed: false })),
    };
}

export const vulnerabilityRoutes: Routes = {
    [`GET ${P}/vulnerabilities`]: list,
    [`GET ${P}/vulnerabilities/hosts`]: async (c): Promise<api.VulnerableHosts> => {
        const wanted = (await inProject(c)).filter((f) => f.id === c.query.get("vulnerability") && f.package === c.query.get("package"));
        const { items, next_cursor } = page(wanted, c.query);
        return { hosts: items.map(({ host, installed, fixed, pro, severity, expected, waits, services }) => ({ host_id: host.id, hostname: host.facts.name, installed, fixed, pro, severity, expected, waits, services })), next_cursor };
    },
    [`POST ${HOST}/vulnerabilities/refresh`]: readAgain,
};
