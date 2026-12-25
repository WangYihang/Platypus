import { useEffect, useRef } from "react";

/** The row's own border and padding. */
const EDGE = 3;

// useShownTab scrolls the chosen tab of a row into view, which on a phone
// may be wider than the page. The row takes the ref.
export function useShownTab<E extends HTMLElement>(chosen: string | undefined) {
    const list = useRef<E>(null);
    useEffect(() => {
        const row = list.current;
        const tab = row?.querySelector("[data-front=true], [data-state=active], [aria-current=page]");
        if (!row || !tab) return;
        // Not scrollIntoView: it would scroll the page to the tabs too.
        const [r, t] = [row.getBoundingClientRect(), tab.getBoundingClientRect()];
        row.scrollLeft += Math.max(t.right + EDGE - r.right, 0) || Math.min(t.left - EDGE - r.left, 0);
        // chosen says when; the page says which tab that is.
        // oxlint-disable-next-line react/exhaustive-effect-dependencies
    }, [chosen]);
    return list;
}
