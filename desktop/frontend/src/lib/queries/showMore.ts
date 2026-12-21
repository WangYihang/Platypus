import { useState } from "react";

/** How many rows a long client-side list shows at first, and adds per
 * "Show more". */
export const SHOW_MORE_STEP = 100;

/**
 * useShowMore caps how many of items a list renders: the first step,
 * then step more each time more() is called. A fleet of thousands of
 * hosts is fetched page by page but rendered a window at a time (#518).
 * The window resets when resetKey changes (a new filter).
 */
export function useShowMore<T>(items: readonly T[], resetKey: unknown = null, step = SHOW_MORE_STEP) {
    const [state, setState] = useState({ key: resetKey, shown: step });
    const shown = Object.is(state.key, resetKey) ? state.shown : step;
    return {
        visible: items.slice(0, shown),
        remaining: Math.max(0, items.length - shown),
        more: () => setState({ key: resetKey, shown: shown + step }),
    };
}
