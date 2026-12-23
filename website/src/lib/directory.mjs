// The plugin directory: one entry for each function, such as "See disk usage",
// with the packages that do it, one or more per operating system. Packages come
// from the server (built in), from the registry (reviewed, by other people) and
// from .packages (examples, only where somebody built them). The permissions
// shown come from the manifest inside each package, in the words and with the
// risk of the web UI (desktop/frontend/src/lib/capabilities.ts).
import path from "node:path";
import { coversManifest, readTree } from "../../scripts/plugins.mjs";
import { FETCHED, readEntries } from "../../scripts/registry.mjs";
import { OS, plugins as builtin, rows, short, targets } from "./matrix.mjs";
import { permissions } from "./permissions.mjs";
import { CAPABILITY_COLLECTIONS, RISK_LABELS, capabilityMeta, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilities.ts";

const CATEGORY = { Core: "Core", "Look at a host": "Look", "Manage a host": "Manage", "Audit a host": "Audit" };

// The first sentence of a description, for a list.
const first = (text) => text.replace(/\s+/g, " ").trim().match(/^.*?\.(?=\s|$)/)?.[0] ?? text;

// Joins the lines an author wrapped; lists and blank lines stay.
const unwrap = (text) => text.trim().replace(/([^\n])\n(?!\s*(\n|[-*] |\d+\. ))\s*/g, "$1 ");

const unique = (list) => [...new Set(list)];

// The risk of a list of permissions is its highest one; the reasons are the
// permissions that have it.
function risk(permissions) {
    const [top] = sortCapabilities(permissions);
    return top && { level: top.risk, label: RISK_LABELS[top.risk], reasons: unique(permissions.filter((c) => c.risk === top.risk).map((c) => c.label)) };
}

// What each level means: every permission there is, by its risk.
const every = CAPABILITY_COLLECTIONS.find((c) => c.id === "full").families.map(capabilityMeta);
export const levels = ["high", "medium", "low"].map((level) => ({ level, label: RISK_LABELS[level], permissions: every.filter((c) => c.risk === level).map((c) => c.label) }));

// A package of a function, for one or more operating systems.
function pack(p) {
    const m = p.manifest;
    const mine = rows.filter((r) => r.plugins.some((q) => q.id === p.id));
    return {
        id: p.id, name: m.name.replace(/ \((system|linux|darwin|windows)\)$/, ""), version: p.version, versions: p.versions,
        kind: p.builtin ? "builtin" : p.entry ? "registry" : "example", category: p.entry?.category, repository: p.entry?.repository, optional: Boolean(p.platforms?.optional), license: m.license, author: m.author?.name, keyID: m.signature?.key_id, manifestSigned: coversManifest(p),
        description: unwrap(m.description), first: first(m.description), reads: p.platforms?.reads,
        rows: mine, permissions: permissions(m), systems: p.os.length ? p.os.map((o) => OS[o]) : p.builtin ? systemsOf(mine) : [],
    };
}

// A manifest without os_targets says nothing, so the matrix answers for it.
const systemsOf = (mine) => Object.keys(OS).filter((os) => mine.some((r) => targets.some((t) => t.os === os && r.cells[t.id].status !== "none"))).map((o) => OS[o]);

// The packages of an entry by what they read, each with its systems.
function sources(packages) {
    const by = Map.groupBy(packages, (p) => p.rows.map((r) => r.reads).filter(Boolean).join(" ") || p.reads || p.first);
    return [...by].map(([text, ps]) => ({ systems: unique(ps.flatMap((p) => p.systems)), text }));
}

function entry(packages) {
    packages.sort((a, b) => ORDER.indexOf(a.systems[0]) - ORDER.indexOf(b.systems[0]));
    const [p] = packages;
    return {
        slug: p.rows[0]?.id ?? short(p.id), title: p.rows.map((r) => r.title).join(", ") || p.name,
        packages, kind: p.kind, rows: p.rows, sources: sources(packages),
        category: { builtin: CATEGORY[p.rows[0]?.group] ?? "Other", registry: p.category?.replace(/^./, (c) => c.toUpperCase()), example: "Examples" }[p.kind],
        systems: ORDER.filter((o) => packages.some((q) => q.systems.includes(o))),
        risk: risk(packages.flatMap((q) => q.permissions)),
    };
}
const ORDER = Object.values(OS);

// Packages that do the same thing are one entry.
const entries = new Map(readEntries().entries.map((e) => [e.id, e]));
const reviewed = readTree(FETCHED).map((p) => ({ ...p, entry: entries.get(p.id) }));
const functions = Map.groupBy([...builtin, ...reviewed, ...readTree(path.join(process.cwd(), ".packages"))].map(pack), (p) => p.rows.map((r) => r.id).join() || p.id);
export const directory = [...functions.values()].map(entry);
export const pageOf = (id) => `/plugins/${directory.find((e) => e.packages.some((p) => p.id === id)).slug}/`;
export { short };
