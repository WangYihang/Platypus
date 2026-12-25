import { geoEqualEarthRaw } from "d3-geo";

// The flat map and the globe are one picture of the same points: globe is
// 0 for the Equal Earth projection, 1 for a globe seen from far away, and
// in between while one turns into the other. Angles are in radians.

export interface View {
    /** The point in the middle. */
    lon: number;
    lat: number;
    /** Pixels per radian in the middle; of the globe, its radius. */
    scale: number;
    globe: number;
}

export interface Size {
    width: number;
    height: number;
}

export interface Projected {
    x: number;
    y: number;
    /** How far the point faces the viewer: 1 in the middle of the globe,
     *  0 at its edge, less on the far side. */
    front: number;
}

export type LonLat = readonly [lon: number, lat: number];

export const radians = (degrees: number) => (degrees * Math.PI) / 180;
export const degrees = (rad: number) => (rad * 180) / Math.PI;
export const clamp = (v: number, min: number, max: number) => Math.min(Math.max(v, min), max);
export const mix = (a: number, b: number, t: number) => a + (b - a) * t;

/** The flat map at scale 1, with y down. */
export function flat(lon: number, lat: number): [x: number, y: number] {
    const [x, y] = geoEqualEarthRaw(lon, lat);
    return [x, -y];
}

export function unflat(x: number, y: number): LonLat {
    const [lon, lat] = geoEqualEarthRaw.invert!(x, -y);
    return [lon, lat];
}

/** Half the width and height of the whole flat map at scale 1. */
export const FLAT_WORLD = { x: flat(Math.PI, 0)[0], y: -flat(0, Math.PI / 2)[1] };

/**
 * projector places points of a view, relative to its middle. x and y are
 * the point on the flat map, which the caller may have at hand.
 */
export function projector(view: View) {
    const { lon: lon0, scale, globe } = view;
    const [sin0, cos0] = [Math.sin(view.lat), Math.cos(view.lat)];
    const [x0, y0] = flat(view.lon, view.lat);
    return (lon: number, sinLat: number, cosLat: number, x: number, y: number, out: Projected) => {
        const cosLon = Math.cos(lon - lon0);
        out.front = sin0 * sinLat + cos0 * cosLat * cosLon;
        out.x = scale * mix(x - x0, cosLat * Math.sin(lon - lon0), globe);
        out.y = scale * mix(y - y0, -(cos0 * sinLat - sin0 * cosLat * cosLon), globe);
        return out;
    };
}

export function project(view: View, [lon, lat]: LonLat): Projected {
    return projector(view)(lon, Math.sin(lat), Math.cos(lat), ...flat(lon, lat), { x: 0, y: 0, front: 0 });
}

/** visible is false for a point on the far side of the globe. */
export const visible = (view: View, front: number) => front > mix(-1.01, 0.05, view.globe);

/** The angle between two points. */
export function distance([lonA, latA]: LonLat, [lonB, latB]: LonLat): number {
    const h = Math.sin((latB - latA) / 2) ** 2 + Math.cos(latA) * Math.cos(latB) * Math.sin((lonB - lonA) / 2) ** 2;
    return 2 * Math.asin(Math.min(1, Math.sqrt(h)));
}

export const MAX_SCALE = 6000;
const GLOBE_FIT = 0.43; // of the smaller side
const PADDING = 48;

export const globeScale = (size: Size) => GLOBE_FIT * Math.min(size.width, size.height);

/** The scale at which the whole world is seen, the furthest out one goes. */
export const minScale = (size: Size, globe: boolean) =>
    globe ? globeScale(size) : Math.min(size.width / (2 * FLAT_WORLD.x), size.height / (2 * FLAT_WORLD.y));

/** At most how close fit goes, so that a place is seen in its region. */
const FIT_SCALE = 900;
/** It goes closer until the two nearest places are so many pixels apart. */
const FIT_APART = 90;

function apartAt(places: readonly { at: LonLat }[]): number {
    const near = places.slice(0, CANDIDATES);
    const least = Math.min(...near.flatMap((p, i) => near.slice(i + 1).map((q) => distance(p.at, q.at))));
    return Number.isFinite(least) && least > 0 ? Math.min(FIT_APART / least, MAX_SCALE) : 0;
}

/**
 * fit is the view that shows the places: on the flat map all of them, on
 * the globe the side with the most hosts.
 */
