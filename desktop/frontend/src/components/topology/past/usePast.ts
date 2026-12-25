import { useCallback, useEffect, useState } from "react";

import { filmOf } from "./film";
import type { Item } from "./items";
import { type Span, SPANS, shorter, type Window, windowAt } from "./spans";
import { usePlayer } from "./usePlayer";

interface Past {
    t: number;
    window: Window;
    /** What was now when one began to look back. */
    now: number;
}

/** What is shown, by what the person did. All of it is kept in here, the rest
 *  follows from it. */
export function usePast(still: boolean) {
    const [span, setSpan] = useState<Span>("day");
    const [past, setPast] = useState<Past>();
    const [listed, setListed] = useState(false);
    const [open, setOpen] = useState<string>();
    const [chosen, setChosen] = useState<string>();
    const onTime = useCallback((t: number) => setPast((p) => (p && p.t !== t ? { ...p, t } : p)), []);
    const player = usePlayer(still, onTime);
    return { span, setSpan, past, setPast, listed, setListed, open, setOpen, chosen, setChosen, player };
}
type Shown = ReturnType<typeof usePast>;

export interface Facts {
    /** What the bar shows now. */
    window: Window;
    /** The entries in it. */
    items: readonly Item[];
    /** When something last changed before the window. */
    last?: number;
    tooMany: boolean;
}

/** What the buttons and keys do. */
export function actionsOf({ span, setSpan, past, setPast, setListed, open, setOpen, chosen, setChosen, player }: Shown, { window, items, last, tooMany }: Facts) {
    const now = past?.now ?? window.to;
    const long = window.to - window.from;

    const toNow = () => {
        player.stop();
        setPast(undefined);
        setChosen(undefined);
        setListed(false);
    };
    const goTo = (t: number, host?: string) => {
        // The end of the bar is now, if it goes so far.
        if (t >= Math.min(now, window.to === now ? now - long / 200 : now)) return toNow();
        const inside = t >= window.from && t <= window.to;
        const next = tooMany ? shorter(span) : span;
        setSpan(next);
        setPast({ t, now, window: tooMany || !inside ? windowAt(t, next, now) : window });
        player.stop();
        setChosen(host);
        setListed(true);
    };
    const playFrom = (t: number) => {
        setPast({ t, now, window });
        setChosen(undefined);
        setListed(true);
        player.play(filmOf(items, t, window.to));
    };
    return {
        toNow,
        goTo,
        setSpan: (next: Span) => {
            player.stop();
            setSpan(next);
            setPast((p) => p && { ...p, window: windowAt(p.t, next, p.now) });
        },
        play: () => {
            if (player.playing) return player.stop();
            if (past && items.some((i) => i.to > past.t)) return playFrom(past.t);
            const first = items[0];
            // From a moment before it, so that one sees what there was.
            if (first) playFrom(Math.max(window.from, first.from - SPANS[span].small / 2));
        },
        step: (by: 1 | -1) => {
            const t = past?.t ?? now;
            const next = by === 1 ? items.find((i) => i.from > t) : items.findLast((i) => i.to < t);
            if (next) goTo(next.kind === "lost" ? next.from : next.to);
            else if (by === 1) goTo(window.to + 1);
            else goTo(last ?? window.from - SPANS[span].small);
        },
        openItem: (item: Item) => {
            setOpen(open === item.id ? undefined : item.id);
            goTo(item.kind === "lost" ? item.from : item.to);
        },
        choose: (host: string) => setChosen(host === chosen ? undefined : host),
    };
}

/** Escape leads back to now, unless it closed something else. */
export function useEscape(active: boolean, onEscape: () => void) {
    useEffect(() => {
        if (!active) return;
        const press = (e: KeyboardEvent) => e.key === "Escape" && !e.defaultPrevented && onEscape();
        addEventListener("keydown", press);
        return () => removeEventListener("keydown", press);
    });
}
