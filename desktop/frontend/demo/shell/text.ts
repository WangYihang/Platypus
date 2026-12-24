import { catchUp } from "../world/live";
import { now } from "../world/time";
import { resolvePath, textOf } from "../world/files";
import { type Command, type Commands, type Context, Failure, each, options, pause } from "./command";
import { attempt } from "./files";

/** The lines of a text, without an empty one after the last line break. */
export const linesOf = (text: string) => (text === "" ? [] : text.replace(/\n$/, "").split("\n"));
const joined = (lines: string[]) => lines.map((l) => `${l}\n`).join("");

function readFile(c: Context, path: string): string {
    const file = attempt(path, () => c.files.file(resolvePath(path, c.cwd)));
    if (!file.data) throw new Failure(`${path}: the demo has only the size of this file, not its content`);
    return textOf(file);
}

/** Runs step for the text of each file, or for what came through the pipe. */
function texts(c: Context, paths: string[], step: (text: string, path?: string) => void): number {
    if (paths.length > 0) return each(c, paths, (path) => step(readFile(c, path), path));
    if (c.input === undefined) throw new Failure("needs a file, or a pipe: the demo does not read from the keyboard");
    step(c.input);
    return 0;
}

/** Changes the text of each file, on the screen or in the file itself. */
export function edited(c: Context, paths: string[], change: (text: string) => string, inPlace: boolean): number {
    return texts(c, paths, (text, path) => {
        if (inPlace && path !== undefined) attempt(path, () => c.files.write(resolvePath(path, c.cwd), change(text)));
        else c.out(change(text));
    });
}

const cat: Command = {
    help: "show a file (-n with line numbers)",
    run(c) {
        const { has, rest } = options(c.args, "n A");
        let n = 0;
        return texts(c, rest, (text) => c.out(has("n") ? joined(linesOf(text).map((l) => `${String(++n).padStart(6)}  ${l}`)) : text));
    },
};

/** head -5 is head -n 5. */
const counted = (args: string[]) => args.map((a) => a.replace(/^-(\d+)$/, "-n$1"));

function count(value = "10"): number {
    const n = Math.abs(Number(value));
    if (Number.isNaN(n)) throw new Failure(`invalid number of lines: '${value}'`);
    return n;
}

const head: Command = {
    help: "show the first lines (-n 5)",
    run(c) {
        const { value, rest } = options(counted(c.args), "n: lines:");
        return texts(c, rest, (text) => c.out(joined(linesOf(text).slice(0, count(value("n", "lines"))))));
    },
};

const tail: Command = {
    help: "show the last lines (-n 5, -f to follow)",
    async run(c) {
        const { has, value, rest } = options(counted(c.args), "n: lines: f F follow");
        const lines = count(value("n", "lines"));
        const code = texts(c, rest, (text) => c.out(joined(lines > 0 ? linesOf(text).slice(-lines) : [])));
        if (code || !has("f", "F", "follow") || !rest[0]) return code;
        let seen = readFile(c, rest[0]).length;
        while (!(await pause(500, c.signal))) {
            catchUp([c.host], now());
            const text = readFile(c, rest[0]);
            if (text.length > seen) c.out(text.slice(seen));
            seen = text.length;
        }
        return 130;
    },
};

function matcher(expression: string, has: (...n: string[]) => boolean): RegExp {
    const text = has("F") ? expression.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") : expression;
    return regular(text, has("E", "F"), has("i") ? "gi" : "g");
}

export function regular(expression: string, extended: boolean, flags = ""): RegExp {
    // Without -E, ( ) | + ? { } are plain characters, and special only behind a backslash.
    const text = extended ? expression : expression.replace(/\\?[+?{}()|]/g, (c) => (c.length > 1 ? c.slice(1) : `\\${c}`));
    try {
        return new RegExp(text, flags);
    } catch {
        throw new Failure(`invalid regular expression: ${expression}`, 2);
    }
}

const grep: Command = {
    help: "show the lines that fit (-i -v -n -c -r -E -F)",
    run(c) {
        const { has, rest } = options(c.args, "i v n c r R E F l q color:");
        const [expression, ...named] = rest;
        if (expression === undefined) throw new Failure("usage: grep [-ivncrEF] PATTERN [FILE]...", 2);
        const wanted = matcher(expression, has);
        const recursive = has("r", "R");
        const paths = recursive ? (named.length > 0 ? named : ["."]).flatMap((p) => below(c, p)) : named;
        let found = 0;
        const code = texts(c, paths, (text, path) => {
            const prefix = path !== undefined && (recursive || paths.length > 1) ? `${path}:` : "";
            const hits = linesOf(text).map((line, i): [string, number] => [line, i + 1]).filter(([line]) => (line.search(wanted) >= 0) !== has("v"));
            found += hits.length;
            if (has("q")) return;
            if (has("l")) return hits.length > 0 && c.out(`${path ?? "(standard input)"}\n`);
            if (has("c")) return c.out(`${prefix}${hits.length}\n`);
            const mark = (line: string) => (c.columns && !has("v") ? line.replace(wanted, (m) => (m ? `\x1b[1;31m${m}\x1b[0m` : m)) : line);
            c.out(joined(hits.map(([line, n]) => `${prefix}${has("n") ? `${n}:` : ""}${mark(line)}`)));
        });
        return code ? 2 : found > 0 ? 0 : 1;
    },
};

