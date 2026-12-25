import { byName, joinPath, resolvePath, sizeOf } from "../world/files";
import type { Node } from "../world/files";
import type { Disk } from "../world/tree";
import { type Command, type Context, Failure, columns, each, human, options } from "./command";

const KB = 1024;

export const df: Command = {
    help: "show how full the disks are (-h)",
    run(c) {
        const { has, rest } = options(c.args, "h H T a k x: t: human-readable print-type");
        const disks = rest.length === 0 ? c.files.disks : [...new Set(rest.map((p) => (c.files.get(resolvePath(p, c.cwd)), c.files.diskOf(resolvePath(p, c.cwd)))))];
        const readable = has("h", "H", "human-readable");
        const size = (bytes: number) => (readable ? human(bytes) : String(Math.ceil(bytes / KB)));
        const type = has("T", "print-type");
        const row = (d: Disk) => {
            const used = c.files.used(d);
            return [d.device, ...(type ? [d.fstype] : []), size(d.total), size(used), size(d.total - used), `${Math.ceil((used / d.total) * 100)}%`, d.mountpoint];
        };
        const head = ["Filesystem", ...(type ? ["Type"] : []), readable ? "Size" : "1K-blocks", "Used", readable ? "Avail" : "Available", "Use%", "Mounted on"];
        const first = type ? 2 : 1;
        c.out(columns([head, ...disks.map(row)], [first, first + 1, first + 2, first + 3]));
    },
};

interface Usage {
    depth: number;
    files: boolean;
    show: (bytes: number, path: string) => void;
}

/** The size of all below, said for each directory down to a depth, those further down first. */
function usage(c: Context, path: string, shown: string, node: Node, { depth, files, show }: Usage, own?: Disk): number {
    let bytes = sizeOf(node);
    if (node.kind === "dir") {
        for (const [name, child] of [...node.entries].sort(byName)) {
            const below = joinPath(path, name);
            if (own && c.files.diskOf(below) !== own) continue;
            bytes += usage(c, below, joinPath(shown, name), child, { depth: depth - 1, files, show }, own);
        }
    }
    if (depth >= 0 && (node.kind === "dir" || files)) show(bytes, shown);
    return bytes;
}

export const du: Command = {
    help: "show what directories take (-s -h -d 1 -a -x -c)",
    run(c) {
        const { has, value, rest } = options(c.args, "s h a x c k d: summarize human-readable all total one-file-system max-depth:");
        const depth = has("s", "summarize") ? 0 : Number(value("d", "max-depth") ?? Infinity);
        if (Number.isNaN(depth)) throw new Failure(`invalid maximum depth '${value("d", "max-depth")}'`);
        const size = (bytes: number) => (has("h", "human-readable") ? human(bytes) : String(Math.ceil(bytes / KB)));
        const show = (bytes: number, path: string) => c.out(`${size(bytes)}\t${path}\n`);
        let total = 0;
        const code = each(c, rest.length > 0 ? rest : ["."], (path) => {
            const full = resolvePath(path, c.cwd);
            const node = c.files.find(full);
            if (!node) throw new Failure(`cannot access '${path}': No such file or directory`);
            const plain = path.replace(/(.)\/+$/, "$1");
            // A file that is named is shown, also without -a.
            if (node.kind === "file") show(node.size, plain);
            total += node.kind === "file" ? node.size : usage(c, full, plain, node, { depth, files: has("a", "all"), show }, has("x", "one-file-system") ? c.files.diskOf(full) : undefined);
        });
        if (has("c", "total")) show(total, "total");
        return code;
    },
};
