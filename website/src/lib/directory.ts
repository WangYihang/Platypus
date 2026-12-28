// The plugin directory: one entry for each function, such as "See disk usage",
// with the packages that do it, one or more per operating system. Packages come
// from the server (built in), from the signed index (reviewed, by other people) and
// from .packages (examples, only where somebody built them). The permissions
// shown come from the manifest inside each package, in the words and with the
// risk of the web UI (desktop/frontend/src/lib/capabilityData.ts). The Chinese of
// the rest is in src/i18n/directory.zh.yaml.
import { readFileSync } from "node:fs";
import path from "node:path";
import { EMBEDDED, type Package, type SystemPlugin, keyIDs, readTree, short } from "../../scripts/plugins.ts";
import { type Entry, FETCHED, indexed } from "../../scripts/registry.ts";
import { type Directory, WEB, readChineseDirectory, readPluginIndex } from "./data.ts";
import { at, must, unique } from "./util.ts";
import { OS, STATUS, cellOf, limits, needs, plugins as systemPlugins, records, rows, targets, unsigned } from "./matrix.ts";
import { type Lang, ZH } from "./i18n.ts";
import { type Permission, capabilityMeta, permissions, risksIn } from "./permissions.ts";
import { COLLECTIONS, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilityData.ts";

const CATEGORY: Record<string, string> = { Core: "Core", "Look at a host": "Look", "Manage a host": "Manage", "Audit a host": "Audit" };

// Chinese has no space where an author wrapped a line.
const together = (text: string) => text.replace(/(?<=[\p{Script=Han}，。；：、！？）”])\n[ \t]*(?=[\p{Script=Han}（“])/gu, "");
// The first sentence of a description, for a list.
const first = (text: string) => together(text).replace(/\s+/g, " ").trim().match(/^.*?(。|\.(?=\s|$))/)?.[0] ?? text;

// Joins the lines an author wrapped; lists and blank lines stay.
const unwrap = (text: string) => together(text.trim()).replace(/([^\n])\n(?!\s*(\n|[-*] |\d+\. ))\s*/g, "$1 ");

// The risk of a list of permissions is its highest one; the reasons are the
// permissions that have it.
function risk(permissions: Permission[]) {
    const [top] = sortCapabilities(permissions);
    return top && { level: top.risk, label: top.riskLabel, reasons: unique(permissions.filter((c) => c.risk === top.risk).map((c) => c.label)) };
}

// The English of everything that directory.zh.yaml has in Chinese.
export const english: Directory = {
    status: STATUS,
    features: Object.fromEntries(rows.map((r) => [r.id, { title: r.title, ...(r.reads && { reads: r.reads }) }])),
    limits, needs, records,
    plugins: {}, // filled below
};
const chinese = readChineseDirectory();
export const textsIn = (lang: Lang) => (lang === ZH ? chinese : english);

// What each level means: every permission there is, by its risk.
const LEVELS = ["high", "medium", "low"] as const;
export const levelsIn = (lang: Lang) => {
    const every = must(COLLECTIONS.find((c) => c.id === "full"), "the collection of all permissions").families.map((family) => capabilityMeta(family, lang));
    return LEVELS.map((level) => ({ level, label: risksIn(lang)[level], permissions: every.filter((c) => c.risk === level).map((c) => c.label) }));
};

/** A package, and where it comes from. */
type Source = { kind: "builtin"; pkg: SystemPlugin } | { kind: "registry"; pkg: Package; entry: Entry } | { kind: "example"; pkg: Package };

// The key as the server shows it; a manifest may spell it in another way.
const SYSTEM_KEY = must(readFileSync(path.join(EMBEDDED, "publisher.pub"), "utf8").split("\n")[1], "the key in publisher.pub");
const keyOf = (s: Source) => (s.kind === "example" ? s.pkg.manifest.signature.key_id : keyIDs(s.kind === "registry" ? s.entry.public_key : SYSTEM_KEY)[1].toLowerCase());

// A package of a function, for one or more operating systems.
// A plugin by somebody else can bring its Chinese; what has none stays English.
function pack(source: Source, lang: Lang) {
    const texts = textsIn(lang), { kind, pkg: p } = source;
    const platforms = source.kind === "builtin" ? source.pkg.platforms : undefined, entry = source.kind === "registry" ? source.entry : undefined;
    const m = p.manifest, own = at(texts.plugins, short(p.id)), theirs = lang === ZH ? m.translations?.zh : undefined, description = theirs?.description ?? m.description;
    const mine = rows.filter((r) => r.plugins.some((q) => q.id === p.id)).map((r) => ({ ...r, ...at(texts.features, r.id) }));
    return {
        id: p.id, name: own?.name ?? theirs?.name ?? m.name.replace(/ \((system|linux|darwin|windows)\)$/, ""), version: p.version, versions: p.versions,
        kind, category: entry?.category, repository: entry?.repository, optional: Boolean(platforms?.optional), license: m.license, author: m.author.name, keyID: keyOf(source),
        description: unwrap(description), first: first(description), written: theirs?.description ? lang : "en" as Lang, reads: own?.reads ?? platforms?.reads,
        rows: mine, permissions: permissions(m, lang), systems: p.os.length ? p.os.map((o) => OS[o]) : kind === "builtin" ? systemsOf(mine) : [],
    };
}
export type Pack = ReturnType<typeof pack>;

// A manifest without os_targets says nothing, so the matrix answers for it.
const systemsOf = (mine: typeof rows) => unique(targets.map((t) => t.os)).filter((os) => mine.some((r) => targets.some((t) => t.os === os && cellOf(r, t).status !== "none"))).map((o) => OS[o]);

// The packages of an entry by what they read, each with its systems.
function sources(packages: Pack[], lang: Lang) {
    const by = Map.groupBy(packages, (p) => p.rows.map((r) => r.reads).filter(Boolean).join(" ") || p.reads || p.first);
    // The language of a text from a manifest, on a page in another one.
    return [...by].map(([text, ps]) => ({ systems: unique(ps.flatMap((p) => p.systems)), text, lang: text === ps[0]?.first && ps[0].written !== lang ? ps[0].written : undefined }));
}

function entry(packages: Pack[], lang: Lang) {
    const place = ({ systems: [first] }: Pack) => (first ? ORDER.indexOf(first) : -1);
    packages.sort((a, b) => place(a) - place(b));
    const p = must(packages[0], "the package of an entry");
    return {
        slug: p.rows[0]?.id ?? short(p.id), title: p.rows.map((r) => r.title).join(lang === ZH ? "、" : ", ") || p.name,
        // Two packages for the same systems are told apart by their names.
        bySystem: new Set(packages.map((q) => q.systems.join())).size === packages.length && packages.some((q) => q.systems.length),
        packages, kind: p.kind, rows: p.rows, sources: sources(packages, lang),
        category: { builtin: CATEGORY[p.rows[0]?.group ?? ""] ?? "Other", registry: p.category?.replace(/^./, (c) => c.toUpperCase()), example: "Examples" }[p.kind],
        systems: ORDER.filter((o) => packages.some((q) => q.systems.includes(o))),
        risk: risk(packages.flatMap((q) => q.permissions)),
    };
}
export type DirectoryEntry = ReturnType<typeof entry>;
const ORDER = Object.values(OS);

// Packages that do the same thing are one entry.
const entries = new Map(indexed(readPluginIndex(), []).map((e) => [e.id, e]));
const all: Source[] = [
    ...systemPlugins.map((pkg) => ({ kind: "builtin" as const, pkg })),
    ...readTree(FETCHED).map((pkg) => ({ kind: "registry" as const, pkg, entry: must(entries.get(pkg.id), `the entry of ${pkg.id}`) })),
    ...readTree(path.join(WEB, ".packages")).map((pkg) => ({ kind: "example" as const, pkg })),
];
const build = (lang: Lang) => [...Map.groupBy(all.map((p) => pack(p, lang)), (p) => p.rows.map((r) => r.id).join() || p.id).values()].map((ps) => entry(ps, lang));
export const directory = build("en");
for (const e of directory) if (e.kind === "builtin") for (const p of e.packages) {
    const texts = { ...(!e.bySystem && { name: p.name }), ...(p.reads && { reads: p.reads }) };
    if (Object.keys(texts).length) english.plugins[short(p.id)] = texts;
}
// Those that wait for their signature too, so that the Chinese is there before it.
for (const { name, platforms: { reads } } of unsigned) if (reads) english.plugins[name] = { reads };
const inChinese = build(ZH);
export const directoryIn = (lang: Lang) => (lang === ZH ? inChinese : directory);
export const pageOf = (id: string) => `/plugins/${must(directory.find((e) => e.packages.some((p) => p.id === id)), `the page of ${id}`).slug}/`;
/** The command that installs a plugin: the last part of the id is enough while no other plugin has it. */
export function installCommand(id: string) {
    const last = (x: string) => x.split(".").at(-1), alone = all.filter(({ pkg }) => last(pkg.id) === last(id)).length === 1;
    return `platypus-cli plugin install ${alone ? last(id) : id} --host web-01`;
}