export function fit(places: readonly { at: LonLat; weight: number }[], size: Size, globe: boolean): View {
    const world = minScale(size, globe);
    if (globe) {
        const [lon, lat] = busiest(places);
        return { lon, lat: clamp(lat, -1, 1), scale: world, globe: 1 };
    }
    if (places.length === 0) return { lon: 0, lat: 0.2, scale: world, globe: 0 };
    const points = places.map((p) => flat(...p.at));
    const [xs, ys] = [points.map((p) => p[0]), points.map((p) => p[1])];
    const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
    const scale = Math.min(
        (size.width - 2 * PADDING) / Math.max(x1 - x0, 1e-6),
        (size.height - 2 * PADDING) / Math.max(y1 - y0, 1e-6),
        Math.max(FIT_SCALE, apartAt(places)),
    );
    return keepInside({ ...at(unflat((x0 + x1) / 2, (y0 + y1) / 2)), scale: Math.max(scale, world), globe: 0 }, size);
}

const at = ([lon, lat]: LonLat) => ({ lon, lat });

/** Places whose surroundings busiest looks at; the first have the most hosts. */
const CANDIDATES = 40;

function busiest(places: readonly { at: LonLat; weight: number }[]): LonLat {
    let [best, most]: [LonLat, number] = [[radians(105), radians(30)], 0];
    for (const p of places.slice(0, CANDIDATES)) {
        const near = places.reduce((n, q) => n + q.weight * Math.max(0, Math.cos(distance(p.at, q.at))), 0);
        if (near > most) [best, most] = [p.at, near];
    }
    return best;
}

/** keepInside moves the middle so that the flat map fills what it can. */
export function keepInside(view: View, size: Size): View {
    if (view.globe > 0) return { ...view, lat: clamp(view.lat, -1.4, 1.4), lon: wrap(view.lon) };
    const [x, y] = flat(view.lon, view.lat);
    const room = (world: number, side: number) => Math.max(0, world - side / 2 / view.scale);
    const [roomX, roomY] = [room(FLAT_WORLD.x, size.width), room(FLAT_WORLD.y, size.height)];
    return { ...view, ...at(unflat(clamp(x, -roomX, roomX), clamp(y, -roomY, roomY))) };
}

const wrap = (lon: number) => lon - 2 * Math.PI * Math.round(lon / (2 * Math.PI));

/** pan moves the picture by pixels. */
export function pan(view: View, dx: number, dy: number, size: Size): View {
    if (view.globe > 0) {
        return keepInside(
            { ...view, lon: view.lon - dx / view.scale / Math.max(0.3, Math.cos(view.lat)), lat: view.lat + dy / view.scale },
            size,
        );
    }
    const [x, y] = flat(view.lon, view.lat);
    return keepInside({ ...view, ...at(unflatClamped(x - dx / view.scale, y - dy / view.scale)) }, size);
}

const unflatClamped = (x: number, y: number) =>
    unflat(clamp(x, -FLAT_WORLD.x, FLAT_WORLD.x), clamp(y, -FLAT_WORLD.y, FLAT_WORLD.y));

/** zoom scales the picture; on the flat map (x, y) from the middle stays put. */
export function zoom(view: View, factor: number, x: number, y: number, size: Size): View {
    const scale = clamp(view.scale * factor, minScale(size, view.globe > 0), MAX_SCALE);
    if (view.globe > 0) return { ...view, scale };
    const k = scale / view.scale;
    return pan({ ...view, scale }, x * (1 - k), y * (1 - k), size);
}

/** How close a single place is shown at least. */
const PLACE_SCALE = 600;

/** focus is the view that brings places into sight, no further out than now. On
 *  the flat map a single one is seen apart from the others. */
export function focus(points: readonly LonLat[], view: View, size: Size, globe: boolean, others: readonly LonLat[] = []): View {
    if (points.length > 1 && !globe) {
        const all = fit(points.map((at) => ({ at, weight: 1 })), size, false);
        return { ...all, scale: Math.max(all.scale, view.scale) };
    }
    const [first] = points;
    if (!first) return view;
    const [lon, lat] = first;
    const widest = Math.max(...points.map((p) => distance(first, p)));
    const apart = widest > 0 ? (Math.min(size.width, size.height) / 2 - PADDING) / widest : 0;
    const nearest = Math.min(...others.map((o) => distance(first, o)).filter((d) => d > 0));
    const alone = Number.isFinite(nearest) ? Math.max(PLACE_SCALE, FIT_APART / nearest) : PLACE_SCALE;
    const wanted = Math.max(view.scale, globe ? apart : alone, minScale(size, globe));
    return keepInside({ lon, lat, scale: Math.min(wanted, MAX_SCALE), globe: Number(globe) }, size);
}
