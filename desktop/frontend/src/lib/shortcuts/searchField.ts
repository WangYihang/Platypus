import { FRONT_ATTRIBUTE } from "../front";

const FIELDS = "#main input[type=search], #main [data-search-field]";

/** The first search field of the page that can be seen, of two hosts side by side that of the front one. */
export const searchField = () => {
    const seen = [...document.querySelectorAll<HTMLInputElement>(FIELDS)].filter((f) => !f.disabled && f.getClientRects().length > 0);
    return seen.find((f) => f.closest(`[${FRONT_ATTRIBUTE}=true]`)) ?? seen[0];
};

/** Returns false on a page without one. */
export function focusSearch(): boolean {
    const field = searchField();
    field?.focus();
    field?.select();
    return field !== undefined;
}
