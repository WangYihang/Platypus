import { useState } from "react";
import { useDndMonitor, type DragEndEvent, type DragMoveEvent } from "@dnd-kit/core";

import type { FileEntryDTO } from "../../../platform/App.web";

// Every row (FileTable) and tile (FileGrid) carries these attributes so
// container-level handlers — the one context menu, the one drop target
// — can find the entry under the pointer without a listener or a
// dnd-kit droppable registered per row (#414).
export const ENTRY_NAME_ATTR = "data-entry-name";
export const ENTRY_DIR_ATTR = "data-entry-dir";

// entryNameAt returns the name of the row or tile containing target.
export function entryNameAt(target: EventTarget | null): string | null {
    if (!(target instanceof Element)) return null;
    return target.closest(`[${ENTRY_NAME_ATTR}]`)?.getAttribute(ENTRY_NAME_ATTR) ?? null;
}

type DragEvent = DragMoveEvent | DragEndEvent;

// pointerOf is where the pointer is now: where the drag started plus
// how far it moved.
function pointerOf(event: DragEvent): { x: number; y: number } | null {
    const start = event.activatorEvent;
    let x: number;
    let y: number;
    if (start instanceof MouseEvent) {
        x = start.clientX;
        y = start.clientY;
    } else if (typeof TouchEvent !== "undefined" && start instanceof TouchEvent && start.touches.length > 0) {
        x = start.touches[0].clientX;
        y = start.touches[0].clientY;
    } else {
        return null;
    }
    return { x: x + event.delta.x, y: y + event.delta.y };
}

// dirRowAt is the directory row or tile under the pointer, if any.
function dirRowAt(event: DragEvent): string | null {
    const p = pointerOf(event);
    if (!p || typeof document.elementFromPoint !== "function") return null;
    const el = document.elementFromPoint(p.x, p.y);
    return el?.closest(`[${ENTRY_NAME_ATTR}][${ENTRY_DIR_ATTR}="true"]`)?.getAttribute(ENTRY_NAME_ATTR) ?? null;
}

function draggedEntry(event: DragEvent): FileEntryDTO | undefined {
    return event.active.data.current?.entry as FileEntryDTO | undefined;
}

// useRowDropTarget makes the directory rows of one listing drop
// targets for dragged entries, from a single drag monitor: it hit-tests
// the pointer against the rows instead of registering a droppable per
// row. Returns the name of the directory currently under a drag, for
// the highlight. Registered droppables elsewhere (the breadcrumbs) win
// over a row.
export function useRowDropTarget(
    onInternalMove?: (fromEntry: FileEntryDTO, toDir: string) => void,
): string | null {
    const [over, setOver] = useState<string | null>(null);
    useDndMonitor({
        onDragMove(event) {
            const name = dirRowAt(event);
            setOver(name && name !== draggedEntry(event)?.name ? name : null);
        },
        onDragEnd(event) {
            setOver(null);
            const from = draggedEntry(event);
            if (!onInternalMove || !from) return;
            const crumb = event.over?.data.current as { dirName?: string; isDir?: boolean } | undefined;
            const toDir = crumb?.isDir && crumb.dirName ? crumb.dirName : dirRowAt(event);
            if (toDir && toDir !== from.name) onInternalMove(from, toDir);
        },
        onDragCancel() {
            setOver(null);
        },
    });
    return over;
}
