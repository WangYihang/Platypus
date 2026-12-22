import land from "./land.json";
import { flat, radians } from "./projection";

// The land is a grid of dots, not an outline: it stays light to draw while
// the globe turns, and shows no borders. See THIRD_PARTY_NOTICES.md.

/** Dots of one parallel, with what a projector needs of them. */
export interface Row {
    lat: number;
    sin: number;
    cos: number;
    lon: Float32Array;
    x: Float32Array;
    y: number;
}

/** Degrees between dots, the finest one that of the mask. */
const STEPS = [2, 1.5, 1, 0.75, 0.5, 0.35, 0.25] as const;
/** Pixels between dots at least. */
const SPACING = 5.2;

/** stepFor is the finest grid whose dots do not touch at a scale. */
export function stepFor(scale: number): number {
    return STEPS.findLast((step) => radians(step) * scale >= SPACING) ?? STEPS[0];
}

const COLUMNS = 360 / land.step;

/** unpack turns the alternating runs of sea and land into a mask. */
export function unpack(runs: string): Uint8Array {
    const mask = new Uint8Array(COLUMNS * (180 / land.step));
    let at = 0;
    runs.split(" ").forEach((run, i) => {
        const n = parseInt(run, 36);
        if (i % 2 === 1) mask.fill(1, at, at + n);
        at += n;
    });
    return mask;
}

let mask: Uint8Array | undefined;
const grids = new Map<number, Row[]>();

/** landRows are the dots on land of a grid, the same distance apart
 *  whatever their latitude. */
export function landRows(step: number): Row[] {
    let rows = grids.get(step);
    if (!rows) {
        mask ??= unpack(land.runs);
        rows = buildRows(mask, step);
        grids.set(step, rows);
    }
    return rows;
}

function buildRows(onLand: Uint8Array, step: number): Row[] {
    const rows: Row[] = [];
    for (let lat = 90 - step / 2; lat > -90; lat -= step) {
        const cos = Math.cos(radians(lat));
        const count = Math.max(1, Math.round((360 * cos) / step));
        const line = Math.floor((90 - lat) / land.step) * COLUMNS;
        const lons: number[] = [];
        for (let i = 0; i < count; i++) {
            const turn = (i + 0.5) / count;
            if (onLand[line + Math.floor(turn * COLUMNS)]) lons.push(radians(turn * 360 - 180));
        }
        if (lons.length === 0) continue;
        const phi = radians(lat);
        rows.push({
            lat: phi,
            sin: Math.sin(phi),
            cos,
            lon: Float32Array.from(lons),
            x: Float32Array.from(lons, (lon) => flat(lon, phi)[0]),
            y: flat(0, phi)[1],
        });
    }
    return rows;
}
