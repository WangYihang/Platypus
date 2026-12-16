import type { FileEntryDTO } from "../../../platform/App.web";
import { humanize } from "../../../lib/format";
import { isHiddenEntry } from "./fileIcons";
import type { DirectoryPaging } from "./useDirectory";

interface StatusInput {
    // shown is how many entries the listing renders.
    shown: number;
    paging: DirectoryPaging;
    // pageEntries is the page as the agent returned it.
    pageEntries: FileEntryDTO[];
    showHidden: boolean;
    filtering: boolean;
    selected: FileEntryDTO[];
}

const fmt = (n: number) => n.toLocaleString("en-US");
const plural = (n: number, word: string) => `${fmt(n)} ${word}${n === 1 ? "" : "s"}`;

// countText is the "N items" part. With a browse snapshot the count is
// the whole directory's (after search and hidden files); without one
// only the page is known, and the text says so. The elided part counts
// what search or hidden files took away, so an empty result doesn't
// read as "directory is empty".
function countText({ shown, paging, pageEntries, showHidden, filtering }: StatusInput): string {
    if (paging.mode === "snapshot" && paging.total !== null) {
        const elided = (paging.dirTotal ?? paging.total) - paging.total;
        if (elided <= 0) return plural(paging.total, "item");
        return `${plural(paging.total, "item")} · ${fmt(elided)} ${filtering ? "filtered" : "hidden"}`;
    }
    const parts = [`${plural(shown, "item")} on this page`];
    const hidden = showHidden ? 0 : pageEntries.filter(isHiddenEntry).length;
    if (filtering) {
        const filtered = pageEntries.length - hidden - shown;
        if (filtered > 0) parts.push(`${fmt(filtered)} filtered`);
    }
    if (hidden > 0) parts.push(`${fmt(hidden)} hidden`);
    return parts.join(" · ");
}

// listingStatusText is the status line under the file browser's
// toolbar.
export function listingStatusText(input: StatusInput): string {
    const parts = [countText(input)];
    const sel = input.selected;
    if (sel.length > 0) {
        const bytes = sel.reduce((acc, e) => acc + (e.size || 0), 0);
        parts.push(`${fmt(sel.length)} selected · ${humanize(bytes)}`);
    }
    return parts.join(" · ");
}

// needsIncompleteNotice: an agent without browse snapshots (cursor
// mode) shows a page that may not be the whole directory, unless it is
// a first page that is provably complete.
export function needsIncompleteNotice(paging: DirectoryPaging): boolean {
    if (paging.mode !== "cursor") return false;
    return !(paging.complete && paging.pageIndex === 0);
}
