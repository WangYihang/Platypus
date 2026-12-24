import { type FocusEvent, type RefCallback, useCallback, useLayoutEffect, useRef } from "react";

import { replaceUsed } from "@/lib/returnFocus";

interface Place {
    list: string;
    /** The entry of the browser's history: another page has its own places. */
    page: unknown;
    control: HTMLElement;
    line: number;
    nth: number;
}

// Outside of the component: a list may be made anew with its rows.
let last: Place | null = null;

// The row itself is the first.
const controls = (line: Element | undefined) =>
    line ? [line as HTMLElement, ...line.querySelectorAll<HTMLElement>("button, a[href], input")] : [];
const page = () => (history.state as { key?: string } | null)?.key;

/**
 * useKeepRow keeps the keyboard in a list when the row it is on goes away,
 * as an alert does that is acknowledged: the same control of the row that
 * takes its place gets it, or that of the row that instead finds.
 */
export function useKeepRow(list: string, rows: readonly unknown[], body?: RefCallback<HTMLElement>, instead?: (lines: HTMLElement[]) => HTMLElement | undefined) {
    const lines = useRef<HTMLElement | null>(null);
    const find = useRef(instead);
    useLayoutEffect(() => {
        find.current = instead;
    });
    useLayoutEffect(() => {
        if (last?.list !== list || last.page !== page()) return;
        if (last.control.isConnected) return;
        const all = [...(lines.current?.children ?? [])] as HTMLElement[];
        const line = find.current?.(all) ?? all[Math.min(last.line, all.length - 1)];
        const control = controls(line)[last.nth];
        if (!line || !control) return;
        // A dialog that is still open gives the keyboard back to it.
        replaceUsed(last.control, control);
        last = { ...last, control, line: all.indexOf(line) };
        if (document.activeElement === document.body) control.focus({ preventScroll: true });
        // rows says when a row may have gone.
        // oxlint-disable-next-line react/exhaustive-effect-dependencies
    }, [list, rows]);
    return {
        ref: useCallback(
            (e: HTMLElement | null) => {
                lines.current = e;
                body?.(e);
            },
            [body],
        ),
        onFocus: ({ target }: FocusEvent) => {
            const line = [...(lines.current?.children ?? [])].findIndex((l) => l.contains(target));
            const nth = controls(lines.current?.children[line]).indexOf(target as HTMLElement);
            if (nth >= 0) last = { list, page: page(), control: target as HTMLElement, line, nth };
        },
    };
}
