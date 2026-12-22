import type { HostPlace } from "@/lib/api";

import { distance, type LonLat, radians } from "./projection";

/** A place with its position in radians. */
export interface PlacedHosts extends HostPlace {
    at: LonLat;
}

export const placed = (places: readonly HostPlace[]): PlacedHosts[] =>
    places.map((p) => ({ ...p, at: [radians(p.lon), radians(p.lat)] }));

/** Places too close together to tell apart, drawn as one marker. */
export interface Cluster {
    /** The place with the most hosts, where the marker is. */
    main: PlacedHosts;
    places: PlacedHosts[];
    hosts: number;
    online: number;
}

/** Pixels between two markers at least. */
const APART = 44;

/**
 * cluster joins the places that are within a marker's width of a bigger
 * one at a scale (pixels per radian). places have the most hosts first.
 */
export function cluster(places: readonly PlacedHosts[], scale: number): Cluster[] {
    const reach = APART / scale;
    const clusters: Cluster[] = [];
    for (const p of places) {
        const near = clusters.find((c) => Math.abs(c.main.at[1] - p.at[1]) < reach && distance(c.main.at, p.at) < reach);
        if (near) {
            near.places.push(p);
            near.hosts += p.hosts;
            near.online += p.online;
        } else {
            clusters.push({ main: p, places: [p], hosts: p.hosts, online: p.online });
        }
    }
    return clusters;
}

/** Clusters change at these steps of the scale, not with every pixel. */
export const clusterScale = (scale: number) => 2 ** (Math.floor(Math.log2(scale) * 2) / 2);

/** Pixels between two names, and between a name and other markers, at least. */
const NAMES_APART = 84;
const NAME_CLEAR = 60;

/** labels are the clusters whose name has room: the bigger ones first. */
export function labels(clusters: readonly Cluster[], scale: number): Set<Cluster> {
    const named: Cluster[] = [];
    for (const c of [...clusters].sort((a, b) => b.hosts - a.hosts)) {
        const far = (from: readonly Cluster[], pixels: number) =>
            from.every((o) => o === c || distance(o.main.at, c.main.at) * scale > pixels);
        if (far(clusters, NAME_CLEAR) && far(named, NAMES_APART)) named.push(c);
    }
    return new Set(named);
}
