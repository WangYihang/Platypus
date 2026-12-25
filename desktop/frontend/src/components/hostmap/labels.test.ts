import { describe, expect, it } from "vitest";

import { type Labelled, visibleLabels } from "./labels";

const marker = (name: string, x: number, y: number, over: Partial<Labelled> = {}) => ({
    name,
    x,
    y,
    size: 20,
    hosts: 1,
    width: 80,
    shown: false,
    ...over,
});
const names = (...markers: ReturnType<typeof marker>[]) => [...visibleLabels(markers)].map(([m, side]) => `${m.name} ${side}`);

describe("visibleLabels", () => {
    it("puts a name above its marker if another marker is in its way below, and hides it if there is one above too", () => {
        const frankfurt = marker("Frankfurt", 0, 0, { hosts: 11 });
        const [below, above] = [marker("below", 40, 24), marker("above", -40, -28)];
        expect(names(frankfurt, marker("far", 40, 90))).toEqual(["Frankfurt below", "far below"]);
        expect(names(frankfurt, below)).toEqual(["Frankfurt above", "below below"]);
        expect(names(frankfurt, below, above)).toEqual(["below below", "above above"]);
    });

    it("keeps the name with more hosts of two in each other's way", () => {
        const few = marker("few", 0, 0);
        expect(names(few, marker("many", 60, 0, { hosts: 9 }))).toEqual(["many below", "few above"]);
        expect(names(few, marker("many", 60, 0, { hosts: 9 }), marker("more", -60, -30, { hosts: 8 }))).not.toContain("few above");
    });

    it("lets a name that is there stay closer than one that comes", () => {
        const many = marker("many", 0, 0, { hosts: 9 });
        expect(names(many, marker("few", 87, 0))).toEqual(["many below", "few above"]);
        expect(names(many, marker("few", 87, 0, { shown: true }))).toEqual(["many below", "few below"]);
    });
});
