import { type Node, joinPath, newDir, newFile, parentOf } from "./files";
import { hashOf } from "./random";
import { DAY, HOUR, MINUTE, OPENED } from "./time";
import type { Tree } from "./tree";

/** Files as they are written down: a text, a size, or a directory. */
export type Spec = string | number | { [name: string]: Spec | With };

/** A spec with its age in days or its time, owner or mode, which also hold for what is in it. */
class With {
    constructor(
        readonly spec: Spec | With,
        readonly set: { days?: number; at?: number; owner?: string; mode?: number },
    ) {}
}
export const withMeta = (set: With["set"], spec: Spec | With) => new With(spec, set);

/** When a file was written that nothing is said about: as the system was installed, or with a later update. */
function written(tree: Tree, path: string): number {
    const [which, when] = [hashOf(path, tree.installed), hashOf(path, 2)];
    const installed = tree.installed + which * 26 * MINUTE;
    if (which > 0.4) return installed;
    // Updates come in the morning of a few days.
    const update = Math.floor(when * 6) / 6;
    const day = Math.floor((tree.installed + (OPENED - 9 * DAY - tree.installed) * update) / DAY) * DAY;
    return Math.max(installed, day + 6 * HOUR + when * 7 * MINUTE + update * 47 * MINUTE);
}

/** Days are never counted to the second: some hours earlier, or some minutes for today. */
const daysAgo = (path: string, days: number) => OPENED - days * DAY - hashOf(path, 3) * (days >= 1 ? 9 * HOUR : 40 * MINUTE);

/** Nothing is a round number of gigabytes. */
const uneven = (path: string, size: number) => Math.round(size < 1e5 ? size : size * (0.997 + 0.006 * hashOf(path, 4)));

export function plant(tree: Tree, path: string, spec: Spec | With, meta: With["set"] = {}): void {
    if (spec instanceof With) return plant(tree, path, spec.spec, { ...meta, ...spec.set });
    const mtime = Math.floor(meta.at ?? (meta.days === undefined ? written(tree, path) : daysAgo(path, meta.days)));
    const above = parentOf(path);
    if (path !== "/" && !tree.find(above)) plant(tree, above, {});
    if (typeof spec !== "object") {
        tree.put(path, newFile(typeof spec === "number" ? uneven(path, spec) : spec, mtime, meta.owner, meta.mode));
        return;
    }
    const there: Node | undefined = tree.find(path);
    if (!there) tree.put(path, newDir(mtime, meta.owner, meta.mode));
    // The mode is for the thing itself: what is in a closed directory is as usual.
    for (const [name, child] of Object.entries(spec)) plant(tree, joinPath(path, name), child, { ...meta, mode: undefined });
}
