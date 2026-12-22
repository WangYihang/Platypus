import type { ElementDefinition } from "cytoscape";
import { expect, it } from "vitest";

import { ringPositions } from "./rings";

const node = (id: string): ElementDefinition => ({ group: "nodes", data: { id } });
const link = (source: string, target: string): ElementDefinition => ({ group: "edges", data: { source, target } });

it("puts the server in the middle, nearer hosts further in and each at a place of its own", () => {
    const hosts = Array.from({ length: 1000 }, (_, i) => i);
    const at = ringPositions(
        [
            node("offline"),
            ...hosts.map((n) => node(`${n}`)),
            node("server"),
            // Even hosts have a link to the server, odd ones are behind the one before.
            ...hosts.map((n) => link(n % 2 ? `${n - 1}` : "server", `${n}`)),
        ],
        "server",
    );
    const far = (id: string) => Math.round(Math.hypot(at.get(id)!.x, at.get(id)!.y));
    expect(at.size).toBe(1002);
    expect(at.get("server")).toEqual({ x: 0, y: 0 });
    expect(far("998")).toBeLessThanOrEqual(far("1"));
    expect(far("100")).toBeLessThan(far("101"));
    expect(far("offline")).toBeGreaterThanOrEqual(far("999"));
    const places = [...at.values()];
    for (const [i, a] of places.entries()) {
        for (const b of places.slice(i + 1)) expect(Math.hypot(a.x - b.x, a.y - b.y)).toBeGreaterThan(80);
    }
});
