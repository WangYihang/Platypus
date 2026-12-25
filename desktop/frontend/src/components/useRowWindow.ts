import type { VirtualItem, Virtualizer, VirtualizerOptions } from "@tanstack/virtual-core";
import { useCallback, useEffect, useLayoutEffect, useMemo, useReducer, useRef, useState } from "react";
import { flushSync } from "react-dom";

import { nth } from "@/lib/list";

/** Up to this many lines a list is drawn whole. */
export const WHOLE_UP_TO = 200;
/** From more than this many on, the code to draw only a part is fetched:
 *  most lists never need it. */
const FETCH_FROM = 100;
/** Lines drawn above and below the ones in view. */
const OVERSCAN = 10;
/** Lines kept on both sides of the one last used, for Tab to go on from. */
const NEIGHBOURS = 3;

/** A line to draw, or the height of the ones left out before the next. */
export type WindowLine = { index: number } | { gap: number; before: number };

export interface RowWindow {
    /** For the element whose children the lines are. */
    body: (e: HTMLElement | null) => void;
    /** Only some lines are drawn: they then need data-index and measure. */
    on: boolean;
    lines: readonly WindowLine[];
    measure: (line: HTMLElement | null) => void;
    /** For the body: which line has the keyboard or was pressed last. */
    onUse: (e: { target: EventTarget }) => void;
    /** Draws a line now, wherever it is, as if it was used last. */
    draw: (key: string) => void;
}

/**
 * useRowWindow says which lines of a long list to draw: those in view of
 * whatever scrolls it, some around them, and the one last used, so that it
 * keeps the keyboard and an open menu. Lines may differ in height.
 *
 * What works on the page as it is drawn gets all of it first: printing,
 * the browser's search (Ctrl+F) and "select all" (Ctrl+A). After the last
 * two the list stays whole while listKey stays. It is also whole while the
 * code for the rest is not there.
 */
export function useRowWindow(keys: readonly string[], lineHeight: number, listKey: string): RowWindow {
    const [wholeFor, setWholeFor] = useState<string | null>(null);
    const [printing, setPrinting] = useState(false);
    const core = useVirtualCore(keys.length > FETCH_FROM);
    const long = !!core && keys.length > WHOLE_UP_TO;
    const on = long && !printing && wholeFor !== listKey;

    const bodyRef = useRef<HTMLElement | null>(null);
    const body = useCallback((e: HTMLElement | null) => {
        bodyRef.current = e;
    }, []);
    const used = useRef<string | undefined>(undefined);
    const [, redraw] = useReducer((n: number) => n + 1, 0);
    const [margin, setMargin] = useState(0);

    // The list was whole until now: its real heights keep what is in view
    // where it is. They are read before this render replaces it.
    // oxlint-disable-next-line react-hooks/exhaustive-deps, react/refs
    const known = useMemo(() => (on ? heights(bodyRef.current, keys) : []), [on]);

    const v = useVirtualizer(core, {
        count: keys.length,
        enabled: on,
        getScrollElement: () => scrollerOf(bodyRef.current),
        getItemKey: (i) => keys[i] ?? i,
        estimateSize: () => lineHeight,
        measureElement: heightOf,
        initialMeasurementsCache: known,
        scrollMargin: margin,
        overscan: OVERSCAN,
        rangeExtractor: ({ startIndex, endIndex, overscan, count }) => {
            const shown = between(startIndex - overscan, endIndex + overscan, count);
            const at = used.current === undefined ? -1 : keys.indexOf(used.current);
            if (at < 0) return shown;
            return [...new Set([...shown, ...between(at - NEIGHBOURS, at + NEIGHBOURS, count)])].sort((a, b) => a - b);
        },
    });

    // What is above the list may have changed with any render. It settles:
    // where the list starts does not depend on margin.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
    useLayoutEffect(() => {
        const list = bodyRef.current;
        const scroller = on ? scrollerOf(list) : null;
        if (!list || !scroller) return;
        const top = list.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop;
        if (Math.abs(top - margin) > 1) setMargin(top);
    });

    useEffect(() => {
        if (!long) return;
        const onKey = (e: KeyboardEvent) => {
            const key = e.key.toLowerCase();
            if (!(e.ctrlKey || e.metaKey) || e.altKey || e.defaultPrevented) return;
            const inField = (e.target as Element).closest?.("input, textarea, [contenteditable]");
            if (key === "f" || (key === "a" && !inField)) flushSync(() => setWholeFor(listKey));
        };
        const before = () => flushSync(() => setPrinting(true));
        const after = () => setPrinting(false);
        window.addEventListener("keydown", onKey);
        window.addEventListener("beforeprint", before);
        window.addEventListener("afterprint", after);
        return () => {
            window.removeEventListener("keydown", onKey);
            window.removeEventListener("beforeprint", before);
            window.removeEventListener("afterprint", after);
        };
    }, [long, listKey]);

    const onUse = ({ target }: { target: EventTarget }) => {
        const list = bodyRef.current;
        // A menu of a line is elsewhere in the page: the line stays the last.
        const line = list && [...list.children].find((c) => c.contains(target as Node));
        if (!line) return;
        const index = (line as HTMLElement).dataset.index;
        used.current = keys[index === undefined ? [...list.children].indexOf(line) : Number(index)];
    };

    return {
        body,
        on,
        lines:
            on && v
                ? withGaps(v.getVirtualItems(), margin, margin + v.getTotalSize())
                : keys.map((_, index) => ({ index })),
        measure: v?.measureElement ?? ignore,
        onUse,
        draw: (key) => {
            used.current = key;
            if (on) flushSync(redraw);
        },
    };
}

