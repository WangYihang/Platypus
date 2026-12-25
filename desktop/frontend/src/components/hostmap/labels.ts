// Which names stand on the map. A name is below or above its marker and must touch
// neither another marker nor another name.

/** A marker in sight, in pixels, with its name. */
export interface Labelled {
    x: number;
    y: number;
    /** Across the marker. */
    size: number;
    hosts: number;
    /** Of the name. */
    width: number;
    /** The name is there now. */
    shown: boolean;
}

/** Pixels from a marker to its name, and the name's height. */
export const LABEL_GAP = 4;
const LABEL_HEIGHT = 16;

/** Room around a name: more for one that comes than for one that is there,
 *  so that none blinks while the globe turns. */
const KEEP = 4;
const COME = 10;

interface Box {
    x: number;
    y: number;
    width: number;
    height: number;
}

const touch = (a: Box, b: Box, room: number) =>
    Math.abs(a.x - b.x) < (a.width + b.width) / 2 + room && Math.abs(a.y - b.y) < (a.height + b.height) / 2 + room;

const markerBox = ({ x, y, size }: Labelled): Box => ({ x, y, width: size, height: size });

/** A name goes above its marker, clear of the badge, if there is no room below. */
export type Side = "below" | "above";
export const labelTop = (size: number, side: Side) => (side === "below" ? size / 2 + LABEL_GAP : -size / 2 - LABEL_GAP - LABEL_HEIGHT - 6);

const labelBox = ({ x, y, size, width }: Labelled, side: Side): Box => ({ x, y: y + labelTop(size, side) + LABEL_HEIGHT / 2, width, height: LABEL_HEIGHT });

/** visibleLabels are the markers whose name has room, and where. Of two names
 *  in each other's way, the one with more hosts stays. */
export function visibleLabels<T extends Labelled>(markers: readonly T[]): Map<T, Side> {
    const visible = new Map<T, { box: Box; side: Side }>();
    for (const m of [...markers].sort((a, b) => b.hosts - a.hosts)) {
        const room = m.shown ? KEEP : COME;
        for (const side of ["below", "above"] as const) {
            const box = labelBox(m, side);
            const free =
                markers.every((o) => o === m || !touch(box, markerBox(o), room)) &&
                [...visible.values()].every((o) => !touch(box, o.box, room));
            if (!free) continue;
            visible.set(m, { box, side });
            break;
        }
    }
    return new Map([...visible].map(([m, { side }]) => [m, side]));
}
