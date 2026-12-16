import { useEffect, useMemo, useState } from "react";
import type { SortingState } from "@tanstack/react-table";

import type { BrowseSort, FileEntryDTO } from "../../../platform/App.web";
import { isHiddenEntry } from "./fileIcons";
import { sortEntries, type FileSortId } from "./sortEntries";
import type { DirectoryView, PagingMode } from "./useDirectory";

// SEARCH_DEBOUNCE_MS is how long the filter box waits after the last
// keystroke before the search goes to the agent (#414).
export const SEARCH_DEBOUNCE_MS = 300;

const SORT_TO_BROWSE: Record<FileSortId, BrowseSort> = {
    name: "name",
    size: "size",
    mode: "mode",
    modTimeUnix: "mtime",
    type: "type",
};

// useDebouncedValue returns value once it has stopped changing for
// delayMs. An emptied value goes through at once, so clearing the
// search box shows the whole directory without waiting.
export function useDebouncedValue<T>(value: T, delayMs: number, immediate?: (v: T) => boolean): T {
    const [settled, setSettled] = useState(value);
    useEffect(() => {
        // A timer is the external system this effect synchronises with.
        const id = window.setTimeout(() => setSettled(value), immediate?.(value) ? 0 : delayMs);
        return () => window.clearTimeout(id);
    }, [value, delayMs, immediate]);
    return settled;
}

const isBlank = (s: string) => s.trim() === "";

// useListingView turns the toolbar's sort, folders-first, show-hidden
// and filter settings into the DirectoryView the agent sorts and
// searches by. The search is debounced so typing does not send a
// request per keystroke.
export function useListingView(
    sorting: SortingState,
    foldersFirst: boolean,
    showHidden: boolean,
    filter: string,
): DirectoryView {
    const q = useDebouncedValue(filter.trim(), SEARCH_DEBOUNCE_MS, isBlank);
    const head = sorting[0];
    const sort = SORT_TO_BROWSE[(head?.id as FileSortId) ?? "name"] ?? "name";
    const desc = !!head?.desc;
    return useMemo(
        () => ({ sort, desc, dirsFirst: foldersFirst, hideHidden: !showHidden, q }),
        [sort, desc, foldersFirst, showHidden, q],
    );
}

// visiblePageEntries is what the listing shows of the current page.
// With a browse snapshot the agent has already sorted, searched and
// hidden dot-files, so the page is shown as it came. Otherwise the
// toolbar's settings apply to the page only: in filesystem order
// (directory over the snapshot caps) hidden entries and the search
// are applied but the order is kept; agents without snapshots (cursor
// mode) return name order, which is also re-sorted.
export function visiblePageEntries(
    mode: PagingMode,
    entries: FileEntryDTO[],
    sorting: SortingState,
    opts: { foldersFirst: boolean; showHidden: boolean; filter: string },
): FileEntryDTO[] {
    if (mode === "snapshot") return entries;
    const needle = opts.filter.trim().toLowerCase();
    const filtered = entries.filter((e) => {
        if (!opts.showHidden && isHiddenEntry(e)) return false;
        return !needle || e.name.toLowerCase().includes(needle);
    });
    if (mode === "fsorder") return filtered;
    return sortEntries(filtered, sorting, { foldersFirst: opts.foldersFirst });
}
