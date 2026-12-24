import { type FocusEvent, type KeyboardEvent, useState } from "react";

import { pressed, typing, useOffered } from "@/lib/shortcuts";

interface Props<T> {
    rows: readonly T[];
    rowID: (row: T) => string;
    /** Whether a row has something to open, to select or to press. */
    on: boolean;
    open?: (row: T) => void;
    select?: (row: T) => void;
    /** Has a row drawn, in a list that does not draw all of them. */
    draw?: (row: string) => void;
}

/** What a row needs from useRowKeys. The margin is the height of the header, which stays in view. */
export const rowKeyProps = (id: string, stop: boolean) => ({ "data-row": id, tabIndex: stop ? 0 : -1 });
export const KEY_ROW = "scroll-mt-10 focus-visible:-outline-offset-2";

/**
 * useRowKeys makes the rows of a table one stop for Tab, and moves between
 * them with the arrow keys. What is in a row stays a stop of its own. The
 * handlers are for the element whose children the rows are.
 */
export function useRowKeys<T>({ rows, rowID, on, open, select, draw }: Props<T>) {
    const [last, setLast] = useState<string>();
    const has = (id: string | undefined) => rows.some((r) => rowID(r) === id);
    const first = rows[0];
    useOffered(...(on ? (["list.move", "list.ends"] as const) : []), ...(open ? (["list.open"] as const) : []), ...(select ? (["list.select"] as const) : []));

    const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
        const line = lineOf(e);
        const at = rows.findIndex((r) => rowID(r) === line?.dataset.row);
        const row = rows[at];
        if (!on || row === undefined || e.defaultPrevented || typing(e.target)) return;
        const to = target(e, at, rows.length);
        if (to !== undefined) {
            const next = rows[to];
            if (next !== undefined) focusRow(e.currentTarget, rowID(next), draw);
        } else if (e.target !== line) return;
        else if (open && pressed(e, "list.open")) open(row);
        else if (select && pressed(e, "list.select")) select(row);
        else return;
        e.preventDefault();
    };
    return {
        /** The row that Tab reaches. */
        stop: has(last) ? last : first && rowID(first),
        onFocus: (e: FocusEvent<HTMLElement>) => {
            const id = lineOf(e)?.dataset.row;
            if (id !== undefined) setLast(id);
        },
        onKeyDown,
    };
}

/** The row an event is in. A menu of a row is elsewhere in the page. */
const lineOf = ({ target: inner, currentTarget }: { target: EventTarget; currentTarget: HTMLElement }) =>
    [...currentTarget.children].find((line): line is HTMLElement => line.contains(inner as Node));

/** Where a key leads from the row at a place. */
function target(e: KeyboardEvent, at: number, count: number): number | undefined {
    if (pressed(e, "list.move")) return at + (e.key === "ArrowDown" ? 1 : -1);
    if (pressed(e, "list.ends")) return e.key === "Home" ? 0 : count - 1;
    return undefined;
}

function focusRow(body: HTMLElement, id: string, draw?: (row: string) => void) {
    draw?.(id);
    const line = ([...body.children] as HTMLElement[]).find((l) => l.dataset.row === id);
    line?.focus({ preventScroll: true });
    const show = () => line?.scrollIntoView({ block: "nearest" });
    show();
    // The heights of rows drawn on the way there are known a frame later.
    if (draw) requestAnimationFrame(() => requestAnimationFrame(show));
}

/** For what holds a search field and its table: the arrow down leads from one to the other. */
export function searchToRows(e: KeyboardEvent<HTMLElement>) {
    const { target: field, currentTarget } = e;
    if (e.key !== "ArrowDown" || !pressed(e, "list.move") || !(field as Element).matches("input[type=search], [data-search-field]")) return;
    const row = currentTarget.querySelector<HTMLElement>("[data-row][tabindex='0']") ?? currentTarget.querySelector<HTMLElement>("[data-row]");
    if (!row) return;
    e.preventDefault();
    row.focus();
}
