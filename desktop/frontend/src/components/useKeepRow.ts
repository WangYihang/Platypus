import { type FocusEvent, type RefCallback, useCallback, useLayoutEffect, useRef } from "react";

interface Place {
    list: string;
    /** The entry of the browser's history: another page has its own places. */
    page: unknown;
    control: Element;
    line: number;
    nth: number;
}

// Outside of the component: a list may be made anew with its rows.
let last: Place | null = null;

const controls = (line: Element | undefined) => [...(line?.querySelectorAll<HTMLElement>("button, a[href], input") ?? [])];
const page = () => (history.state as { key?: string } | null)?.key;

/**
 * useKeepRow keeps the keyboard in a list when the row it is on goes away,
 * as an alert does that is acknowledged: the same control of the row that
 * takes its place gets it.
 */
export function useKeepRow(list: string, rows: readonly unknown[], body: RefCallback<HTMLElement>) {
    const lines = useRef<HTMLElement | null>(null);
    useLayoutEffect(() => {
        if (last?.list !== list || last.page !== page()) return;
        if (last.control.isConnected || document.activeElement !== document.body) return;
        const all = lines.current?.children;
        if (all) controls(all[Math.min(last.line, all.length - 1)])[last.nth]?.focus({ preventScroll: true });
        // rows says when a row may have gone.
        // oxlint-disable-next-line react/exhaustive-effect-dependencies
    }, [list, rows]);
    return {
        ref: useCallback(
            (e: HTMLElement | null) => {
                lines.current = e;
                body(e);
            },
            [body],
        ),
        onFocus: ({ target }: FocusEvent) => {
            const line = [...(lines.current?.children ?? [])].findIndex((l) => l.contains(target));
            const nth = controls(lines.current?.children[line]).indexOf(target as HTMLElement);
            if (nth >= 0) last = { list, page: page(), control: target, line, nth };
        },
    };
}
