import type * as React from "react";
import { memo } from "react";
import { useDraggable } from "@dnd-kit/core";

import { cn } from "@/lib/cn";
import type { FileEntryDTO } from "../../../platform/App.web";
import { humanize } from "../../../lib/format";
import Thumbnail from "./Thumbnail";
import { isHiddenEntry, pickFileIcon } from "./fileIcons";
import { entryTitleText } from "./entryTitle";
import { joinPath } from "./paths";
import { useSelectionCallbacks } from "./useSelectionCallbacks";
import { ENTRY_DIR_ATTR, ENTRY_NAME_ATTR, useRowDropTarget } from "./useRowDropTarget";

interface Props {
    entries: FileEntryDTO[];
    currentPath: string;
    selectedNames: Set<string>;
    setSelectedNames: (names: Set<string>) => void;
    onOpen: (entry: FileEntryDTO) => void;
    // Same internal-move surface as FileTable so the toggle is a pure
    // presentation switch — selection / drag semantics match.
    onInternalMove?: (fromEntry: FileEntryDTO, toDir: string) => void;
}

// MAX_THUMB_BYTES caps the size of files we will fetch to render a
// preview. Anything larger falls back to the generic file icon so the
// grid doesn't issue huge reads on rare large images. 2 MiB is a
// pragmatic ceiling — large enough for typical screenshots / icons,
// small enough to be cheap when scrolled past.
const MAX_THUMB_BYTES = 2 * 1024 * 1024;

function isImageEntry(e: FileEntryDTO): boolean {
    if (e.isDir || e.isSymlink) return false;
    if (e.mime?.startsWith("image/")) return true;
    return false;
}

interface TileProps {
    entry: FileEntryDTO;
    isSelected: boolean;
    isDropTarget: boolean;
    onRowClick: (entry: FileEntryDTO, ev: React.MouseEvent) => void;
    onOpen: (entry: FileEntryDTO) => void;
    projectID?: string;
    sessionHash?: string;
    currentPath: string;
}

// Tile is one memoised grid cell (#414), the grid's twin of FileTable's
// FileRow: stable callbacks and booleans as props, so a selection
// change re-renders only the tiles whose selection changed. It is a
// drag source only; the context menu and the drop target are handled
// once for the whole listing through the data-entry-* attributes.
//
// Native `title` for grid hovers; the list view, where the cell
// content is a plain div, gets the prettier Radix tooltip.
const Tile = memo(function Tile({
    entry,
    isSelected,
    isDropTarget,
    onRowClick,
    onOpen,
    projectID,
    sessionHash,
    currentPath,
}: TileProps) {
    const drag = useDraggable({
        id: `grid-row:${entry.name}`,
        data: { entry },
    });
    const fullPath = joinPath(currentPath, entry.name);
    const showThumb =
        isImageEntry(entry) &&
        entry.size > 0 &&
        entry.size <= MAX_THUMB_BYTES &&
        projectID &&
        sessionHash;

    const { Icon, color } = pickFileIcon(entry);
    const dim = isHiddenEntry(entry);
    const attrs = { [ENTRY_NAME_ATTR]: entry.name, [ENTRY_DIR_ATTR]: entry.isDir ? "true" : undefined };

    return (
        <button
            ref={drag.setNodeRef}
            type="button"
            aria-label={entry.name}
            title={entryTitleText(entry, fullPath)}
            {...attrs}
            data-selected={isSelected || undefined}
            className={cn(
                // 2026-04 density pass: tile shrunk from w-28 / size-16 /
                // size-10 (icon) → w-20 / size-12 / size-8 so the grid
                // renders ~12 columns on a 1440 viewport instead of ~7.
                // Padding and gap tightened to match. The file size
                // line is already 10 px so it stays unchanged.
                "group relative flex w-20 flex-col items-center gap-0.5 rounded-md border border-transparent p-1.5 text-center text-xs",
                "hover:bg-accent",
                isSelected && "border-primary bg-accent",
                isDropTarget && "outline outline-2 outline-primary",
                drag.isDragging && "opacity-60",
                dim && !isSelected && "opacity-60",
            )}
            onClick={(e) => onRowClick(entry, e)}
            onDoubleClick={() => onOpen(entry)}
            {...drag.listeners}
            {...drag.attributes}
        >
            <div className="flex size-12 items-center justify-center overflow-hidden rounded bg-muted">
                {showThumb ? (
                    <Thumbnail
                        projectID={projectID}
                        sessionHash={sessionHash}
                        path={fullPath}
                        mime={entry.mime}
                    />
                ) : (
                    <Icon className={cn("size-8", color)} />
                )}
            </div>
            <div className="w-full truncate font-mono">{entry.name}</div>
            {!entry.isDir && (
                <div className="text-xs text-muted-foreground">{humanize(entry.size)}</div>
            )}
        </button>
    );
});

export default function FileGrid({
    entries,
    selectedNames,
    setSelectedNames,
    onOpen,
    onInternalMove,
    currentPath,
    projectID,
    sessionHash,
}: Props & { projectID?: string; sessionHash?: string }) {
    const dropTarget = useRowDropTarget(onInternalMove);
    const { onRowClick, onOpenEntry } = useSelectionCallbacks(selectedNames, setSelectedNames, onOpen);

    // The parent (FileBrowser) renders a richer empty state with
    // CTAs when entries.length === 0 — including a different one
    // for "filter narrowed to empty" vs. "directory is genuinely
    // empty". We just render nothing here in that case so the
    // parent's empty state shows through.
    if (entries.length === 0) return null;

    return (
        <div className="flex flex-wrap content-start gap-1.5 p-1.5">
            {entries.map((e) => (
                <Tile
                    key={e.name}
                    entry={e}
                    isSelected={selectedNames.has(e.name)}
                    isDropTarget={dropTarget === e.name}
                    onRowClick={onRowClick}
                    onOpen={onOpenEntry}
                    projectID={projectID}
                    sessionHash={sessionHash}
                    currentPath={currentPath}
                />
            ))}
        </div>
    );
}
