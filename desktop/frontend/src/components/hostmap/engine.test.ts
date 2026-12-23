// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { MapEngine } from "./engine";

const FRONT = { lon: 0, lat: 0, scale: 100, globe: 1 };
let frames: FrameRequestCallback[];
/** frame runs what waits for the next frame, at a time. */
const frame = (now: number) => frames.splice(0).forEach((f) => f(now));

let engine: MapEngine;
const marker = (lon: number, element: HTMLElement) => ({
    at: [lon, 0] as const,
    element,
    label: document.createElement("span"),
    size: 20,
    hosts: 1,
});
const start = (still = false) => {
    engine = new MapEngine(document.createElement("canvas"), still, () => {});
    engine.resize({ width: 400, height: 300 });
    engine.show(FRONT);
    return engine;
};

beforeEach(() => {
    frames = [];
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
    vi.stubGlobal("requestAnimationFrame", (f: FrameRequestCallback) => frames.push(f));
    vi.stubGlobal("cancelAnimationFrame", () => void (frames = []));
});
afterEach(() => {
    engine.destroy();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
});

describe("MapEngine", () => {
    it("hides the markers on the far side of the globe", () => {
        start();
        const [near, far] = [document.createElement("div"), document.createElement("div")];
        engine.add(marker(0.2, near));
        engine.add(marker(Math.PI, far));
        expect([near.hidden, far.hidden]).toEqual([false, true]);
        engine.show({ ...FRONT, lon: Math.PI });
        expect([near.hidden, far.hidden]).toEqual([true, false]);
    });

    it("turns by itself until someone touches it", () => {
        start().turn();
        frame(1000);
        frame(2000);
        expect(engine.view.lon).toBeLessThan(0);
        engine.hold();
        const { lon } = engine.view;
        frame(3000);
        expect(engine.view.lon).toBe(lon);
        expect(frames).toHaveLength(0);
    });

    it("asks for no frame while the page is hidden", () => {
        start().turn();
        const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
        document.dispatchEvent(new Event("visibilitychange"));
        expect(frames).toHaveLength(0);
        hidden.mockReturnValue(false);
        document.dispatchEvent(new Event("visibilitychange"));
        expect(frames).toHaveLength(1);
    });

    it("flies to a view, and is still once there", () => {
        const to = { lon: 1, lat: 0.5, scale: 200, globe: 0 };
        start().flyTo(to);
        frame(1000);
        frame(1300);
        expect(engine.view.globe).toBeGreaterThan(0);
        expect(engine.view.globe).toBeLessThan(1);
        frame(5000);
        expect(engine.view).toEqual(to);
        expect(frames).toHaveLength(0);
    });

    it("neither turns nor flies for someone who wants less motion", () => {
        start(true).turn();
        expect(frames).toHaveLength(0);
        engine.flyTo({ ...FRONT, lon: 1, globe: 0 });
        expect(engine.view).toMatchObject({ lon: 1, globe: 0 });
        expect(frames).toHaveLength(0);
    });
});
