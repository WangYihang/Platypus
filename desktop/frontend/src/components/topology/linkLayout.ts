import cytoscape from "cytoscape";
import fcose from "cytoscape-fcose";

import type { Position } from "./rings";

cytoscape.use(fcose);

/** How large a host is drawn, and how far apart two of them should be. */
const DOT = 26;
const APART = 45;

/** The graph as it is now, as the worker gets it. */
export interface Placed {
    nodes: ({ id: string } & Position)[];
    links: { source: string; target: string }[];
    /** The id of the server, which stays where it is. */
    center: string;
}

/**
 * linkPositions moves the nodes so that those with links between them are
 * close. It starts from where they are, so the same graph always gets the
 * same picture. A thousand take a second or more: call it in a worker.
 */
export function linkPositions({ nodes, links, center }: Placed): Map<string, Position> {
    const cy = cytoscape({
        headless: true,
        styleEnabled: true,
        style: [{ selector: "node", style: { width: DOT, height: DOT } }],
        elements: [
            ...nodes.map(({ id, x, y }) => ({ group: "nodes" as const, data: { id }, position: { x, y } })),
            ...links.map((data) => ({ group: "edges" as const, data })),
        ],
        layout: { name: "preset" },
    });
    cy.layout({
        name: "fcose",
        animate: false,
        nodeRepulsion: 4000,
        idealEdgeLength: 80,
        nodeSeparation: 50,
        randomize: false,
        fit: false,
    } as cytoscape.LayoutOptions).run();
    const at = cy.nodes().map((n) => ({ id: n.id(), ...n.position() }));
    cy.destroy();
    // fcose pushes many hosts around one server too close together.
    const wider = Math.max(1, APART / nearest(at));
    const from = at.find((n) => n.id === center) ?? at[0];
    const to = nodes.find((n) => n.id === from?.id);
    return new Map(
        at.map(({ id, x, y }) => [id, { x: to!.x + (x - from.x) * wider, y: to!.y + (y - from.y) * wider }]),
    );
}

/** How far a node is from its nearest one, in the middle of all. */
function nearest(at: Position[]): number {
    const all = at.map((a) => Math.min(...at.map((b) => (a === b ? Infinity : Math.hypot(a.x - b.x, a.y - b.y)))));
    return all.sort((a, b) => a - b)[Math.floor(all.length / 2)] || APART;
}
