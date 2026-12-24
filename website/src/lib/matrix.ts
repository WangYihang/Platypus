// Joins the three sources of the platform matrix: what a plugin targets (its
// manifest), its limits (platforms.yaml next to it) and what tests recorded
// (data/results.json). A cell is one of
//
//   tested    a recorded test passed there and no limit is known
//   limited   it works, or should, with a limit that is written down
//   expected  the plugin is meant for it, nobody recorded a test
//   none      not supported
//
// Only results.json makes a cell "tested".
import { type SystemPlugin, short, sourcePlugins, systemPlugins } from "../../scripts/plugins.ts";
import { type Feature, type Limit, type Os, type Result, type Run, type Target, readFeatures, readPlatforms, readResults } from "./data.ts";
import { listOf, must, unique } from "./util.ts";

export const { targets } = readPlatforms();
const GROUPS = readFeatures();
export const recorded = readResults();
export const { runs } = recorded;

export const STATUS = {
    tested: "Tested",
    limited: "Works with limits",
    expected: "Expected, not tested",
    none: "Not supported",
};
export type Status = keyof typeof STATUS;
export const STATUSES = ["tested", "limited", "expected", "none"] as const satisfies Status[];
export const OS: Record<Os, string> = { linux: "Linux", darwin: "macOS", windows: "Windows" };

export const applies = (rule: Pick<Limit, "on">, t: Target) => rule.on.includes(t.id) || rule.on.includes(t.os);

// cell answers for one thing (a plugin or a core feature) on one target. A note
// has no text here, since the page is in two languages: { limit: [id, n] } is
// the nth limit of a plugin or feature, { say } a sentence under `cells:` in
// src/i18n/compatibility.*.yaml, with its values. texts in cells.ts reads them.
export type Note = { limit: [id: string, n: number] } | { say: "needs"; needs: string[]; name: string } | { say: "skipped"; why: string | undefined } | { say: "failed"; date: string; why: string | undefined } | { say: "optional" | "unsigned" };
type Noted = Pick<Limit, "on" | "status"> & { note: Note };
/** A test that passed, and what it saw. */
export type Test = Pick<Run, "release" | "date" | "environment" | "arch" | "commit"> & { saw: string | undefined };
export interface Cell { status: Status; notes: Note[]; test?: Test | undefined; plugin?: SystemPlugin | undefined }

function cell(t: Target, { os, needs = [], limits = [], keys, plugin }: { os: Os[]; needs?: string[] | undefined; limits?: Noted[]; keys: string[]; plugin?: SystemPlugin }): Cell {
    const notes = limits.filter((l) => applies(l, t));
    const missing = needs.filter((n) => t.lacks?.includes(n));
    const lines = notes.map((l): Note => l.note);
    if (os.length && !os.includes(t.os)) return { status: "none", notes: [] };
    if (missing.length) return { status: "none", notes: [{ say: "needs", needs: missing, name: t.name }] };
    if (notes.some((l) => l.status === "unsupported")) return { status: "none", notes: lines };

    const run = runs[t.id];
    const results = keys.map((k) => run?.results[k]).filter((r) => r !== undefined);
    const passed = results.length === keys.length && keys.length > 0 && results.every((r) => r.result === "pass");
    const failed = results.find((r) => r.result === "fail");
    const skipped = results.find((r) => r.result === "skip");
    const test = run && passed ? { release: run.release, date: run.date, environment: run.environment, arch: run.arch, commit: run.commit, saw: results[0]?.detail } : undefined;
    if (skipped) lines.push({ say: "skipped", why: skipped.detail });
    if (run && failed) lines.push({ say: "failed", date: run.date, why: failed.detail });
    if (notes.length || failed) return { status: "limited", notes: lines, test, plugin };
    return { status: passed ? "tested" : "expected", notes: lines, test, plugin };
}

// Plugins that are written but not among the signed bundles of the server.
const embedded = new Map(systemPlugins().map((p) => [short(p.id), p.version]));
export const unsigned = sourcePlugins().filter((p) => !embedded.has(p.name));
// The texts describe the source; a server may still ship an older version.
const newer = new Map(sourcePlugins().filter((p) => embedded.has(p.name) && p.version !== embedded.get(p.name)).map((p) => [p.name, p.version]));

