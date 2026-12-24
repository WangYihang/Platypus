const FIELDS = "#main input[type=search], #main [data-search-field]";

/** The first search field of the page that can be seen. */
export const searchField = () =>
    [...document.querySelectorAll<HTMLInputElement>(FIELDS)].find((f) => !f.disabled && f.getClientRects().length > 0);

/** Returns false on a page without one. */
export function focusSearch(): boolean {
    const field = searchField();
    field?.focus();
    field?.select();
    return field !== undefined;
}