const ignore = () => {};

type Core = typeof import("@tanstack/virtual-core");
let loaded: Core | undefined;

function useVirtualCore(wanted: boolean): Core | undefined {
    const [core, setCore] = useState(loaded);
    useEffect(() => {
        if (!wanted || core) return;
        import("@tanstack/virtual-core").then(
            (c) => setCore((loaded = c)),
            // The list stays whole.
            () => undefined,
        );
    }, [wanted, core]);
    return core;
}

type Options = Omit<
    VirtualizerOptions<HTMLElement, HTMLElement>,
    "observeElementRect" | "observeElementOffset" | "scrollToFn" | "onChange"
>;

// framed draws while scrolling at once: the new lines have to be there with the
// frame. A line that is measured as it is drawn is in a commit already.
function framed(draw: () => void) {
    let measuring = false;
    return {
        onChange: (_: unknown, sync: boolean) => (sync && !measuring ? flushSync(draw) : draw()),
        measuring: (measure: (line: HTMLElement | null) => void) => (line: HTMLElement | null) => {
            measuring = true;
            measure(line);
            measuring = false;
        },
    };
}

// useVirtualizer is the one of @tanstack/react-virtual, for a core that
// comes later.
function useVirtualizer(core: Core | undefined, options: Options) {
    const [, draw] = useReducer((n: number) => n + 1, 0);
    const [frame] = useState(() => framed(draw));
    const all = core && {
        ...options,
        observeElementRect: core.observeElementRect,
        observeElementOffset: core.observeElementOffset,
        scrollToFn: core.elementScroll,
        onChange: frame.onChange,
    };
    const v = useMemo(() => {
        if (!core || !all) return undefined;
        const it: Virtualizer<HTMLElement, HTMLElement> = new core.Virtualizer(all);
        // Lines have no index once all are drawn; one may still be measured.
        it.indexFromElement = (line) => Number(line.dataset.index ?? -1);
        it.measureElement = frame.measuring(it.measureElement);
        return it;
        // The options of each render are set below.
        // oxlint-disable-next-line react-hooks/exhaustive-deps
    }, [core]);
    if (all) v?.setOptions(all);
    useLayoutEffect(() => v?._didMount(), [v]);
    useLayoutEffect(() => v?._willUpdate());
    return v;
}

const heightOf = (line: Element) => line.getBoundingClientRect().height;

const between = (from: number, to: number, count: number) => {
    const first = Math.max(from, 0);
    return Array.from({ length: Math.min(to, count - 1) - first + 1 }, (_, i) => first + i);
};

function withGaps(items: readonly VirtualItem[], from: number, to: number): WindowLine[] {
    const lines: WindowLine[] = [];
    let end = from;
    for (const { index, start, end: next } of items) {
        if (start - end > 0.5) lines.push({ gap: start - end, before: index });
        lines.push({ index });
        end = next;
    }
    if (to - end > 0.5) lines.push({ gap: to - end, before: Infinity });
    return lines;
}

function heights(list: HTMLElement | null, keys: readonly string[]): VirtualItem[] {
    let end = 0;
    return [...(list?.children ?? [])].slice(0, keys.length).map((line, index) => {
        const size = heightOf(line);
        const start = end;
        end += size;
        return { index, key: nth(keys, index), start, end, size, lane: 0 };
    });
}

/** What scrolls e: the nearest element around it that can. */
function scrollerOf(e: HTMLElement | null): HTMLElement | null {
    for (let at = e?.parentElement; at; at = at.parentElement) {
        if (/auto|scroll/.test(getComputedStyle(at).overflowY)) return at;
    }
    return e && document.documentElement;
}
