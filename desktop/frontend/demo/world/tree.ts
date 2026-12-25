import { changed } from "./changes";
import { DIR_SIZE, type Dir, FileError, type File, type Node, isWithin, nameOf, newDir, newFile, parentOf, sizeOf, walk } from "./files";
import { written } from "./rhythm";
import { now } from "./time";

/** A file system: what is below its mount point, without what is mounted further down. */
export interface Disk {
    mountpoint: string;
    device: string;
    fstype: string;
    total: number;
    /** How much fuller it got each day before the page was opened. */
    dailyGrowth: number;
    /** What was written and deleted since then, for the history. */
    changes: { at: number; bytes: number }[];
}

// What a file system needs for itself.
const OVERHEAD = 0.004;

function joined(a: Uint8Array, b: Uint8Array): Uint8Array {
    const all = new Uint8Array(a.length + b.length);
    all.set(a);
    all.set(b, a.length);
    return all;
}

/** Tree is the files of a host over its disks: the one place where files change. */
export class Tree {
    readonly root: Dir;

    constructor(
        readonly disks: Disk[],
        /** When the system came onto the host. */
        readonly installed: number,
    ) {
        this.root = newDir(installed);
    }

    find(path: string): Node | undefined {
        let node: Node | undefined = this.root;
        for (const part of path.split("/").filter(Boolean)) node = node?.kind === "dir" ? node.entries.get(part) : undefined;
        return node;
    }

    get(path: string): Node {
        const node = this.find(path);
        if (node) return node;
        const above = this.nearest(path);
        throw new FileError(above.kind === "file" ? "ENOTDIR" : "ENOENT", path);
    }

    dir(path: string): Dir {
        const node = this.get(path);
        if (node.kind !== "dir") throw new FileError("ENOTDIR", path);
        return node;
    }

    file(path: string): File {
        const node = this.get(path);
        if (node.kind !== "file") throw new FileError("EISDIR", path);
        return node;
    }

    private nearest(path: string): Node {
        let at = path;
        while (at !== "/" && !this.find(at)) at = parentOf(at);
        return this.find(at)!;
    }

    diskOf(path: string): Disk {
        return this.disks.filter((d) => isWithin(path, d.mountpoint)).sort((a, b) => b.mountpoint.length - a.mountpoint.length)[0]!;
    }

    /** What is below path; with oneDisk only on the disk of path. */
    *walk(path: string, oneDisk = false): Generator<[path: string, node: Node]> {
        const other = oneDisk ? this.disks.filter((d) => d.mountpoint !== path && isWithin(d.mountpoint, path)) : [];
        for (const found of walk(this.get(path), path)) {
            if (!other.some((d) => isWithin(found[0], d.mountpoint))) yield found;
        }
    }

    size(path: string, oneDisk = false): number {
        let bytes = 0;
        for (const [, node] of this.walk(path, oneDisk)) bytes += sizeOf(node);
        return bytes;
    }

    used(disk: Disk): number {
        return Math.round(disk.total * OVERHEAD) + (this.find(disk.mountpoint) ? this.size(disk.mountpoint, true) : 0);
    }

    free = (disk: Disk) => Math.max(0, disk.total - this.used(disk));

    /** The use at a time that has passed. */
    usedAt(disk: Disk, at: number, usedNow = this.used(disk)): number {
        const since = disk.changes.filter((c) => c.at > at).reduce((sum, c) => sum + c.bytes, 0);
        return Math.max(disk.total * OVERHEAD, usedNow - since - disk.dailyGrowth * Math.max(0, written(now()) - written(at)));
    }

    private note(path: string, bytes: number) {
        if (bytes !== 0) this.diskOf(path).changes.push({ at: now(), bytes });
        changed();
    }

    /** Puts a node into its directory. Whoever builds a host calls it before there is a history. */
    put(path: string, node: Node) {
        const dir = this.dir(parentOf(path));
        dir.entries.set(nameOf(path), node);
        return node;
    }

    mkdir(path: string, { parents = false, mode = 0o755, owner = "root" } = {}): void {
        const there = this.find(path);
        if (there) {
            if (parents && there.kind === "dir") return;
            throw new FileError("EEXIST", path);
        }
        if (parents) this.mkdir(parentOf(path), { parents, owner });
        this.put(path, newDir(now(), owner, mode));
        this.touchDir(path);
        this.note(path, DIR_SIZE);
    }

    write(path: string, content: string | Uint8Array | number, { append = false } = {}): void {
        const old = this.find(path);
        if (old?.kind === "dir") throw new FileError("EISDIR", path);
        let file = newFile(content, now(), old?.owner, old?.mode);
        if (append && old?.data && file.data) file = newFile(joined(old.data, file.data), now(), old.owner, old.mode);
        const more = file.size - (old?.size ?? 0);
        if (more > this.free(this.diskOf(path))) throw new FileError("ENOSPC", path);
        this.put(path, file);
        if (!old) this.touchDir(path);
        this.note(path, more);
    }

    /** What a program adds to its log: nobody waits for it, so the pages are not told. */
    append(path: string, text: string, at: number): void {
        const file = this.find(path);
        if (file?.kind !== "file" || !file.data) return;
        const data = joined(file.data, newFile(text, at).data!);
        this.put(path, { ...file, data, size: data.length, mtime: at });
    }

    remove(path: string, { recursive = false } = {}): void {
        const node = this.get(path);
        if (this.disks.some((d) => isWithin(d.mountpoint, path))) throw new FileError("EBUSY", path);
        if (node.kind === "dir" && node.entries.size > 0 && !recursive) throw new FileError("ENOTEMPTY", path);
        const bytes = this.size(path);
        this.dir(parentOf(path)).entries.delete(nameOf(path));
        this.touchDir(path);
        this.note(path, -bytes);
    }

    /** As the system does it: not to another disk. mv copies then. */
    rename(from: string, to: string): void {
        const node = this.get(from);
        if (isWithin(to, from)) throw new FileError("EINVAL", to);
        if (this.disks.some((d) => isWithin(d.mountpoint, from))) throw new FileError("EBUSY", from);
        if (this.diskOf(from) !== this.diskOf(to)) throw new FileError("EXDEV", to);
        const target = this.dir(parentOf(to)).entries.get(nameOf(to));
        if (target?.kind === "dir") throw new FileError("EEXIST", to);
        if (target) this.remove(to);
        this.dir(parentOf(from)).entries.delete(nameOf(from));
        this.put(to, node);
        this.touchDir(from);
        this.touchDir(to);
    }

    copy(from: string, to: string): void {
        if (isWithin(to, from)) throw new FileError("EINVAL", to);
        const there = this.find(to);
        const more = this.size(from) - (there ? this.size(to) : 0);
        if (more > this.free(this.diskOf(to))) throw new FileError("ENOSPC", to);
        const clone = (node: Node): Node =>
            node.kind === "file"
                ? { ...node, mtime: now() }
                : { ...node, mtime: now(), entries: new Map([...node.entries].map(([name, n]) => [name, clone(n)])) };
        this.put(to, clone(this.get(from)));
        this.touchDir(to);
        this.note(to, more);
    }

    private touchDir(path: string) {
        this.dir(parentOf(path)).mtime = now();
    }
}
