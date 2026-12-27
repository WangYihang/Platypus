import { useEffect, useMemo, useState } from "react";

import type { Arranged, Size } from "./arrange";
import { between, HOLD_MS, isAnother, type Parents, samePlaces, type Stage, stageOf } from "./stage";

/** So long, at most, a host waits for those behind it: the page hears every
 *  three seconds what changed. */
const WAIT_MS = 3500;

interface Way {
    from: Arranged;
    to: Arranged;
    before: Parents;
    after: Parents;
    stage: Stage;
    ms: number;
    /** It has waited long enough. */
    waited: boolean;
}
const isOver = ({ ms, stage }: Way) => ms >= stage.end;
const shownOn = (w: Way) => (isOver(w) ? w.to : between(w.from, w.to, w.stage, w.ms));

/** Behind whom the hosts are drawn just now. */
const drawnOn = ({ before, after, stage, ms }: Way): Parents =>
    new Map([...after].map(([id, parent]) => [id, ms < (stage.goes.get(id) ?? 0) ? (before.get(id) ?? parent) : parent]));

export interface Glide {
    at: Arranged;
    /** The picture that all of the view is to show. */
    view: Size;
    /** The hosts that go elsewhere, until all are there. */
    going: ReadonlySet<string>;
    /** Those of them that are still where they were, and behind whom that is. */
    held: Parents;
}
const NOBODY: ReadonlySet<string> = new Set();

interface How {
    /** Nothing glides. */
    still: boolean;
    /** Nothing waits either: the past has its own time. */
    plain: boolean;
    /** Whether a host that goes elsewhere is to wait: some more may follow it. */
    wait: (held: Parents) => boolean;
}

/** The picture to, reached from the one before in about two seconds at most: see stageOf. */
export function useGlide(to: Arranged, parents: Parents, { still, plain, wait }: How): Glide {
    const [way, setWay] = useState<Way>(() => ({ from: to, to, before: parents, after: parents, stage: stageOf(to, to, parents, parents, true), ms: Infinity, waited: false }));
    let now = way;
    if (way.to !== to) {
        now = next(way, to, parents, still, plain);
        setWay(now);
    }
    const moving = !isOver(now);
    const holds = now.ms < HOLD_MS && now.stage.goes.size > 0;
    const held = useMemo(() => new Map([...now.stage.goes].flatMap(([id, start]) => (now.ms < start ? [[id, now.before.get(id)!]] : []))), [now]);
    const waits = holds && !now.waited && wait(held);

    useEffect(() => {
        if (!waits) return;
        const timer = setTimeout(() => setWay((w) => ({ ...w, waited: true })), WAIT_MS);
        return () => clearTimeout(timer);
    }, [waits]);
    useEffect(() => {
        if (!moving || waits) return;
        const at = (ms: number) => setWay((w) => (w.to === to ? { ...w, ms } : w));
        if (holds) {
            const timer = setTimeout(() => at(still ? Infinity : HOLD_MS), HOLD_MS);
            return () => clearTimeout(timer);
        }
        let last: number | undefined;
        let frame = requestAnimationFrame(function draw(time) {
            const passed = time - (last ?? time);
            last = time;
            setWay((w) => (w.to === to ? { ...w, ms: w.ms + passed } : w));
            frame = requestAnimationFrame(draw);
        });
        return () => cancelAnimationFrame(frame);
    }, [to, moving, holds, waits, still]);

    const at = useMemo(() => shownOn(now), [now]);
    // Before the hosts go there has to be room for both pictures, until all are there.
    const view = useMemo((): Size => {
        if (!moving || now.stage.goes.size === 0) return to;
        return holds ? now.from : { width: Math.max(now.from.width, to.width), height: Math.max(now.from.height, to.height) };
    }, [moving, holds, now.from, now.stage, to]);
    return {
        at,
        view,
        going: useMemo(() => (moving ? new Set(now.stage.goes.keys()) : NOBODY), [moving, now.stage]),
        held,
    };
}

function next(way: Way, to: Arranged, after: Parents, still: boolean, plain: boolean): Way {
    // It is the same picture, read again.
    if (samePlaces(way.to, to) && way.after.size === after.size && [...after].every(([id, p]) => way.after.get(id) === p)) return { ...way, to, after };
    const [from, before] = [shownOn(way), drawnOn(way)];
    const stage = stageOf(from, to, before, after, plain);
    const nothing = samePlaces(from, to) || isAnother(from, to) || (still && stage.goes.size === 0);
    return { from, to, before, after, stage, ms: nothing ? Infinity : 0, waited: !isOver(way) && way.waited };
}
