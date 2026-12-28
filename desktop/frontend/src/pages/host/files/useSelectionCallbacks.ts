import type * as React from "react";
import { useCallback, useLayoutEffect, useRef } from "react";

import type { FileEntryDTO } from "../../../platform/App.web";

// useSelectionCallbacks gives FileTable's rows and FileGrid's tiles
// click / toggle / open callbacks of stable identity (#414). They read
// the current selection and the parent's onOpen through refs, so a
// memoised row re-renders only when its own props change, not every
// time any row's selection does.
export function useSelectionCallbacks(
    entries: readonly FileEntryDTO[],
    selectedNames: Set<string>,
    // clicked: the entry that was clicked alone, which shows it.
    setSelectedNames: (names: Set<string>, clicked?: FileEntryDTO) => void,
    onOpen: (entry: FileEntryDTO) => void,
) {
    const selectedRef = useRef(selectedNames);
    const onOpenRef = useRef(onOpen);
    const entriesRef = useRef(entries);
    // Where a range begins: the entry clicked last without shift.
    const anchorRef = useRef<string>(undefined);
    useLayoutEffect(() => {
        selectedRef.current = selectedNames;
        onOpenRef.current = onOpen;
        entriesRef.current = entries;
    });

    // A plain click selects just this entry, one with cmd or ctrl toggles it, and
    // one with shift selects from the last one to here. A finger has no double
    // click, so a tap opens; the checkbox selects.
    const onRowClick = useCallback(
        (entry: FileEntryDTO, ev: React.MouseEvent) => {
            if ((ev.nativeEvent as PointerEvent).pointerType === "touch") {
                onOpenRef.current(entry);
                return;
            }
            const additive = ev.metaKey || ev.ctrlKey;
            const next = additive ? new Set(selectedRef.current) : new Set<string>();
            const range = ev.shiftKey ? between(entriesRef.current, anchorRef.current, entry.name) : [];
            if (range.length > 0) {
                range.forEach((e) => next.add(e.name));
                setSelectedNames(next);
                return;
            }
            anchorRef.current = entry.name;
            if (next.has(entry.name)) next.delete(entry.name);
            else next.add(entry.name);
            setSelectedNames(next, !additive && next.size > 0 ? entry : undefined);
        },
        [setSelectedNames],
    );

    const onToggle = useCallback(
        (entry: FileEntryDTO) => {
            anchorRef.current = entry.name;
            const next = new Set(selectedRef.current);
            if (next.has(entry.name)) next.delete(entry.name);
            else next.add(entry.name);
            setSelectedNames(next);
        },
        [setSelectedNames],
    );

    const onOpenEntry = useCallback((entry: FileEntryDTO) => onOpenRef.current(entry), []);

    return { onRowClick, onToggle, onOpenEntry };
}

/** The entries from one to the other, in either direction; none if one is not there. */
function between(entries: readonly FileEntryDTO[], from: string | undefined, to: string) {
    const ends = [from, to].map((name) => entries.findIndex((e) => e.name === name));
    return ends.includes(-1) ? [] : entries.slice(Math.min(...ends), Math.max(...ends) + 1);
}
