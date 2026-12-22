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
const names = (...markers: ReturnType<typeof marker>[]) => [...visibleLabels(markers)].map((m) => m.name);

describe("visibleLabels", () => {
    it("hides a name that would touch another marker, whatever their hosts", () => {
        const frankfurt = marker("Frankfurt am Main", 0, 0, { hosts: 11 });
        expect(names(frankfurt, marker("Nizhniy Novgorod", 40, 24))).toEqual(["Nizhniy Novgorod"]);
        expect(names(frankfurt, marker("Nizhniy Novgorod", 40, 90))).toEqual(["Frankfurt am Main", "Nizhniy Novgorod"]);
    });

    it("keeps the name with more hosts of two in each other's way", () => {
        expect(names(marker("few", 0, 0), marker("many", 60, 0, { hosts: 9 }))).toEqual(["many"]);
    });

    it("lets a name that is there stay closer than one that comes", () => {
        const many = marker("many", 0, 0, { hosts: 9 });
        expect(names(many, marker("few", 87, 0))).toEqual(["many"]);
        expect(names(many, marker("few", 87, 0, { shown: true }))).toEqual(["many", "few"]);
    });
});
