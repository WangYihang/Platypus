// The files of one host, in memory. A file has its text, or only a size: nobody downloads
// the 148 GB of the backup, but every page and command counts them.

export interface File {
    kind: "file";
    size: number;
    mode: number;
    owner: string;
    /** Seconds since the epoch, as everywhere in the demo. */
    mtime: number;
    data?: Uint8Array;
}

export interface Dir {
    kind: "dir";
    mode: number;
    owner: string;
    mtime: number;
    entries: Map<string, Node>;
}

export type Node = File | Dir;

/** What a call to the system answers when it does not work; the text is the one of Linux. */
export class FileError extends Error {
    constructor(
        readonly code: keyof typeof MESSAGES,
        readonly path: string,
    ) {
        super(MESSAGES[code]);
    }
}

const MESSAGES = {
    ENOENT: "No such file or directory",
    ENOTDIR: "Not a directory",
    EISDIR: "Is a directory",
    EEXIST: "File exists",
    ENOTEMPTY: "Directory not empty",
    EXDEV: "Invalid cross-device link",
    ENOSPC: "No space left on device",
    EBUSY: "Device or resource busy",
    EINVAL: "Invalid argument",
};

/** What a directory itself takes. */
export const DIR_SIZE = 4096;

const encoder = new TextEncoder();
const decoder = new TextDecoder();

export const textOf = (file: File) => decoder.decode(bytesOf(file, 0, Math.min(file.size, 1 << 20)));

/** The bytes of a file. One that has only a size answers with noise, always the same. */
export function bytesOf(file: File, offset: number, length: number): Uint8Array<ArrayBuffer> {
    const end = Math.min(file.size, offset + length);
    if (file.data) return new Uint8Array(file.data.slice(offset, end));
    return Uint8Array.from({ length: Math.max(0, end - offset) }, (_, i) => (Math.imul(offset + i + 1, 2654435761) >>> 24) & 0xff);
}

export const newDir = (mtime: number, owner = "root", mode = 0o755): Dir => ({ kind: "dir", mode, owner, mtime, entries: new Map() });

export function newFile(content: string | Uint8Array | number, mtime: number, owner = "root", mode = 0o644): File {
    if (typeof content === "number") return { kind: "file", size: content, mode, owner, mtime };
    const data = typeof content === "string" ? encoder.encode(content) : content;
    return { kind: "file", size: data.length, data, mode, owner, mtime };
}

/** An absolute path without "." and "..", seen from cwd. */
export function resolvePath(path: string, cwd = "/"): string {
    const parts: string[] = [];
    for (const part of (path.startsWith("/") ? path : `${cwd}/${path}`).split("/")) {
        if (part === "..") parts.pop();
        else if (part && part !== ".") parts.push(part);
    }
    return `/${parts.join("/")}`;
}

export const parentOf = (path: string) => path.slice(0, path.lastIndexOf("/")) || "/";
export const nameOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
export const joinPath = (dir: string, name: string) => (dir === "/" ? `/${name}` : `${dir}/${name}`);
/** Whether path is dir or below it. */
export const isWithin = (path: string, dir: string) => path === dir || dir === "/" || path.startsWith(`${dir}/`);

export const byName = ([a]: [string, Node], [b]: [string, Node]) => (a < b ? -1 : a > b ? 1 : 0);

/** Every node from path down, a directory before what is in it. */
export function* walk(node: Node, path: string): Generator<[path: string, node: Node]> {
    yield [path, node];
    if (node.kind === "dir") for (const [name, child] of [...node.entries].sort(byName)) yield* walk(child, joinPath(path, name));
}

export const sizeOf = (node: Node) => (node.kind === "dir" ? DIR_SIZE : node.size);
