import { type Dir, FileError, type Node, bytesOf, joinPath, nameOf, resolvePath, sizeOf } from "../world/files";
import { stamp } from "../world/base";
import { DAY, now } from "../world/time";
import { type Command, type Commands, type Context, Failure, columns, each, human, options } from "./command";
import { find } from "./find";
import { df, du } from "./space";

const at = (c: Context, path: string) => resolvePath(path, c.cwd);

/** Does something with the files, with the message of the command if it does not work. */
export function attempt<T>(what: string, step: () => T): T {
    try {
        return step();
    } catch (e) {
        if (e instanceof FileError) throw new Failure(`${what}: ${e.message}`);
        throw e;
    }
}

const BITS = ["---", "--x", "-w-", "-wx", "r--", "r-x", "rw-", "rwx"];

export function modeText(node: Node): string {
    const sticky = node.mode & 0o1000 ? "t" : undefined;
    const text = [6, 3, 0].map((shift) => BITS[(node.mode >> shift) & 7]!).join("");
    return (node.kind === "dir" ? "d" : "-") + (sticky ? text.slice(0, -1) + sticky : text);
}

const colored = (name: string, node: Node) =>
    node.kind === "dir" ? `\x1b[1;34m${name}\x1b[0m` : /\.(gz|zip|tar|deb)$/.test(name) ? `\x1b[1;31m${name}\x1b[0m` : name;

/** As ls writes it: the time of day, or the year if it is long ago. */
function dateOf(mtime: number): string {
    const text = stamp(mtime);
    return now() - mtime > 180 * DAY ? `${text.slice(0, 6)}  ${new Date(mtime * 1000).getUTCFullYear()}` : text.slice(0, -3);
}

type Entry = [name: string, node: Node];

function sorted(entries: Entry[], has: (...n: string[]) => boolean): Entry[] {
    const by = has("S") ? (a: Entry, b: Entry) => sizeOf(b[1]) - sizeOf(a[1]) : has("t") ? (a: Entry, b: Entry) => b[1].mtime - a[1].mtime : (a: Entry, b: Entry) => (a[0] < b[0] ? -1 : 1);
    entries.sort(by);
    return has("r") ? entries.reverse() : entries;
}

const ls: Command = {
    help: "list a directory (-l -a -h -S -t -r -d)",
    run(c) {
        const { has, rest } = options(c.name === "ll" ? ["-l", ...c.args] : c.args, "l a A h S t r d 1 F color: all human-readable");
        const show = (entries: Entry[]) => {
            const names = sorted(entries, has).map(([name, node]): [string, Node] => [colored(name, node), node]);
            if (!has("l")) return names.length > 0 && c.out(names.map(([n]) => n).join(has("1") || !c.columns ? "\n" : "  ") + "\n");
            const size = (n: Node) => (has("h", "human-readable") ? human(sizeOf(n)) : String(sizeOf(n)));
            c.out(columns(names.map(([name, n]) => [modeText(n), n.kind === "dir" ? "2" : "1", n.owner, n.owner, size(n), dateOf(n.mtime), name]), [1, 4]));
        };
        const list = (path: string, dir: Dir) => {
            const all = has("a", "all") ? ([[".", dir], ["..", c.files.find(resolvePath("..", at(c, path)))!]] as Entry[]) : [];
            show([...all, ...[...dir.entries].filter(([n]) => has("a", "A", "all") || !n.startsWith("."))]);
        };
        const paths = rest.length > 0 ? rest : ["."];
        const single: Entry[] = [];
        const dirs: [string, Dir][] = [];
        const code = each(c, paths, (path) => {
            const node = attempt(`cannot access '${path}'`, () => c.files.get(at(c, path)));
            if (node.kind === "dir" && !has("d")) dirs.push([path, node]);
            else single.push([path, node]);
        });
        if (single.length > 0) show(single);
        dirs.forEach(([path, dir], i) => {
            if (paths.length > 1) c.out(`${i + single.length > 0 ? "\n" : ""}${path}:\n`);
            list(path, dir);
        });
        return code && 2;
    },
};

const needed = (c: Context, rest: string[], count = 1) => {
    if (rest.length < count) throw new Failure(rest.length === 0 ? "missing operand" : `missing destination file operand after '${rest[0]}'`);
    return rest;
};

const rm: Command = {
    help: "delete files, and directories with -r",
    run(c) {
        const { has, rest } = options(c.args, "r R f i v recursive force verbose");
        if (!has("f", "force")) needed(c, rest);
        const recursive = has("r", "R", "recursive");
        return each(c, rest, (path) => {
            const full = at(c, path);
            if (full === "/") throw new Failure("it is dangerous to operate recursively on '/'");
            const node = c.files.find(full);
            if (!node && has("f", "force")) return;
            if (node?.kind === "dir" && !recursive) throw new Failure(`cannot remove '${path}': Is a directory`);
            attempt(`cannot remove '${path}'`, () => c.files.remove(full, { recursive }));
            if (has("v", "verbose")) c.out(`removed '${path}'\n`);
        });
    },
};

