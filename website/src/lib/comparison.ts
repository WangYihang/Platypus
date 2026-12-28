// The rows of docs/comparison.md that the first page shows. The guide is the
// only place where they are written; here they are only chosen.
import { read } from "./data.ts";
import { type Lang, ZH } from "./i18n.ts";
import { must } from "./util.ts";

/** By their English names. The Chinese guide has the same rows in the same order. */
export const CHOSEN = [
    "No inbound port on the host", "Through other hosts", "Software, services and containers", "Check for known vulnerabilities",
    "Search the logs of many hosts", "Recordings of terminals and desktops", "Single sign-on", "Desired state",
];

export const SIGNS = { "✓": "yes", "◐": "partly", "◇": "paid", "–": "no" } as const;
export type Status = (typeof SIGNS)[keyof typeof SIGNS];
export interface Cell { status: Status; word: string }
export interface Row { name: string; cells: Cell[] }

const cellsOf = (line: string) => line.split("|").slice(1, -1).map((x) => x.trim());
const isSign = (x: string): x is keyof typeof SIGNS => x in SIGNS;

/** All rows of the matrix: those whose cells begin with a sign. */
export function matrixOf(text: string) {
    const lines = text.split("\n").filter((l) => l.startsWith("|")).map(cellsOf);
    const products = must(lines.find((l) => l[1] === "Platypus"), "the head of the matrix").slice(1);
    const rows = lines.flatMap(([name = "", ...cells]): Row[] => {
        if (!cells.length || !isSign(cells[0]?.split(" ")[0] ?? "")) return [];
        return [{ name: name.replaceAll("`", ""), cells: cells.map((cell) => {
            const [sign = "", ...word] = cell.split(" ");
            if (!isSign(sign) || !word.length) throw new Error(`comparison.md, "${name}": "${cell}" is no sign with a word`);
            return { status: SIGNS[sign], word: word.join(" ") };
        }) }];
    });
    return { products, rows };
}

export const comparison = (lang: Lang) => matrixOf(read(lang === ZH ? "docs/zh/comparison.md" : "docs/comparison.md"));

/** The products, and the chosen rows in this language. */
export function compact(lang: Lang) {
    const names = comparison("en").rows.map((r) => r.name), { products, rows } = comparison(lang);
    return { products, rows: CHOSEN.map((name) => must(rows[names.indexOf(name)], `the row "${name}" of docs/comparison.md`)) };
}