/** The files below a path that have a text. */
function below(c: Context, path: string): string[] {
    const full = resolvePath(path, c.cwd);
    const all = attempt(path, () => [...c.files.walk(full)]);
    return all.filter(([, n]) => n.kind === "file" && n.data).map(([p]) => path.replace(/\/$/, "") + p.slice(full === "/" ? 0 : full.length));
}

const wc: Command = {
    help: "count lines, words and bytes (-l -w -c)",
    run(c) {
        const { has, rest } = options(c.args, "l w c m");
        return texts(c, rest, (text, path) => {
            const counts = { l: text.split("\n").length - 1, w: text.split(/\s+/).filter(Boolean).length, c: new TextEncoder().encode(text).length };
            const asked = (["l", "w", "c"] as const).filter((k) => has(k) || !has("l", "w", "c", "m"));
            const shown = asked.map((k) => String(counts[k]));
            c.out(`${(shown.length > 1 ? shown.map((s) => s.padStart(7)) : shown).join(" ")}${path ? ` ${path}` : ""}\n`);
        });
    },
};

const UNITS: Record<string, number> = { K: 1, M: 2, G: 3, T: 4 };
const humanValue = (text: string) => {
    const [, n = "0", unit = ""] = /^\s*(-?[\d.]+)([KMGT]?)/.exec(text) ?? [];
    return Number(n) * 1024 ** (UNITS[unit] ?? 0);
};

const sort: Command = {
    help: "sort lines (-n -h -r -u -k 2)",
    run(c) {
        const { has, value, rest } = options(c.args, "n h r u k: t:");
        const column = parseInt(value("k") ?? "0", 10);
        const by = value("t") ?? /\s+/;
        const key = (line: string) => (column > 0 ? (line.trimStart().split(by)[column - 1] ?? "") : line);
        const all: string[] = [];
        const code = texts(c, rest, (text) => all.push(...linesOf(text)));
        const number = has("h") ? humanValue : has("n") ? (s: string) => parseFloat(s) || 0 : undefined;
        const text = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);
        all.sort((a, b) => (number ? number(key(a)) - number(key(b)) : text(key(a), key(b))) || text(a, b));
        if (has("r")) all.reverse();
        c.out(joined(has("u") ? [...new Set(all)] : all));
        return code;
    },
};

const uniq: Command = {
    help: "leave out lines that repeat (-c counts them)",
    run(c) {
        const { has, rest } = options(c.args, "c d u");
        return texts(c, rest, (text) => {
            const runs: [string, number][] = [];
            for (const line of linesOf(text)) {
                const last = runs.at(-1);
                if (last?.[0] === line) last[1]++;
                else runs.push([line, 1]);
            }
            const shown = runs.filter(([, n]) => (!has("d") || n > 1) && (!has("u") || n === 1));
            c.out(joined(shown.map(([line, n]) => (has("c") ? `${String(n).padStart(7)} ${line}` : line))));
        });
    },
};

const cut: Command = {
    help: "show fields of each line (-d ' ' -f 1,3)",
    run(c) {
        const { value, rest } = options(c.args, "d: f:");
        const fields = (value("f") ?? "").split(",").map(Number);
        if (fields.some((f) => !(f > 0))) throw new Failure("you must specify a list of fields, such as -f 1,3");
        const by = value("d") ?? "\t";
        return texts(c, rest, (text) => c.out(joined(linesOf(text).map((l) => (l.includes(by) ? fields.flatMap((f) => l.split(by)[f - 1] ?? []).join(by) : l)))));
    },
};

const tee: Command = {
    help: "write to a file and go on (-a to append)",
    run(c) {
        const { has, rest } = options(c.args, "a");
        return texts(c, [], (text) => {
            c.out(text);
            for (const path of rest) attempt(path, () => c.files.write(resolvePath(path, c.cwd), text, { append: has("a") }));
        });
    },
};

const pager: Command = { help: "show a file; the demo shows all of it at once", run: (c) => cat.run({ ...c, args: c.args.filter((a) => !a.startsWith("-")) }) };

export const textCommands: Commands = { cat, less: pager, more: pager, head, tail, grep, wc, sort, uniq, cut, tee };
