// What the platform page says about one cell of its table, for the box that
// opens on it. The page writes every sentence once, in a list; a cell has the
// numbers of its sentences.
import { readFileSync } from "node:fs";
import path from "node:path";
import { RELEASE } from "../../site.config.mjs";
import { short } from "./matrix.mjs";

const since = JSON.parse(readFileSync(path.join(process.cwd(), "data/since.json"), "utf8"));
const day = Object.fromEntries(since.releases.map((r) => [r.tag, r.date]));
if (!day[RELEASE]) throw new Error(`data/since.json does not know ${RELEASE}: run "pnpm since"`);

const ONE = { entries: "entry", processes: "process" };
// Tests record "1 jobs"; the page says "1 job".
const counted = (text) => text.replace(/\b1 ([a-z]+s)\b/g, (_, w) => `1 ${ONE[w] ?? w.slice(0, -1)}`);

function saw({ saw: detail }, plugin) {
    // The test puts something known on the host first and looks for it.
    const planted = [plugin?.platforms.probe ?? []].flat().some((p) => p.seed && p.contains);
    return [detail && `${counted(detail).replace(/^./, (c) => c.toUpperCase())}.`, planted && "What the test had put on the host was among them."].filter(Boolean).join(" ")
        || "The answer that was expected. No more was recorded.";
}

/** The lines about a cell, as [name, text]. */
export function lines(row, t) {
    const { status, notes, test, plugin } = row.cells[t.id];
    if (status === "none") return [["Why", notes.join(" ") || `It is not written for ${t.name}.`]];
    const tag = since.features[row.id]?.[t.id];
    const why = [...notes];
    if (!test && !notes.some((n) => /not tested|not tried|test of/i.test(n))) why.push(`It is written, but no test on ${t.name} is recorded.`);
    return [
        ["Since", tag ? `${tag}, ${day[tag]}` : "Next version, not released yet"],
        test && ["Last test", `${test.date}, ${test.release}, in a ${test.environment} on ${test.arch}`],
        test && ["Test saw", saw(test, plugin)],
        plugin && ["Plugin", `${short(plugin.id)} ${plugin.version}`],
        why.length > 0 && [status === "limited" ? "Limits" : "Why", why.join(" ")],
    ].filter(Boolean);
}

/** A list of sentences and a function that turns lines, as [name, text], into their numbers. */
export function words() {
    const list = [], number = new Map();
    const n = (text) => { if (!number.has(text)) number.set(text, list.push(text) - 1); return number.get(text); };
    return { list, code: (lines) => lines.flat().map(n).join(" ") };
}
