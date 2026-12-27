import { useState } from "react";

import type { Size } from "./arrange";
import type { HostTree } from "./hostTree";
import { picture, pictureOfPast } from "./picture";
import type { Places } from "./places";

interface Of {
    tree: HostTree;
    places: Places;
    room: Size;
    usage: boolean;
    high: ReadonlySet<string>;
    first: ReadonlySet<string>;
    past: boolean;
}
const draw = (of: Of, last?: ReturnType<typeof picture>) => ({
    of,
    ...(of.past ? pictureOfPast(of.tree, of.room, of.places) : picture(of.tree, of.room, of.usage, of.high, { places: of.places, last: last?.arranged, first: of.first })),
});

/** The picture, which in the same room stays as near as it can to the last. */
export function usePicture(of: Of) {
    const [drawn, setDrawn] = useState(() => draw(of));
    const old = drawn.of;
    if (old.tree === of.tree && old.places === of.places && old.room === of.room && old.usage === of.usage && old.high === of.high && old.first === of.first) return drawn;
    const next = draw(of, old.room === of.room ? drawn : undefined);
    setDrawn(next);
    return next;
}
