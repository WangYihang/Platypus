// The files of every host are one tree from "/". On Windows the drives are its first
// folders, so "C:\Users" is "/C:/Users" within the demo and only there.

/** A path of the tree as the host says it. */
export const outside = (path: string): string => (/^\/[A-Z]:/.test(path) ? path.slice(1).replaceAll("/", "\\") : path);

/** A path that a page or a person wrote, as the tree has it. */
export function inside(path: string): string {
    if (!/^[A-Za-z]:/.test(path)) return path;
    return `/${path[0]!.toUpperCase()}${path.slice(1).replaceAll("\\", "/").replace(/\/+$/, "")}`;
}
