import { type Node, byName, joinPath, nameOf, resolvePath, sizeOf } from "../world/files";
import { DAY, GB, KB, MB, now } from "../world/time";
import { type Command, Failure } from "./command";
import { pattern } from "./expand";

type Test = (path: string, node: Node) => boolean;

/** +100M, -5, 0: more, less, or as many. */
function compare(text: string, unit = 1): (n: number) => boolean {
    const amount = Number(text.replace(/^[+-]/, "")) * unit;
    if (Number.isNaN(amount)) throw new Failure(`invalid argument '${text}'`);
    return text.startsWith("+") ? (n) => n > amount : text.startsWith("-") ? (n) => n < amount : (n) => Math.ceil(n / unit) === amount / unit;
}

const UNITS: Record<string, number> = { c: 1, k: KB, M: MB, G: GB };

const TESTS: Record<string, (value: string) => Test> = {
    "-name": (v) => (path) => pattern(v).test(nameOf(path)),
    "-iname": (v) => (path) => pattern(v.toLowerCase()).test(nameOf(path).toLowerCase()),
    "-type": (v) => (_, node) => node.kind === (v === "d" ? "dir" : "file"),
    "-size": (v) => {
        const fits = compare(v.replace(/[ckMG]$/, ""), UNITS[v.at(-1)!] ?? 512);
        return (_, node) => fits(sizeOf(node));
    },
    "-mtime": (v) => {
        const fits = compare(v);
        return (_, node) => fits(Math.floor((now() - node.mtime) / DAY));
    },
};

function read(args: string[]) {
    const paths: string[] = [];
    const tests: Test[] = [];
    const set = { depth: Infinity, remove: false };
    const queue = [...args];
    while (queue.length > 0) {
        const arg = queue.shift()!;
        if (!arg.startsWith("-")) {
            paths.push(arg);
        } else if (arg === "-delete") {
            set.remove = true;
        } else if (!["-print", "-xdev"].includes(arg)) {
            const value = queue.shift();
            const test = TESTS[arg];
            if (!test && arg !== "-maxdepth") throw new Failure(`unknown predicate '${arg}' (the demo has ${Object.keys(TESTS).join(", ")}, -maxdepth and -delete)`);
            if (value === undefined) throw new Failure(`missing argument to '${arg}'`);
            if (test) tests.push(test(value));
            else set.depth = Number(value);
        }
    }
    return { paths: paths.length > 0 ? paths : ["."], tests, ...set };
}

function search(shown: string, node: Node, depth: number, tests: Test[]): string[] {
    const here = tests.every((t) => t(shown, node)) ? [shown] : [];
    const below = node.kind === "dir" && depth > 0 ? [...node.entries].sort(byName).flatMap(([name, n]) => search(joinPath(shown, name), n, depth - 1, tests)) : [];
    return [...here, ...below];
}

export const find: Command = {
    help: "find files (-name '*.gz' -size +1G -type f -mtime +30 -delete)",
    run(c) {
        const { paths, tests, depth, remove } = read(c.args);
        for (const path of paths) {
            const node = c.files.find(resolvePath(path, c.cwd));
            if (!node) throw new Failure(`'${path}': No such file or directory`);
            const found = search(path, node, depth, tests);
            // What is in a directory goes before it.
            if (remove) for (const f of found.toReversed()) c.files.remove(resolvePath(f, c.cwd));
            else c.out(found.map((f) => `${f}\n`).join(""));
        }
    },
};
