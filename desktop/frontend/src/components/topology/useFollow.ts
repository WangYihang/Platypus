import { useState } from "react";

import { follow } from "./follow";
import type { HostTree } from "./hostTree";

const NONE: ReadonlyMap<string, string> = new Map();

/** tree with what follow knows from the ones before it. */
export function useFollow(tree: HostTree, was = NONE) {
    const next = (before?: ReturnType<typeof follow>) => ({ of: tree, was, ...follow(tree, before, was, Date.now()) });
    const [known, setKnown] = useState(next);
    if (known.of === tree && known.was === was) return known;
    const now = next(known);
    setKnown(now);
    return now;
}
