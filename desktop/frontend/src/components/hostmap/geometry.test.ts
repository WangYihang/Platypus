import { describe, expect, it } from "vitest";

import type { HostPlace } from "@/lib/api";
import { nth } from "@/lib/list";

import { cluster, placed } from "./cluster";
import land from "./land.json";
import { landRows, unpack } from "./land";
import { fit, focus, minScale, pan, project, radians, visible, zoom } from "./projection";

const place = (city: string, lon: number, lat: number, hosts: number, online = hosts): HostPlace => ({
    id: city,
    country: "",
    country_code: "",
    city,
    precision: "city",
    lon,
    lat,
    hosts,
    online,
    alerts: 0,
});
// Round numbers around the real places.
const PLACES = placed([
    place("Shanghai", 121, 31, 9),
    place("Suzhou", 120.6, 31.3, 3, 2),
    place("Beijing", 116, 40, 2),
    place("San Jose", -122, 37, 1),
]);
const size = { width: 1000, height: 600 };
const weighted = PLACES.map((p) => ({ at: p.at, weight: p.hosts }));

describe("the views", () => {
    it("fits every place into the flat map", () => {
        const view = fit(weighted, size, false);
        for (const p of PLACES) {
            const { x, y } = project(view, p.at);
            expect(Math.abs(x)).toBeLessThanOrEqual(size.width / 2);
            expect(Math.abs(y)).toBeLessThanOrEqual(size.height / 2);
        }
    });

    it("comes close enough to tell apart two places that are near each other", () => {
        const near = placed([place("Hefei", 117.23, 31.82, 1), place("Wuhu", 118.43, 31.35, 2)]);
        const view = fit(near.map((p) => ({ at: p.at, weight: p.hosts })), size, false);
        expect(cluster(near, view.scale)).toHaveLength(2);
        // In a world of places a chosen one is moved away from its neighbours too.
        const from = fit(weighted, size, false);
        const all = PLACES.map((p) => p.at);
        expect(cluster(PLACES, from.scale)).toHaveLength(3);
        expect(cluster(PLACES, focus([nth(PLACES, 1).at], from, size, false, all).scale)).toHaveLength(4);
    });

    it("turns the globe to where most hosts are, with the far side out of sight", () => {
        const view = fit(weighted, size, true);
        const seen = PLACES.filter((p) => visible(view, project(view, p.at).front)).map((p) => p.city);
        expect(seen).toEqual(["Shanghai", "Suzhou", "Beijing"]);
        const front = project(view, nth(PLACES, 0).at);
        expect(Math.hypot(front.x, front.y)).toBeLessThan(5);
    });

    it("keeps the point under the pointer when zooming the flat map", () => {
        const view = { ...fit(weighted, size, false), lon: 0.5, lat: 0.3, scale: 500 };
        const at = [0.7, 0.4] as const;
        const { x, y } = project(view, at);
        const after = project(zoom(view, 1.5, x, y, size), at);
        expect(after.x).toBeCloseTo(x, 1);
        expect(after.y).toBeCloseTo(y, 1);
    });

    it("zooms no further out than the world, and pans no further than its edge", () => {
        const view = fit(weighted, size, false);
        const out = zoom(view, 0.001, 0, 0, size);
        expect(out.scale).toBe(minScale(size, false));
        const far = pan({ ...view, scale: 800 }, 1e6, 1e6, size);
        expect(project(far, [-Math.PI, 0]).x).toBeLessThanOrEqual(-size.width / 2 + 1);
    });

    it("brings a chosen place to the middle, no further out than before", () => {
        for (const globe of [false, true]) {
            const view = fit(weighted, size, globe);
            const to = focus([nth(PLACES, 3).at], view, size, globe);
            expect(Math.abs(project(to, nth(PLACES, 3).at).x)).toBeLessThan(1);
            expect(to.scale).toBeGreaterThanOrEqual(view.scale);
        }
    });
});

describe("cluster", () => {
    it("joins what is close together and parts it closer up", () => {
        const [first, ...others] = cluster(PLACES, 300);
        expect(first?.main.city).toBe("Shanghai");
        expect(first).toMatchObject({ hosts: 12, online: 11 });
        expect(others.map((c) => c.main.city)).toEqual(["Beijing", "San Jose"]);
        expect(cluster(PLACES, 10_000)).toHaveLength(4);
    });
});

describe("the land", () => {
    it("is a mask of a third of the world's grid", () => {
        const mask = unpack(land.runs);
        expect(mask).toHaveLength((360 / land.step) * (180 / land.step));
        // By area 29% of the earth is land.
        const dots = landRows(1).reduce((n, row) => n + row.lon.length, 0);
        expect(dots / (4 * Math.PI / radians(1) ** 2)).toBeCloseTo(0.29, 1);
    });
});