/** Where a file goes: into the target if that is a directory. */
function target(c: Context, from: string, to: string): string {
    const full = at(c, to);
    return c.files.find(full)?.kind === "dir" ? joinPath(full, nameOf(at(c, from))) : full;
}

function several(c: Context, rest: string[], step: (from: string, to: string) => void): number {
    needed(c, rest, 2);
    const to = rest.at(-1)!;
    if (rest.length > 2 && c.files.find(at(c, to))?.kind !== "dir") throw new Failure(`target '${to}' is not a directory`);
    return each(c, rest.slice(0, -1), (from) => step(from, target(c, from, to)));
}

const mv: Command = {
    help: "move or rename files",
    run(c) {
        return several(c, options(c.args, "f i v n").rest, (from, to) => {
            const [source, disk] = [at(c, from), c.files.diskOf(at(c, from))];
            attempt(`cannot move '${from}'`, () => {
                if (disk === c.files.diskOf(to)) return c.files.rename(source, to);
                c.files.copy(source, to);
                c.files.remove(source, { recursive: true });
            });
        });
    },
};

const cp: Command = {
    help: "copy files, and directories with -r",
    run(c) {
        const { has, rest } = options(c.args, "r R a f i p v");
        return several(c, rest, (from, to) => {
            const node = attempt(`cannot stat '${from}'`, () => c.files.get(at(c, from)));
            if (node.kind === "dir" && !has("r", "R", "a")) throw new Failure(`-r not specified; omitting directory '${from}'`);
            attempt(`error writing '${to}'`, () => c.files.copy(at(c, from), to));
        });
    },
};

const touch: Command = {
    help: "make an empty file, or set its time to now",
    run: (c) =>
        each(c, needed(c, options(c.args, "a m c").rest), (path) => {
            const node = c.files.find(at(c, path));
            if (node) node.mtime = Math.floor(Date.now() / 1000);
            else attempt(`cannot touch '${path}'`, () => c.files.write(at(c, path), ""));
        }),
};

const mkdir: Command = {
    help: "make a directory (-p with those above)",
    run(c) {
        const { has, rest } = options(c.args, "p parents");
        return each(c, needed(c, rest), (path) => attempt(`cannot create directory '${path}'`, () => c.files.mkdir(at(c, path), { parents: has("p", "parents") })));
    },
};

const rmdir: Command = {
    help: "delete an empty directory",
    run: (c) =>
        each(c, needed(c, options(c.args, "p").rest), (path) =>
            attempt(`failed to remove '${path}'`, () => {
                c.files.dir(at(c, path));
                c.files.remove(at(c, path));
            }),
        ),
};

const chmod: Command = {
    help: "set permissions, as in chmod 640 FILE",
    run(c) {
        const [mode = "", ...paths] = needed(c, options(c.args, "R").rest, 2);
        if (!/^[0-7]{3,4}$/.test(mode)) throw new Failure(`invalid mode: '${mode}' (the demo takes numbers, such as 640)`);
        return each(c, paths, (path) => {
            attempt(`cannot access '${path}'`, () => c.files.get(at(c, path))).mode = parseInt(mode, 8);
        });
    },
};

const stat: Command = {
    help: "show size, permissions and time of a file",
    run: (c) =>
        each(c, needed(c, c.args), (path) => {
            const n = attempt(`cannot statx '${path}'`, () => c.files.get(at(c, path)));
            const kind = n.kind === "dir" ? "directory" : "regular file";
            c.out(`  File: ${path}\n  Size: ${sizeOf(n)}\t${kind}\nAccess: (${n.mode.toString(8).padStart(4, "0")}/${modeText(n)})  Uid: ${n.owner}\nModify: ${new Date(n.mtime * 1000).toISOString().replace("T", " ").slice(0, 19)} +0000\n`);
        }),
};

function kindOf(node: Node, path: string): string {
    if (node.kind === "dir") return "directory";
    if (node.size === 0) return "empty";
    const known: [RegExp, string][] = [[/\.t?gz$/, "gzip compressed data"], [/\.zip$/, "Zip archive data"], [/\.tar$/, "POSIX tar archive"]];
    const byName = known.find(([end]) => end.test(path))?.[1];
    return byName ?? (node.data && !bytesOf(node, 0, 512).includes(0) ? "ASCII text" : "data");
}

const file: Command = {
    help: "say what kind of file it is",
    run: (c) => each(c, needed(c, c.args), (path) => c.out(`${path}: ${kindOf(attempt(`cannot open '${path}'`, () => c.files.get(at(c, path))), path)}\n`)),
};

const cd: Command = {
    help: "change the directory",
    run(c) {
        const [to = "~"] = c.args;
        const path = to === "-" ? (c.env.get("OLDPWD") ?? c.cwd) : to === "~" ? c.env.get("HOME")! : at(c, to);
        attempt(to, () => c.files.dir(path));
        c.cd(path);
        if (to === "-") c.out(`${path}\n`);
    },
};

export const fileCommands: Commands = {
    ls, ll: { ...ls, help: "ls -l" }, cd, pwd: { help: "say in which directory you are", run: (c) => c.out(`${c.cwd}\n`) }, df, du, find, rm, mv, cp, mkdir, rmdir, touch, chmod, stat, file,
};
