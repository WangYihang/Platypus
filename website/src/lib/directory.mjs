// The plugin directory: one entry for each function, such as "See disk usage",
// with the packages that do it, one or more per operating system. Packages come
// from the server (built in), from the registry (reviewed, by other people) and
// from .packages (examples, only where somebody built them). The permissions
// shown come from the manifest inside each package, in the words and with the
// risk of the web UI (desktop/frontend/src/lib/capabilities.ts). The Chinese of
// all of this is in src/i18n/directory.zh.yaml.
import { readFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { readTree } from "../../scripts/plugins.mjs";
import { FETCHED, readEntries } from "../../scripts/registry.mjs";
import { OS, STATUS, plugins as builtin, rows, short, targets } from "./matrix.mjs";
import { ZH } from "./i18n.mjs";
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
function risk(permissions, risks) {
    const [top] = sortCapabilities(permissions);
    return top && { level: top.risk, label: risks[top.risk], reasons: unique(permissions.filter((c) => c.risk === top.risk).map((c) => c.label)) };
}

// The English of everything that directory.zh.yaml has in Chinese.
const every = CAPABILITY_COLLECTIONS.find((c) => c.id === "full").families.map(capabilityMeta);
const some = (o) => Object.fromEntries(Object.entries(o).filter(([, v]) => v));
export const english = {
    risks: RISK_LABELS, status: STATUS,
    permissions: Object.fromEntries(every.map((c) => [c.family, { label: c.label, summary: c.summary }])),
    features: Object.fromEntries(rows.map((r) => [r.id, some({ title: r.title, reads: r.reads })])),
    plugins: {}, // filled below
};
const chinese = load(readFileSync(path.join(process.cwd(), "src/i18n/directory.zh.yaml"), "utf8"));
const textsIn = (lang) => (lang === ZH ? chinese : english);

// What each level means: every permission there is, by its risk.
export const levelsIn = (lang) => {
    const { risks, permissions: words } = textsIn(lang);
    return ["high", "medium", "low"].map((level) => ({ level, label: risks[level], permissions: every.filter((c) => c.risk === level).map((c) => words[c.family].label) }));
};
export const featuresIn = (lang) => textsIn(lang).features;
export const pluginsIn = (lang) => textsIn(lang).plugins;
export const statusIn = (lang) => textsIn(lang).status;

// A package of a function, for one or more operating systems.
// What has no Chinese yet, such as a plugin by somebody else, stays English.
function pack(p, texts) {
    const m = p.manifest, own = texts.plugins[short(p.id)] ?? {};
    const mine = rows.filter((r) => r.plugins.some((q) => q.id === p.id)).map((r) => ({ ...r, ...texts.features[r.id] }));
    return {
        id: p.id, name: own.name ?? m.name.replace(/ \((system|linux|darwin|windows)\)$/, ""), version: p.version, versions: p.versions,
        kind: p.builtin ? "builtin" : p.entry ? "registry" : "example", category: p.entry?.category, repository: p.entry?.repository, optional: Boolean(p.platforms?.optional), license: m.license, author: m.author?.name, keyID: m.signature?.key_id,
        description: unwrap(m.description), first: first(m.description), reads: own.reads ?? p.platforms?.reads,
        rows: mine, permissions: permissions(m, texts), systems: p.os.length ? p.os.map((o) => OS[o]) : p.builtin ? systemsOf(mine) : [],
    };
}

// A manifest without os_targets says nothing, so the matrix answers for it.
const systemsOf = (mine) => Object.keys(OS).filter((os) => mine.some((r) => targets.some((t) => t.os === os && r.cells[t.id].status !== "none"))).map((o) => OS[o]);

// The packages of an entry by what they read, each with its systems.
function sources(packages) {
    const by = Map.groupBy(packages, (p) => p.rows.map((r) => r.reads).filter(Boolean).join(" ") || p.reads || p.first);
    // The language of a text from a manifest, on a page in another one.
    return [...by].map(([text, ps]) => ({ systems: unique(ps.flatMap((p) => p.systems)), text, lang: text === ps[0].first ? "en" : undefined }));
}

function entry(packages, texts) {
    packages.sort((a, b) => ORDER.indexOf(a.systems[0]) - ORDER.indexOf(b.systems[0]));
    const [p] = packages;
    return {
        slug: p.rows[0]?.id ?? short(p.id), title: p.rows.map((r) => r.title).join(texts === chinese ? "、" : ", ") || p.name,
        // Two packages for the same systems are told apart by their names.
        bySystem: new Set(packages.map((q) => q.systems.join())).size === packages.length && packages.some((q) => q.systems.length),
        packages, kind: p.kind, rows: p.rows, sources: sources(packages),
        category: { builtin: CATEGORY[p.rows[0]?.group] ?? "Other", registry: p.category?.replace(/^./, (c) => c.toUpperCase()), example: "Examples" }[p.kind],
        systems: ORDER.filter((o) => packages.some((q) => q.systems.includes(o))),
        risk: risk(packages.flatMap((q) => q.permissions), texts.risks),
    };
}
const ORDER = Object.values(OS);

// Packages that do the same thing are one entry.
const entries = new Map(readEntries().entries.map((e) => [e.id, e]));
const reviewed = readTree(FETCHED).map((p) => ({ ...p, entry: entries.get(p.id) }));
const all = [...builtin, ...reviewed, ...readTree(path.join(process.cwd(), ".packages"))];
const build = (texts) => [...Map.groupBy(all.map((p) => pack(p, texts)), (p) => p.rows.map((r) => r.id).join() || p.id).values()].map((ps) => entry(ps, texts));
export const directory = build(english);
for (const e of directory) if (e.kind === "builtin") for (const p of e.packages) {
    const texts = some({ name: !e.bySystem && p.name, reads: p.reads });
    if (Object.keys(texts).length) english.plugins[short(p.id)] = texts;
}
const inChinese = build(chinese);
export const directoryIn = (lang) => (lang === ZH ? inChinese : directory);
export const pageOf = (id) => `/plugins/${directory.find((e) => e.packages.some((p) => p.id === id)).slug}/`;
export { short };
