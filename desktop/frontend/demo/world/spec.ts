import { type Node, joinPath, newDir, newFile } from "./files";
import { DAY, OPENED } from "./time";
import type { Tree } from "./tree";

/** Files as they are written down: a text, a size, or a directory. */
export type Spec = string | number | { [name: string]: Spec | With };

/** A spec with its age in days, owner or mode, which also hold for what is in it. */
class With {
    constructor(
        readonly spec: Spec | With,
        readonly set: { days?: number; owner?: string; mode?: number },
    ) {}
}
export const withMeta = (set: With["set"], spec: Spec | With) => new With(spec, set);

export function plant(tree: Tree, path: string, spec: Spec | With, meta: With["set"] = {}): void {
    if (spec instanceof With) return plant(tree, path, spec.spec, { ...meta, ...spec.set });
    const mtime = Math.floor(OPENED - (meta.days ?? 90) * DAY);
    if (typeof spec !== "object") {
        tree.put(path, newFile(typeof spec === "number" ? Math.round(spec) : spec, mtime, meta.owner, meta.mode));
        return;
    }
    const there: Node | undefined = tree.find(path);
    if (!there) tree.put(path, newDir(mtime, meta.owner, meta.mode));
    // The mode is for the thing itself: what is in a closed directory is as usual.
    for (const [name, child] of Object.entries(spec)) plant(tree, joinPath(path, name), child, { ...meta, mode: undefined });
}
