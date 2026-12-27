import { memo } from "react";
import { type Edge, type EdgeProps } from "@xyflow/react";

import { palette } from "@/layout/theme";

import type { Point } from "./arrange";
import type { Broken } from "./broken";
import type { HostState } from "./hostTree";
import { labelAt } from "./label";
import { isQuick, latencyColor } from "./latency";
import { type Busy, FROM, rateText } from "./quality";

// Not an interface: the library wants data that any key may be read of.
type Look = {
    /** The host in front. */
    from: string;
    /** The part of this one alone. */
    way: Point[];
    /** All of it from the host in front. */
    whole: Point[];
    state: HostState;
    /** How long this line takes, if that is known. */
    ns?: number;
    busy: Busy;
    faint?: boolean;
    broken?: Broken;
    /** What it is, for the mouse. */
    title: string;
};
type Words = { from: string; way: Point[]; ns: number; busy: Busy; text: string; faint?: boolean };
export type SharedEdge = Edge<{ ways: Point[][] }, "shared">;
export type HostEdge = Edge<Look, "host">;
export type WordsEdge = Edge<Words, "words">;

/** The library's, of the whole picture. */
const GROUND = "var(--xy-background-color-default)";
/** How round the corners are. */
const CORNER = 8;
const WIDTH: Record<Busy, number> = { quiet: 1.5, some: 3, much: 4.5, most: 6 };
/** The widths with the rate that each begins at, for the legend. */
export const WIDTHS = [{ width: WIDTH.quiet, from: undefined }, ...(["some", "much", "most"] as const).map((busy) => ({ width: WIDTH[busy], from: rateText(FROM[busy]) }))];

const colorOf = ({ state, ns }: Look) => (state === "pending" ? palette.warning : state === "online" && ns !== undefined ? latencyColor(ns) : palette.textMuted);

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

/** The connection of one host: in the colour of its latency, if that is known,
 *  dashed if there is none, and the thicker the more goes over it. */
export const HostLine = memo(function HostLine({ data }: EdgeProps<HostEdge>) {
    const { from, way, state, busy, faint, title, broken, whole } = data!;
    const online = state === "online";
    // It has left this line, but is still drawn there.
    const left = broken && broken.at === undefined;
    return (
        <>
            {!left && <path
                // Another way begins in its own colour; only that of the same one changes slowly.
                key={from}
                // Those that are dim would add up where they lie on each other.
                d={roundPath(online && !faint ? whole : way)}
                className="line"
                fill="none"
                style={{ stroke: colorOf(data!), strokeWidth: WIDTH[busy], opacity: faint ? 0.25 : 1 }}
                strokeDasharray={online ? undefined : "4 4"}
                pointerEvents="none"
            />}
            {broken && <Break key={broken.at} way={broken.first ? whole : way} {...broken} />}
            <path d={roundPath(way)} fill="none" stroke="transparent" strokeWidth={20}>
                <title>{title}</title>
            </path>
        </>
    );
});

/** How long a line takes, on a ground of its own over all lines. */
export const LineWords = memo(function LineWords({ data }: EdgeProps<WordsEdge>) {
    const { from, way, ns, busy, text, faint } = data!;
    const { x, y, left, top, width, height } = labelAt(way, text, WIDTH[busy]);
    return (
        <g pointerEvents="none">
            <rect x={left} y={top} width={width} height={height} rx={3} fill={GROUND} />
            <text
                key={from}
                x={x}
                y={y + 4}
                textAnchor="middle"
                className="line text-xs tabular-nums"
                style={{ fill: isQuick(ns) ? palette.textSecondary : latencyColor(ns), opacity: faint ? 0.25 : 1 }}
            >
                {text}
            </text>
        </g>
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
                    <circle cx={x} cy={y} r={9} fill={GROUND} />
                    <path d={`M${x - 3},${y - 3}l6,6m0,-6l-6,6`} />
                </>
            )}
        </g>
    );
}