const noted = (id: string, limits: Limit[] = []) => limits.map((l, i): Noted => ({ ...l, note: { limit: [id, i] } }));
// A server puts every plugin on the hosts it is meant for, but the optional ones.
const limitsOf = ({ id, os, platforms }: SystemPlugin): Noted[] => [...noted(short(id), platforms.limits), ...(platforms.optional ? [{ on: os, note: { say: "optional" as const } }] : [])];
// What stands in the way of a feature, by the names that notes use.
const limitsIn = (f: Feature) => (f.impossible ? [f.impossible] : f.limits);

/** A row of the matrix. */
export interface Row extends Feature {
    group: string; cells: Record<string, Cell>; plugins: SystemPlugin[]; unsigned: string[];
    sources: { os?: Os[]; reads: string | undefined; needs: string[] | undefined }[];
}
export const cellOf = (row: Row, t: Target): Cell => must(row.cells[t.id], `${row.id} on ${t.id}`);

function build() {
    const plugins = systemPlugins();
    const rowOf = (f: Feature, group: string): Row => {
        const mine = plugins.filter((p) => listOf(p.platforms.feature).includes(f.id));
        const waiting = unsigned.some((p) => listOf(p.platforms.feature).includes(f.id));
        const cells = Object.fromEntries(targets.map((t): [string, Cell] => {
            // A core row speaks for itself; another row is as good as its best plugin.
            if (f.os) return [t.id, cell(t, { os: f.os, needs: f.needs, limits: noted(f.id, f.limits), keys: f.check ? [f.check] : [] })];
            const each = mine.map((p) => cell(t, { os: p.os, needs: p.platforms.needs, limits: limitsOf(p), keys: [p.id], plugin: p }));
            const [best] = each.filter((c) => c.status !== "none" || c.notes.length).sort((a, b) => STATUSES.indexOf(a.status) - STATUSES.indexOf(b.status));
            return [t.id, best ?? { status: "none", notes: waiting && !mine.length ? [{ say: "unsigned" }] : f.impossible && applies(f.impossible, t) ? [{ limit: [f.id, 0] }] : [] }];
        }));
        return {
            ...f, group, cells, plugins: mine,
            unsigned: mine.filter((p) => newer.has(short(p.id))).map((p) => `${short(p.id)} ${newer.get(short(p.id))}`),
            sources: f.reads ? [{ needs: f.needs, reads: f.reads }] : mine.map((p) => ({ os: p.os, reads: p.platforms.reads, needs: p.platforms.needs })),
        };
    };
    const groups = GROUPS.map((g) => ({ title: g.title, rows: g.features.map((f) => rowOf(f, g.title)) }));
    const known = new Set(GROUPS.flatMap((g) => g.features.map((f) => f.id)));
    const others = plugins.filter((p) => !listOf(p.platforms.feature).some((f) => known.has(f)));
    if (others.length) {
        groups.push({ title: "Other plugins", rows: others.map((p) => {
            p.platforms = { ...p.platforms, feature: p.id };
            return rowOf({ id: p.id, title: p.manifest.name }, "Other plugins");
        }) });
    }
    return { plugins, groups };
}

export const { plugins, groups } = build();
export const rows = groups.flatMap((g) => g.rows);

const texts = (all: [id: string, limits: Limit[] | undefined][]) => Object.fromEntries(all.flatMap(([id, limits]) => (limits?.length ? [[id, limits.map((l) => l.text)] as const] : [])));
const same = (all: string[]) => Object.fromEntries(unique(all).sort().map((x) => [x, x]));
/** The English of the limits, by plugin or feature. */
export const limits = texts([...plugins.map((p): [string, Limit[] | undefined] => [short(p.id), p.platforms.limits]), ...rows.map((r): [string, Limit[] | undefined] => [r.id, limitsIn(r)])]);
/** What plugins and features need, in English. */
export const needs = same([...plugins.map((p) => p.platforms), ...rows].flatMap((x) => x.needs ?? []));
/** What a test recorded without its numbers and paths, "# packages", and these. */
export const pattern = (detail: string) => detail.replace(/\d+|\/\S+/g, "#");
export const valuesOf = (detail: string): string[] => detail.match(/\d+|\/\S+/g) ?? [];
export const records = same(Object.values(runs).flatMap((run) => Object.values(run.results)).flatMap((r: Result) => (r.detail && r.result !== "fail" ? [pattern(r.detail)] : [])));
export const count = (status: Status) => rows.reduce((n, r) => n + targets.filter((t) => cellOf(r, t).status === status).length, 0);
