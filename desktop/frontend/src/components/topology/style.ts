// Topology stylesheet — consumed by MeshGraph.tsx. Kept in its own
// file to make it easy to iterate on edge/node visual treatment
// without touching the imperative cytoscape wiring.

import { font, palette } from "@/layout/theme";
import { cssValue } from "@/lib/cssValue";

// topologyStylesheet returns a cytoscape stylesheet in the design
// tokens; cytoscape draws on a canvas, so it needs their values
// (cssValue). Selectors target the element types we
// emit: compound "machine" parents, session + mesh nodes, and edges.
//
// Cytoscape's published typings are stricter than the runtime — it
// happily accepts numeric `border-width: 1.5`, `padding: 12`, etc. —
// so we return an untyped array and let the cytoscape call-site
// widen the argument. Keeps this file uncluttered by per-value
// string coercions.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export function topologyStylesheet(fontLoaded = false): any[] {
    const text = {
        // Cytoscape keeps the size and picture of a label for as long as
        // its style is the same, so with the font there it has to differ.
        "font-family": cssValue(font.sans) + (fontLoaded ? ", sans-serif" : ""),
        "font-size": cssValue(font.size.xs),
    };
    return [
        // Compound machine node (parent wrapping session + mesh children).
        {
            selector: 'node[type="machine"]',
            style: {
                "background-color": cssValue(palette.surface),
                "background-opacity": 0.85,
                "border-color": "data(borderColor)",
                "border-width": 1.5,
                "shape": "round-rectangle",
                "padding": 12,
                "label": "data(label)", // i18n-ignore: a Cytoscape mapping
                "color": cssValue(palette.textPrimary),
                ...text,
                "font-weight": 600,
                "text-valign": "top",
                "text-halign": "center",
                "text-margin-y": -6,
                "compound-sizing-wrt-labels": "include",
            },
        },
        // The same as a single dot, in a simple graph.
        {
            selector: "node[?simple]",
            style: {
                "background-color": "data(bg)",
                "background-opacity": 1,
                "shape": "ellipse",
                "padding": 0,
                "width": 26,
                "height": 26,
                "font-weight": 400,
                // Drawn only where it can be read.
                "min-zoomed-font-size": 8,
            },
        },
        // Session child.
        {
            selector: 'node[type="session"]',
            style: {
                "background-color": "data(bg)",
                "border-color": "data(border)",
                "border-width": 1,
                "shape": "ellipse",
                "width": 18,
                "height": 18,
                "label": "data(label)", // i18n-ignore: a Cytoscape mapping
                "color": cssValue(palette.textMuted),
                ...text,
                "text-valign": "bottom",
                "text-margin-y": 2,
            },
        },
        // Mesh node (used when rendering mesh NodeIDs that don't
        // belong to a project machine — e.g. the server in mesh
        // mode). Kept visually distinct from machine compounds.
        {
            selector: 'node[type="mesh"]',
            style: {
                "background-color": cssValue(palette.surfaceHover),
                "border-color": cssValue(palette.info),
                "border-width": 2,
                "shape": "diamond",
                "width": 26,
                "height": 26,
                "label": "data(label)", // i18n-ignore: a Cytoscape mapping
                "color": cssValue(palette.textPrimary),
                ...text,
                "font-family": cssValue(font.mono),
                "text-valign": "bottom",
                "text-margin-y": 3,
            },
        },
        // Generic edge.
        {
            selector: "edge",
            style: {
                "width": 1,
                "line-color": "data(color)",
                "opacity": 0.85,
                // Two nodes have one link at most, so none must make room.
                "curve-style": "haystack",
                "target-arrow-shape": "none",
            },
        },
        {
            selector: 'edge[up="down"]',
            style: {
                "line-style": "dashed",
                "opacity": 0.5,
            },
        },
        // Selection affordance.
        {
            selector: ":selected",
            style: {
                "border-color": cssValue(palette.info),
                "border-width": 3,
                "overlay-color": cssValue(palette.info),
                "overlay-opacity": 0.1,
            },
        },
    ];
}

// Map CPU% to a tint used as the machine node border colour.
//   < 30%  → green
//   30-70 → amber
//   > 70%  → red
export function cpuBorderColor(cpu: number | undefined): string {
    if (cpu === undefined) return cssValue(palette.borderStrong);
    if (cpu < 30) return cssValue(palette.success);
    if (cpu < 70) return cssValue(palette.warning);
    return cssValue(palette.danger);
}

// Edge color bucketed by RTT (higher = warmer).
export function edgeColorForRTT(rttMs: number | undefined): string {
    if (rttMs === undefined || rttMs <= 0) return cssValue(palette.textMuted); // unknown
    if (rttMs < 20) return cssValue(palette.success);
    if (rttMs < 80) return cssValue(palette.warning);
    return cssValue(palette.danger);
}
