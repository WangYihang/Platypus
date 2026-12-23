import type { FileEntryDTO } from "../../../platform/App.web";
import { humanize } from "../../../lib/format";
import { written } from "@/lib/nouns";
import { isHiddenEntry } from "./fileIcons";
import type { DirectoryPaging } from "./useDirectory";
import { t } from "@/i18n";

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

const items = (n: number) => t("files:pagination.items", { count: n, formatted: written(n) });
const filtered = (n: number) => t("files:status.filtered", { n: written(n) });
const hidden = (n: number) => t("files:status.hidden", { n: written(n) });

// countText is the "N items" part. With a browse snapshot the count is
// the whole directory's (after search and hidden files); without one
// only the page is known, and the text says so. The elided part counts
// what search or hidden files took away, so an empty result doesn't
// read as "directory is empty".
function countText({ shown, paging, pageEntries, showHidden, filtering }: StatusInput): string {
    if (paging.mode === "snapshot" && paging.total !== null) {
        const elided = (paging.dirTotal ?? paging.total) - paging.total;
        if (elided <= 0) return items(paging.total);
        return `${items(paging.total)} · ${filtering ? filtered(elided) : hidden(elided)}`;
    }
    const parts = [t("files:status.onPage", { items: items(shown) })];
    const hiddenCount = showHidden ? 0 : pageEntries.filter(isHiddenEntry).length;
    if (filtering) {
        const filteredCount = pageEntries.length - hiddenCount - shown;
        if (filteredCount > 0) parts.push(filtered(filteredCount));
    }
    if (hiddenCount > 0) parts.push(hidden(hiddenCount));
    return parts.join(" · ");
}

// listingStatusText is the status line under the file browser's
// toolbar.
export function listingStatusText(input: StatusInput): string {
    const parts = [countText(input)];
    const sel = input.selected;
    if (sel.length > 0) {
        const bytes = sel.reduce((acc, e) => acc + (e.size || 0), 0);
        parts.push(`${t("common:table.selected", { n: written(sel.length) })} · ${humanize(bytes)}`);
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
