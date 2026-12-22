import type { ElementDefinition } from "cytoscape";

// The room of one host with its name, in the graph's own units.
const CELL = 90;

export interface Position {
    x: number;
    y: number;
}

/**
 * ringPositions puts nodes in rings around the one with the id center:
 * those with the fewest links between them and it innermost, those without
 * a link outermost. It works through each link once, so it is there at once
 * for any number.
 */
export function ringPositions(elements: readonly ElementDefinition[], center: string) {
    const nodes = new Set<string>();
    const links = new Map<string, string[]>();
    const link = (from: string, to: string) => {
        const known = links.get(from);
        if (known) known.push(to);
        else links.set(from, [to]);
    };
    for (const { group, data } of elements) {
        if (group === "nodes") nodes.add(data.id!);
        else {
            link(data.source as string, data.target as string);
            link(data.target as string, data.source as string);
        }
    }
    // Nearest first: a set goes on to what is added to it while it is read.
    const nearest = new Set(nodes.has(center) ? [center] : []);
    for (const id of nearest) for (const next of links.get(id) ?? []) if (nodes.has(next)) nearest.add(next);

    const at = new Map<string, Position>();
    let ring = 0;
    let place = 0;
    for (const id of new Set([...nearest, ...nodes])) {
        const places = Math.max(1, Math.floor(2 * Math.PI * ring));
        const angle = (2 * Math.PI * place) / places;
        at.set(id, { x: ring * CELL * Math.cos(angle), y: ring * CELL * Math.sin(angle) });
        if (++place === places) {
            ring++;
            place = 0;
        }
    }
    return at;
}
