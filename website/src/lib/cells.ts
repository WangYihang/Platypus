// What the platform page says about one cell of its table, for the box that
// opens on it. The page writes every sentence once, in a list; a cell has the
// numbers of its sentences.
import { short } from "../../scripts/plugins.ts";
import { RELEASE } from "../../site.config.ts";
import { type Directory, type Target, readSince } from "./data.ts";
import { listOf, must } from "./util.ts";
import { type Cell, type Note, type Row, type Test, cellOf, limits as english, pattern, valuesOf } from "./matrix.ts";
import { type Words, fill } from "./words.ts";

/** A line of a box, as [name, text]. */
export type Line = [name: string, text: string];
type PageWords = Words<"compatibility">;

const since = readSince();
const day = Object.fromEntries(since.releases.map((r) => [r.tag, r.date]));
if (!day[RELEASE]) throw new Error(`data/since.json does not know ${RELEASE}: run "pnpm since"`);

const ONE: Record<string, string> = { entries: "entry", processes: "process" };
// Tests record "1 jobs"; the page says "1 job".
const counted = (text: string) => text.replace(/\b1 ([a-z]+s)\b/g, (_, w: string) => `1 ${ONE[w] ?? w.slice(0, -1)}`);

const limitOf = (limits: Record<string, string[]>, [id, n]: [string, number]) => must(limits[id]?.[n], `the text of limit ${n} of ${id}`);

/** The texts of a page in lang: t are its own words, the rest is beside the English data. */
export function texts(t: PageWords, { limits, needs, records }: Pick<Directory, "limits" | "needs" | "records">) {
    // What a test recorded. What has no words yet, such as an error, stays as it is.
    const record = (detail: string) => { const values = valuesOf(detail); return counted(records[pattern(detail)]?.replace(/#/g, () => values.shift() ?? "") ?? detail); };
    const list = (names: string[]) => names.map((n) => must(needs[n], `the text of "${n}"`)).join(t.comma);
    const note = (n: Note) => {
        if ("limit" in n) return limitOf(limits, n.limit);
        const why = "why" in n && n.why ? { why: record(n.why) } : {}, needs = "needs" in n ? { needs: list(n.needs) } : {};
        return fill(t.cells[n.say], { ...n, ...why, ...needs });
    };
    return { t, record, list, note };
}
type Own = ReturnType<typeof texts>;

function saw({ saw: detail }: Test, plugin: Cell["plugin"], { t, record }: Own) {
    // The test puts something known on the host first and looks for it.
    const planted = listOf(plugin?.platforms.probe).some((p) => p.seed && p.contains);
    return [detail && fill(t.cells.record, { what: record(detail).replace(/^./, (c) => c.toUpperCase()) }), planted && t.cells.planted].filter(Boolean).join(t.gap) || t.cells.expected;
}

/** The lines about a cell, as [name, text]. */
export function lines(row: Row, x: Target, own: Own): Line[] {
    const { status, notes, test, plugin } = cellOf(row, x), { t, note } = own, says = t.cells;
    const why = notes.map(note);
    if (status === "none") return [[says.why, why.join(t.gap) || fill(says.none, { name: x.name })]];
    const tag = since.features[row.id]?.[x.id];
    // Some notes say already that there was no test.
    if (!test && !notes.some((n) => ("limit" in n ? /not tried/i.test(limitOf(english, n.limit)) : n.say === "skipped" || n.say === "failed"))) why.push(fill(says.untested, { name: x.name }));
    return [
        [says.since, tag ? fill(says.version, { tag, date: day[tag] }) : says.next],
        ...(test ? [
            [t.lines.test, fill(says.test, { ...test, environment: t.environments[test.environment] })] satisfies Line,
            [says.saw, saw(test, plugin, own)] satisfies Line,
        ] : []),
        ...(plugin ? [[t.features.plugin, `${short(plugin.id)} ${plugin.version}`] satisfies Line] : []),
        ...(why.length ? [[status === "limited" ? t.lines.limits : says.why, why.join(t.gap)] satisfies Line] : []),
    ];
}

/** A list of sentences and a function that turns lines, as [name, text], into their numbers. */
export function words() {
    const list: string[] = [], number = new Map<string, number>();
    const n = (text: string) => { const known = number.get(text) ?? list.push(text) - 1; number.set(text, known); return known; };
    return { list, code: (lines: Line[]) => lines.flat().map(n).join(" ") };
}
