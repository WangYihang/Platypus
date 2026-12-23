import type * as React from "react";
import { useCallback, useLayoutEffect, useRef } from "react";

import type { FileEntryDTO } from "../../../platform/App.web";

// useSelectionCallbacks gives FileTable's rows and FileGrid's tiles
// click / toggle / open callbacks of stable identity (#414). They read
// the current selection and the parent's onOpen through refs, so a
// memoised row re-renders only when its own props change, not every
// time any row's selection does.
export function useSelectionCallbacks(
    selectedNames: Set<string>,
    setSelectedNames: (names: Set<string>) => void,
    onOpen: (entry: FileEntryDTO) => void,
) {
    const selectedRef = useRef(selectedNames);
    const onOpenRef = useRef(onOpen);
    useLayoutEffect(() => {
        selectedRef.current = selectedNames;
        onOpenRef.current = onOpen;
    });

    // A plain click selects just this entry; with shift / cmd / ctrl
    // it toggles the entry in the selection. A finger has no double click,
    // so a tap opens; the checkbox selects.
    const onRowClick = useCallback(
        (entry: FileEntryDTO, ev: React.MouseEvent) => {
            if ((ev.nativeEvent as PointerEvent).pointerType === "touch") {
                onOpenRef.current(entry);
                return;
            }
            const additive = ev.shiftKey || ev.metaKey || ev.ctrlKey;
            const next = additive ? new Set(selectedRef.current) : new Set<string>();
            if (additive && next.has(entry.name)) next.delete(entry.name);
            else next.add(entry.name);
            setSelectedNames(next);
        },
        [setSelectedNames],
    );

    const onToggle = useCallback(
        (entry: FileEntryDTO) => {
            const next = new Set(selectedRef.current);
            if (next.has(entry.name)) next.delete(entry.name);
            else next.add(entry.name);
            setSelectedNames(next);
        },
        [setSelectedNames],
    );

    // On a row that has the keyboard: Enter opens it, Space selects it.
    const onRowKey = useCallback(
        (entry: FileEntryDTO, ev: React.KeyboardEvent) => {
            if (ev.target !== ev.currentTarget || (ev.key !== "Enter" && ev.key !== " ")) return;
            ev.preventDefault();
            if (ev.key === "Enter") onOpenRef.current(entry);
            else onToggle(entry);
        },
        [onToggle],
    );

    const onOpenEntry = useCallback((entry: FileEntryDTO) => onOpenRef.current(entry), []);

    return { onRowClick, onRowKey, onToggle, onOpenEntry };
}
