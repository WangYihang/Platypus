import { memo } from "react";
import { type Edge, type EdgeProps } from "@xyflow/react";

import { palette } from "@/layout/theme";

import type { Point } from "./arrange";
import type { HostState } from "./hostTree";
import type { Busy } from "./quality";

// Not an interface: the library wants data that any key may be read of.
type Look = {
    /** From end to end. */
    way: Point[];
    state: HostState;
    slow: boolean;
    busy: Busy;
    faint?: boolean;
    /** What it is, for the mouse. */
    title: string;
};
export type SharedEdge = Edge<{ ways: Point[][] }, "shared">;
export type HostEdge = Edge<Look, "host">;

/** How round the corners are. */
const CORNER = 8;
const WIDTH: Record<Busy, number> = { quiet: 2, some: 4, much: 7 };

const colorOf = ({ state, slow }: Look) =>
    state === "pending" || (state === "online" && slow) ? palette.warning : state === "online" ? palette.success : palette.textMuted;

/** The path through points, which are above or beside each other, with round
 *  corners. */
export function roundPath(points: readonly Point[]): string {
    const way = points.filter((p, i) => p.x !== points[i - 1]?.x || p.y !== points[i - 1]?.y);
    return way
        .map((p, i) => {
            const [from, to] = [way[i - 1], way[i + 1]];
            if (!from) return `M${p.x},${p.y}`;
            if (!to) return `L${p.x},${p.y}`;
            const a = towards(p, from);
            const b = towards(p, to);
            return `L${a.x},${a.y}Q${p.x},${p.y} ${b.x},${b.y}`;
        })
        .join("");
}

function towards(p: Point, q: Point): Point {
    const length = Math.hypot(q.x - p.x, q.y - p.y);
    const part = Math.min(CORNER, length / 2) / length;
    return { x: p.x + (q.x - p.x) * part, y: p.y + (q.y - p.y) * part };
}

/** What the lines to several hosts have in common, in grey. */
export const SharedLine = memo(function SharedLine({ data }: EdgeProps<SharedEdge>) {
    return <path d={data!.ways.map(roundPath).join("")} fill="none" stroke={palette.borderStrong} strokeWidth={1.5} pointerEvents="none" />;
});

/** The connection of one host: in the colour of its state, dashed if there
 *  is none, and the thicker the more goes over it. */
export const HostLine = memo(function HostLine({ data }: EdgeProps<HostEdge>) {
    const { way, state, busy, faint, title } = data!;
    const d = roundPath(way);
    return (
        <>
            <path
                d={d}
                fill="none"
                stroke={colorOf(data!)}
                strokeWidth={WIDTH[busy]}
                strokeDasharray={state === "online" ? undefined : "4 4"}
                opacity={faint ? 0.25 : undefined}
                pointerEvents="none"
            />
            <path d={d} fill="none" stroke="transparent" strokeWidth={20}>
                <title>{title}</title>
            </path>
        </>
    );
});
