import { memo } from "react";
import { type Edge, type EdgeProps } from "@xyflow/react";

import { palette } from "@/layout/theme";

import { CORNER, type Line, type Point } from "./arrange";
import type { HostState } from "./hostTree";

// Not an interface: the library wants data that any key may be read of.
type Look = {
    state: HostState;
    slow: boolean;
    /** What it is, for the mouse. */
    title: string;
};
export type TreeEdge = Edge<Look & { line: Line }, "tree">;
export type OtherEdge = Edge<Look & { from: Point; to: Point }, "other">;

const colorOf = ({ state, slow }: Look) =>
    state === "pending" || (state === "online" && slow) ? palette.warning : state === "online" ? palette.success : palette.textMuted;

/** The path through points, which are above or beside each other, with round
 *  corners. */
export function roundPath(points: readonly Point[]): string {
    const way = points.filter((p, i) => i === 0 || p.x !== points[i - 1].x || p.y !== points[i - 1].y);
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
    const part = Math.min(CORNER, length) / length;
    return { x: p.x + (q.x - p.x) * part, y: p.y + (q.y - p.y) * part };
}

/** How a host is connected: in grey as far as others share the line, then in
 *  the colour of its state, and dashed if there is no connection. */
export const TreeLine = memo(function TreeLine({ data }: EdgeProps<TreeEdge>) {
    const { line, title } = data!;
    const own = roundPath(line.own);
    return (
        <>
            <path d={roundPath(line.shared)} fill="none" stroke={palette.borderStrong} strokeWidth={1.5} pointerEvents="none" />
            <State d={own} look={data!} />
            <path d={own} fill="none" stroke="transparent" strokeWidth={20}>
                <title>{title}</title>
            </path>
        </>
    );
});

/** Another link between two hosts, behind the cards. */
export const OtherLine = memo(function OtherLine({ data }: EdgeProps<OtherEdge>) {
    const { from, to } = data!;
    const d = `M${from.x},${from.y}L${to.x},${to.y}`;
    return (
        <>
            <g opacity={0.5}>
                <State d={d} look={data!} />
            </g>
            <path d={d} fill="none" stroke="transparent" strokeWidth={12}>
                <title>{data!.title}</title>
            </path>
        </>
    );
});

const State = ({ d, look }: { d: string; look: Look }) => (
    <path
        d={d}
        fill="none"
        stroke={colorOf(look)}
        strokeWidth={2}
        strokeDasharray={look.state === "online" ? undefined : "4 4"}
        pointerEvents="none"
    />
);
