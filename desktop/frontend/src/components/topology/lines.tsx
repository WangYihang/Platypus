import { memo } from "react";
import { type Edge, type EdgeProps } from "@xyflow/react";

import { palette } from "@/layout/theme";

import type { Point } from "./arrange";
import type { Broken } from "./broken";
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
    broken?: Broken;
    /** All of it from the host in front, for one that is broken. */
    whole: Point[];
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
    const { way, state, busy, faint, title, broken, whole } = data!;
    // It has left this line, but is still drawn there.
    const left = broken && broken.at === undefined;
    const d = roundPath(way);
    return (
        <>
            {!left && <path
                d={d}
                fill="none"
                stroke={colorOf(data!)}
                strokeWidth={WIDTH[busy]}
                strokeDasharray={state === "online" ? undefined : "4 4"}
                opacity={faint ? 0.25 : undefined}
                pointerEvents="none"
            />}
            {broken && <Break key={broken.at} way={broken.first ? whole : way} {...broken} />}
            <path d={d} fill="none" stroke="transparent" strokeWidth={20}>
                <title>{title}</title>
            </path>
        </>
    );
});

/** The middle of the longest part. */
function middleOf(way: readonly Point[]): Point {
    const parts = way.slice(1).map((b, i) => ({ a: way[i]!, b, long: Math.hypot(b.x - way[i]!.x, b.y - way[i]!.y) }));
    const { a, b } = parts.reduce((x, y) => (y.long > x.long ? y : x));
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
}

/** A connection that has just failed, with a cross on the one that failed first. */
function Break({ way, first, at }: Broken & { way: Point[] }) {
    const { x, y } = middleOf(way);
    return (
        <g className={at === undefined ? undefined : "just-now"} fill="none" stroke={palette.danger} strokeWidth={2} pointerEvents="none">
            <path d={roundPath(way)} strokeDasharray="4 4" />
            {first && (
                <>
                    <circle cx={x} cy={y} r={9} fill={palette.main} />
                    <path d={`M${x - 3},${y - 3}l6,6m0,-6l-6,6`} />
                </>
            )}
        </g>
    );
}
