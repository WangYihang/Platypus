// MeshGraph — the cytoscape host component.
//
// Props are the minimum the graph needs to render: machines,
// mesh-node refs, links, and the derived per-edge rate map. The
// parent owns all state; this component only maps props → cytoscape
// elements + style.
//
// Layout is run once on mount and only re-run when the set of
// elements changes (id hash differs); stats ticks mutate element
// data in place and let the stylesheet recompute widths/colours.

import { useEffect, useMemo, useRef } from "react";
import cytoscape, { Core, ElementDefinition } from "cytoscape";
import fcose from "cytoscape-fcose";

import {
    TopologyMachine,
    TopologyMeshNodeRef,
    TopologyLink,
} from "../../lib/api";
import {
    topologyStylesheet,
    cpuBorderColor,
    edgeColorForRTT,
} from "./style";
import { ringPositions } from "./rings";
import ZoomButtons from "@/components/ZoomButtons";
import { palette } from "@/layout/theme";
import { cssValue } from "@/lib/cssValue";

const FIT_PADDING = 30;

// One-shot registration. Cytoscape throws if you register the same
// layout extension twice, so guard with a module-level flag.
let fcoseRegistered = false;
function ensureFcose() {
    if (fcoseRegistered) return;
    cytoscape.use(fcose);
    fcoseRegistered = true;
}

export interface MeshGraphProps {
    /** What the picture shows, for who cannot see it. */
    label: string;
    machines: TopologyMachine[];
    meshNodes: TopologyMeshNodeRef[];
    links: TopologyLink[];
    /** One dot for each host, in rings around the server: for more hosts
     *  than fcose can place in a second. Must stay as it is while mounted. */
    simple: boolean;
    onSelectMachine?: (hostID: string | null) => void;
    onSelectLink?: (edgeKey: string | null) => void;
}

const sessionColor = (active: boolean) => cssValue(active ? palette.success : palette.borderStrong);

// elementsFor builds the cytoscape element array from the snapshot.
// Machines become compound parents; sessions / mesh nodes become
// children or free-floating diamonds as appropriate.
function elementsFor({
    machines,
    meshNodes,
    links,
    simple,
}: Pick<MeshGraphProps, "machines" | "meshNodes" | "links" | "simple">): ElementDefinition[] {
    const out: ElementDefinition[] = [];

    const meshNodesByHost = new Map<string, TopologyMeshNodeRef>();
    for (const r of meshNodes) {
        if (r.host_id) meshNodesByHost.set(r.host_id, r);
    }

    // 1. Machine compound parents + their session / mesh children.
    for (const m of machines) {
        const cpu = m.sys_info?.cpu_percent;
        out.push({
            group: "nodes",
            data: {
                id: `machine:${m.host_id}`,
                type: "machine",
                label: m.hostname || m.host_id.slice(0, 8),
                hostId: m.host_id,
                borderColor: cpuBorderColor(cpu),
                simple,
                ...(simple && { bg: sessionColor(m.sessions.some((s) => s.active)) }),
            },
        });
        if (simple) continue;
        for (const s of m.sessions) {
            out.push({
                group: "nodes",
                data: {
                    id: `session:${s.id}`,
                    parent: `machine:${m.host_id}`,
                    type: "session",
                    label: s.user ?? "",
                    bg: sessionColor(s.active),
                    border: cssValue(palette.border),
                    sessionId: s.id,
                    active: s.active,
                },
            });
        }
        const mn = meshNodesByHost.get(m.host_id);
        if (mn) {
            out.push({
                group: "nodes",
                data: {
                    id: `mesh:${mn.node_id}`,
                    parent: `machine:${m.host_id}`,
                    type: "mesh",
                    label: mn.node_id.slice(0, 8),
                    nodeId: mn.node_id,
                },
            });
        }
    }

    // 2. Orphan mesh nodes (no project host_id) — typically the
    //    server's own node, or peers learnt via LSDB.
    for (const r of meshNodes) {
        if (r.host_id) continue;
        out.push({
            group: "nodes",
            data: {
                id: `mesh:${r.node_id}`,
                type: "mesh",
                label: r.kind === "self" ? "server" : r.node_id.slice(0, 8),
                nodeId: r.node_id,
            },
        });
    }

    // A link ends at the mesh node, which a simple graph leaves out.
    const hostOf = new Map(simple ? [...meshNodesByHost].map(([host, r]) => [r.node_id, host]) : []);
    const end = (id: string) => (hostOf.has(id) ? `machine:${hostOf.get(id)}` : `mesh:${id}`);

    // 3. Edges. Edge ID is the canonical pair key so in-place data
    //    updates are easy to route.
    for (const l of links) {
        const key = l.a < l.b ? `${l.a}|${l.b}` : `${l.b}|${l.a}`;
        out.push({
            group: "edges",
            data: {
                id: `edge:${key}`,
                source: end(l.a),
                target: end(l.b),
                up: l.up ? "up" : "down",
                color: l.up ? edgeColorForRTT(l.rtt_ns ? l.rtt_ns / 1e6 : undefined) : cssValue(palette.borderStrong),
            },
        });
    }

    return out;
}

