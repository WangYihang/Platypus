// What the platform page says about one cell of its table, for the box that
// opens on it. The page writes every sentence once, in a list; a cell has the
// numbers of its sentences.
import { readFileSync } from "node:fs";
import path from "node:path";
import { RELEASE } from "../../site.config.mjs";
import { limits as english, pattern, short, valuesOf } from "./matrix.mjs";
import { fill } from "./words.mjs";

const since = JSON.parse(readFileSync(path.join(process.cwd(), "data/since.json"), "utf8"));
const day = Object.fromEntries(since.releases.map((r) => [r.tag, r.date]));
if (!day[RELEASE]) throw new Error(`data/since.json does not know ${RELEASE}: run "pnpm since"`);

const ONE = { entries: "entry", processes: "process" };
// Tests record "1 jobs"; the page says "1 job".
const counted = (text) => text.replace(/\b1 ([a-z]+s)\b/g, (_, w) => `1 ${ONE[w] ?? w.slice(0, -1)}`);

/** The texts of a page in lang: t are its own words, the rest is beside the English data. */
export function texts(t, { limits, needs, records }) {
    // What a test recorded. What has no words yet, such as an error, stays as it is.
    const record = (detail) => { const values = valuesOf(detail); return counted(records[pattern(detail)]?.replace(/#/g, () => values.shift()) ?? detail); };
    const list = (names) => names.map((n) => needs[n]).join(t.comma);
    const note = ({ limit, say, ...values }) => limit ? limits[limit[0]][limit[1]] : fill(t.cells[say], { ...values, ...(values.why && { why: record(values.why) }), ...(values.needs && { needs: list(values.needs) }) });
    return { t, record, list, note };
}

function saw({ saw: detail }, plugin, { t, record }) {
    // The test puts something known on the host first and looks for it.
    const planted = [plugin?.platforms.probe ?? []].flat().some((p) => p.seed && p.contains);
    return [detail && fill(t.cells.record, { what: record(detail).replace(/^./, (c) => c.toUpperCase()) }), planted && t.cells.planted].filter(Boolean).join(t.gap) || t.cells.expected;
}

/** The lines about a cell, as [name, text]. */
export function lines(row, x, own) {
    const { status, notes, test, plugin } = row.cells[x.id], { t, note } = own, says = t.cells;
    const why = notes.map(note);
    if (status === "none") return [[says.why, why.join(t.gap) || fill(says.none, { name: x.name })]];
    const tag = since.features[row.id]?.[x.id];
    // Some notes say already that there was no test.
    if (!test && !notes.some((n) => n.say === "skipped" || n.say === "failed" || (n.limit && /not tried/i.test(english[n.limit[0]][n.limit[1]])))) why.push(fill(says.untested, { name: x.name }));
    return [
        [says.since, tag ? fill(says.version, { tag, date: day[tag] }) : says.next],
        test && [t.lines.test, fill(says.test, { ...test, environment: t.environments[test.environment] })],
        test && [says.saw, saw(test, plugin, own)],
        plugin && [t.features.plugin, `${short(plugin.id)} ${plugin.version}`],
        why.length > 0 && [status === "limited" ? t.lines.limits : says.why, why.join(t.gap)],
    ].filter(Boolean);
}

/** A list of sentences and a function that turns lines, as [name, text], into their numbers. */
export function words() {
    const list = [], number = new Map();
    const n = (text) => { if (!number.has(text)) number.set(text, list.push(text) - 1); return number.get(text); };
    return { list, code: (lines) => lines.flat().map(n).join(" ") };
}
