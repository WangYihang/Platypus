import { expect, it } from "vitest";

import { linkPositions } from "./linkLayout";
import { ringPositions } from "./rings";

it("brings hosts with a link between them together, the same way each time", () => {
    // Six groups of ten: the first of each has a link to the server, the others to it.
    const hosts = Array.from({ length: 60 }, (_, i) => i);
    const links = hosts.map((n) => ({ source: n % 10 ? `${n - (n % 10)}` : "server", target: `${n}` }));
    const ids = ["server", ...hosts.map(String)];
    const rings = ringPositions(
        [...ids.map((id) => ({ group: "nodes" as const, data: { id } })), ...links.map((data) => ({ group: "edges" as const, data }))],
        "server",
    );
    const graph = { nodes: ids.map((id) => ({ id, ...rings.get(id)! })), links, center: "server" };
    const at = linkPositions(graph);
    expect(at.size).toBe(61);
    expect(at.get("server")).toEqual({ x: 0, y: 0 });
    const far = (a: number, b: number) => Math.hypot(at.get(`${a}`)!.x - at.get(`${b}`)!.x, at.get(`${a}`)!.y - at.get(`${b}`)!.y);
    const mean = (d: number[]) => d.reduce((a, b) => a + b) / d.length;
    const pairs = hosts.flatMap((a) => hosts.filter((b) => b > a).map((b) => ({ same: Math.floor(a / 10) === Math.floor(b / 10), d: far(a, b) })));
    expect(mean(pairs.filter((p) => p.same).map((p) => p.d))).toBeLessThan(mean(pairs.filter((p) => !p.same).map((p) => p.d)) * 0.6);
    expect(linkPositions(graph)).toEqual(at);
});