// idHash is the content hash of element ids. Used to decide whether
// a layout re-run is necessary — new colours don't change this.
function idHash(els: ElementDefinition[]): string {
    // Explicit comparator: ids are strings but the element type
    // allows undefined, and Array.prototype.sort's default coerces to
    // string per element, which is a different (and slower) thing than
    // comparing strings.
    return els
        .map((e) => e.data.id)
        .filter((id): id is string => typeof id === "string")
        .sort((a, b) => a.localeCompare(b))
        .join(",");
}

export default function MeshGraph(props: MeshGraphProps) {
    const containerRef = useRef<HTMLDivElement | null>(null);
    const cyRef = useRef<Core | null>(null);
    const lastIdHashRef = useRef<string>("");

    const { machines, meshNodes, links, simple } = props;
    const elements = useMemo(
        () => elementsFor({ machines, meshNodes, links, simple }),
        [machines, meshNodes, links, simple],
    );
    const currentHash = useMemo(() => idHash(elements), [elements]);

    const place = (cy: Core) => {
        if (!simple) return runLayout(cy);
        const at = ringPositions(elements, `mesh:${meshNodes.find((n) => n.kind === "self")?.node_id}`);
        cy.batch(() => at.forEach((position, id) => cy.getElementById(id).position(position)));
        cy.fit(undefined, FIT_PADDING);
    };

    // Mount once.
    useEffect(() => {
        ensureFcose();
        if (!containerRef.current) return;
        const cy = cytoscape({
            container: containerRef.current,
            elements,
            // The layout below places them; the default is a grid first.
            layout: { name: "preset" },
            style: topologyStylesheet(),
            // wheelSensitivity is deliberately left at Cytoscape's
            // default — overriding it makes the library log a "custom
            // wheel sensitivity" warning on every mount, and our zoom
            // already feels fine out of the box.
            minZoom: 0.05,
            maxZoom: 2.5,
        });
        cyRef.current = cy;
        place(cy);
        lastIdHashRef.current = currentHash;
        // The box fills the page, which may still change around it.
        cy.on("resize", () => cy.fit(undefined, FIT_PADDING));

        cy.on("tap", 'node[type="machine"]', (evt) => {
            props.onSelectMachine?.(evt.target.data("hostId"));
        });
        cy.on("tap", "edge", (evt) => {
            props.onSelectLink?.(evt.target.data("id").replace(/^edge:/, ""));
        });
        cy.on("tap", (evt) => {
            if (evt.target === cy) {
                props.onSelectMachine?.(null);
                props.onSelectLink?.(null);
            }
        });

        return () => {
            cy.destroy();
            cyRef.current = null;
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    // Reconcile on prop changes.
    useEffect(() => {
        const cy = cyRef.current;
        if (!cy) return;
        cy.batch(() => {
            // Diff: add new elements, update data on existing, remove missing.
            const keep = new Set(elements.map((e) => e.data.id).filter(Boolean) as string[]);
            cy.elements().forEach((el) => {
                if (!keep.has(el.data("id"))) cy.remove(el);
            });
            for (const el of elements) {
                const id = el.data.id;
                if (!id) continue;
                const existing = cy.getElementById(id);
                if (existing.nonempty()) {
                    // Any write makes cytoscape style and draw it again.
                    const now = existing.data();
                    if (Object.entries(el.data).some(([k, v]) => now[k] !== v)) existing.data(el.data);
                } else {
                    cy.add(el);
                }
            }
        });
        if (currentHash !== lastIdHashRef.current) {
            place(cy);
            lastIdHashRef.current = currentHash;
        }
    }, [elements, currentHash]);

    const zoomBy = (factor: number) => {
        const cy = cyRef.current;
        cy?.zoom({ level: cy.zoom() * factor, renderedPosition: { x: cy.width() / 2, y: cy.height() / 2 } });
    };

    return (
        <>
            <div ref={containerRef} role="img" aria-label={props.label} className="size-full" />
            <ZoomButtons all="Show all" onZoom={zoomBy} onAll={() => cyRef.current?.fit(undefined, FIT_PADDING)} />
        </>
    );
}

function runLayout(cy: Core) {
    const layout = cy.layout({
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        name: "fcose" as any,
        animate: false,
        quality: "default",
        nodeRepulsion: 4000,
        idealEdgeLength: 80,
        nodeSeparation: 50,
        padding: FIT_PADDING,
        randomize: false,
        fit: true,
    } as cytoscape.LayoutOptions);
    layout.run();
}
