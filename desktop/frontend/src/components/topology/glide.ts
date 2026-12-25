import { useEffect, useMemo, useState } from "react";

import type { Arranged, Line, Point } from "./arrange";

export const GLIDE_MS = 500;

const ease = (x: number) => (x < 0.5 ? 4 * x ** 3 : 1 - (2 - 2 * x) ** 3 / 2);
const mid = (a: Point, b: Point, x: number) => ({ x: a.x + (b.x - a.x) * x, y: a.y + (b.y - a.y) * x });

/** The points of from on the way to those of to. */
function midWay(from: readonly Point[], to: Point[], x: number): Point[] {
    const [a, b] = [from.at(-1), to.at(-1)];
    if (!a || !b) return to;
    // The shorter one waits at its end.
    return Array.from({ length: Math.max(from.length, to.length) }, (_, i) => mid(from[i] ?? a, to[i] ?? b, x));
}

/** The picture on the way from one to the other, 0 to 1. What is only in the
 *  second is there at once. */
export function between(from: Arranged, to: Arranged, x: number): Arranged {
    const cards = new Map(from.cards.map((c) => [c.id, c]));
    const lines = new Map(from.lines.map((l) => [l.to, l]));
    return {
        ...to,
        cards: to.cards.map((c) => ({ id: c.id, ...mid(cards.get(c.id) ?? c, c, x) })),
        lines: to.lines.map((l): Line => {
            const old = lines.get(l.to);
            return old ? { to: l.to, shared: midWay(old.shared, l.shared, x), own: midWay(old.own, l.own, x) } : l;
        }),
    };
}

const samePlaces = (a: Arranged, b: Arranged) => {
    const at = new Map(a.cards.map((c) => [c.id, c]));
    return b.cards.every((c) => {
        const old = at.get(c.id);
        return !old || (old.x === c.x && old.y === c.y);
    });
};

interface Way {
    from: Arranged;
    to: Arranged;
    x: number;
}
const shownOn = ({ from, to, x }: Way) => (x >= 1 ? to : between(from, to, ease(x)));

/** The picture to, reached from the one before in half a second. still: at
 *  once. */
export function useGlide(to: Arranged, still: boolean): Arranged {
    const [way, setWay] = useState<Way>({ from: to, to, x: 1 });
    if (way.to !== to) {
        const from = shownOn(way);
        setWay({ from, to, x: still || samePlaces(from, to) ? 1 : 0 });
    }
    const moving = way.x < 1;
    useEffect(() => {
        if (!moving) return;
        let start: number | undefined;
        let frame = requestAnimationFrame(function next(now) {
            start ??= now;
            const x = Math.min(1, (now - start) / GLIDE_MS);
            setWay((w) => (w.to === to ? { ...w, x } : w));
            if (x < 1) frame = requestAnimationFrame(next);
        });
        return () => cancelAnimationFrame(frame);
    }, [to, moving]);
    return useMemo(() => shownOn(way), [way]);
}
