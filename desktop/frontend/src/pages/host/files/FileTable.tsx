import * as React from "react";
import { memo, useMemo } from "react";
import {
    columnResizingFeature,
    columnSizingFeature,
    flexRender,
    rowSortingFeature,
    tableFeatures,
    useTable,
    type ColumnDef,
    type ColumnSizingState,
    type SortingState,
} from "@tanstack/react-table";

import { usePreference } from "../../../lib/preferences";
import { useDraggable } from "@dnd-kit/core";
import { ArrowDown, ArrowUp, ArrowUpDown } from "lucide-react";
import dayjs from "dayjs";

import { isHiddenEntry, pickFileIcon } from "./fileIcons";
import EntryTooltip from "./EntryTooltip";
import { joinPath } from "./paths";
import { useSelectionCallbacks } from "./useSelectionCallbacks";
import { ENTRY_DIR_ATTR, ENTRY_NAME_ATTR, useRowDropTarget } from "./useRowDropTarget";

import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableRow,
} from "@/components/ui/table";
import StickyTableHeader from "@/components/StickyTableHeader";
import { Checkbox } from "@/components/ui/checkbox";
import { cn } from "@/lib/cn";

import type { FileEntryDTO } from "../../../platform/App.web";
import type { Density } from "./useDensity";
import { formatMode, hasModes } from "./paths";
import { humanize } from "../../../lib/format";
import { spaced } from "../../../lib/nouns";
import { useT } from "@/i18n";

// v9 tree-shakes features: register only what this table uses.
// Sorting is manual (the server sorts), but rowSortingFeature still
// owns the header sort state and toggle handlers. columnSizingFeature
// must be registered before columnResizingFeature.
const fileTableFeatures = tableFeatures({
    rowSortingFeature,
    columnSizingFeature,
    columnResizingFeature,
});

interface Props {
    entries: FileEntryDTO[];
    currentPath: string;
    selectedNames: Set<string>;
    setSelectedNames: (names: Set<string>) => void;
    onOpen: (entry: FileEntryDTO) => void;
    sorting: SortingState;
    setSorting: (s: SortingState) => void;
    // Called when the user drops an entry onto a directory row or a
    // breadcrumb segment. We surface it here so the parent can issue
    // the RenameFile RPC.
    onInternalMove?: (fromEntry: FileEntryDTO, toDir: string) => void;
    // Row-height density. "comfortable" preserves the historical
    // padding; "compact" tightens cell padding + drops the font size
    // a step so a denser screen fits more rows without scroll.
    density?: Density;
}

// FileRow is one memoised table row (#414). Its props are the entry,
// two booleans and callbacks of stable identity, so a selection
// change re-renders only the rows whose selection changed, not the
// whole page.
//
// The row is a drag source only. The context menu and the drop
// target are handled once for the whole listing (FileBrowser's
// container handler and useRowDropTarget), which find the row through
// its data-entry-* attributes, instead of a Radix trigger and a
// dnd-kit droppable registered per row.
interface FileRowProps {
    entry: FileEntryDTO;
    currentPath: string;
    isSelected: boolean;
    isDropTarget: boolean;
    onRowClick: (entry: FileEntryDTO, ev: React.MouseEvent) => void;
    onRowKey: (entry: FileEntryDTO, ev: React.KeyboardEvent) => void;
    onToggle: (entry: FileEntryDTO) => void;
    onOpen: (entry: FileEntryDTO) => void;
}

const FileRow = memo(function FileRow({
    entry,
    currentPath,
    isSelected,
    isDropTarget,
    onRowClick,
    onRowKey,
    onToggle,
    onOpen,
}: FileRowProps) {
    const t = useT();
    const drag = useDraggable({
        id: `row:${entry.name}`,
        data: { entry },
    });
    const attrs = { [ENTRY_NAME_ATTR]: entry.name, [ENTRY_DIR_ATTR]: entry.isDir ? "true" : undefined };
    return (
        <TableRow
            ref={drag.setNodeRef}
            {...attrs}
            data-selected={isSelected || undefined}
            className={cn(
                "cursor-pointer select-none",
                isSelected && "bg-accent",
                isDropTarget && "outline outline-2 outline-primary",
                drag.isDragging && "opacity-60",
            )}
            onClick={(e) => onRowClick(entry, e)}
            onDoubleClick={() => onOpen(entry)}
            tabIndex={0}
            onKeyDown={(e) => onRowKey(entry, e)}
            {...drag.listeners}
        >
            <TableCell>
                <Checkbox
                    aria-label={t("common:table.selectRow", { row: spaced(entry.name) })}
                    checked={isSelected}
                    onCheckedChange={() => onToggle(entry)}
                    onClick={(ev) => ev.stopPropagation()}
                />
            </TableCell>
            <TableCell>
                <NameCell entry={entry} currentPath={currentPath} />
            </TableCell>
            <TableCell>{entry.isDir ? "—" : humanize(entry.size)}</TableCell>
            {hasModes(currentPath) && (
                <TableCell>
                    <span className="font-mono text-xs">{formatMode(entry)}</span>
                </TableCell>
            )}
            <TableCell>
                {entry.modTimeUnix ? (
                    <span className="text-xs text-muted-foreground">
                        {dayjs(entry.modTimeUnix / 1_000_000).format("YYYY-MM-DD HH:mm")}
                    </span>
                ) : (
                    "—"
                )}
            </TableCell>
        </TableRow>
    );
});

function NameCell({ entry, currentPath }: { entry: FileEntryDTO; currentPath: string }) {
    const { Icon, color } = pickFileIcon(entry);
    return (
        <EntryTooltip entry={entry} fullPath={joinPath(currentPath, entry.name)} side="right">
            <div className={cn("flex items-center gap-2 font-mono", isHiddenEntry(entry) && "opacity-60")}>
                <Icon className={cn("size-4", color)} />
                <span>{entry.name}</span>
                {entry.isSymlink && entry.symlinkTarget && (
                    <span className="text-xs text-muted-foreground">→ {entry.symlinkTarget}</span>
                )}
            </div>
        </EntryTooltip>
    );
}

export default function FileTable({
    entries,
    currentPath,
    selectedNames,
    setSelectedNames,
    onOpen,
    sorting,
    setSorting,
    onInternalMove,
    density = "comfortable",
}: Props) {
    const t = useT();
    const dropTarget = useRowDropTarget(onInternalMove);
    const { onRowClick, onRowKey, onToggle, onOpenEntry } = useSelectionCallbacks(
        selectedNames,
        setSelectedNames,
        onOpen,
    );

    const modes = hasModes(currentPath);
    // Column definitions drive the header only (labels, sort toggles,
    // sizing); FileRow renders the cells, in the same order.
    const columns = useMemo<ColumnDef<typeof fileTableFeatures, FileEntryDTO>[]>(
        () => [
            {
                id: "select",
                header: () => <span className="sr-only">{t("files:column.select")}</span>,
                enableSorting: false,
                size: 36,
            },
            { accessorKey: "name", header: t("files:column.name") },
            { accessorKey: "size", header: t("files:column.size") },
            ...(modes ? [{ accessorKey: "mode", header: t("files:column.mode") }] : []),
            { accessorKey: "modTimeUnix", header: t("files:column.modified") },
        ],
        [t, modes],
    );

    // Sorting is applied by the agent (or, without browse snapshots,
    // by FileBrowser) so the same key reorders both the list and the
    // grid view. We still pass the
    // sort state into the table so the column header renders the
    // correct asc/desc indicator, but skip getSortedRowModel to avoid
    // double-sorting (and to support sort ids — e.g. "type" — that
    // don't have a corresponding column accessor).
    // Column-sizing is fully managed by us so the user's choices
    // survive cd / refetch / reload. We mirror tanstack's local
    // state into the typed preference registry so the same widths
    // apply across host pages and tabs.
    const [persistedSizes, setPersistedSizes] = usePreference("ui.files.columnWidths");
    const [columnSizing, setColumnSizing] = React.useState<ColumnSizingState>(
        () => persistedSizes,
    );
    React.useEffect(() => {
        // Push live changes into the prefs registry. Cheap shallow
        // equality keeps us from writing on every drag tick — the
        // preference event listener would re-fire and re-render.
        const a = JSON.stringify(persistedSizes);
        const b = JSON.stringify(columnSizing);
        if (a !== b) setPersistedSizes(columnSizing);
    }, [columnSizing, persistedSizes, setPersistedSizes]);

    // useTable returns fresh function identities each call, which
    // React Compiler cannot memoise. Nothing to do from here — it is a
    // property of the library, not of this call site.
    // oxlint-disable-next-line react/incompatible-library
    const table = useTable({
        features: fileTableFeatures,
        data: entries,
        columns,
        state: { sorting, columnSizing },
        onSortingChange: (updater) => {
            const next = typeof updater === "function" ? updater(sorting) : updater;
            setSorting(next);
        },
        onColumnSizingChange: setColumnSizing,
        enableColumnResizing: true,
        columnResizeMode: "onChange",
        manualSorting: true,
    });

    return (
        <Table
            // The listing around it scrolls; the header sticks to that.
            containerClassName="overflow-visible"
            data-density={density}
            className={cn(
                density === "compact" &&
                    // Override the shadcn defaults: TableHead is `h-10` (40px)
                    // and TableCell is `p-2` (8px) — both designed for cards
                    // with a few rows. The file browser routinely shows
                    // hundreds of entries, so collapse the row height by
                    // tightening padding and clamping <th> height. The
                    // 2026-04 density pass tightens further: header h-6,
                    // 11px caps; rows py-0.5 + leading-tight + 12px text
                    // so a row is 24 px, the least for a finger.
                    "[&_th]:h-6 [&_th]:py-0 [&_th]:text-xs [&_td]:h-6 [&_td]:py-0.5 [&_td]:text-xs [&_td]:leading-tight",
            )}
        >
            <StickyTableHeader>
                {table.getHeaderGroups().map((hg) => (
                    <TableRow key={hg.id}>
                        {hg.headers.map((header) => {
                            const canSort = header.column.getCanSort();
                            const canResize = header.column.getCanResize();
                            const sortDir = header.column.getIsSorted();
                            return (
                                <TableHead
                                    key={header.id}
                                    style={{ width: header.getSize() || undefined }}
                                    className={cn(
                                        "relative bg-background",
                                        canSort && "select-none",
                                    )}
                                >
                                    <div
                                        onClick={
                                            canSort
                                                ? header.column.getToggleSortingHandler()
                                                : undefined
                                        }
                                        className={cn(
                                            "flex items-center gap-1",
                                            canSort && "cursor-pointer",
                                        )}
                                    >
                                        {flexRender(header.column.columnDef.header, header.getContext())}
                                        {canSort &&
                                            (sortDir === "asc" ? (
                                                <ArrowUp className="size-3" />
                                            ) : sortDir === "desc" ? (
                                                <ArrowDown className="size-3" />
                                            ) : (
                                                <ArrowUpDown className="size-3 opacity-40" />
                                            ))}
                                    </div>
                                    {canResize && (
                                        // The resize handle has to sit on top of
                                        // the sort click target, so we use a
                                        // small absolute strip on the right edge
                                        // of the header. mousedown/touchstart go
                                        // straight to tanstack's resize tracker;
                                        // the click event is stopped so the
                                        // sort handler upstream doesn't fire on
                                        // the same gesture.
                                        <div
                                            onMouseDown={header.getResizeHandler()}
                                            onTouchStart={header.getResizeHandler()}
                                            onClick={(e) => e.stopPropagation()}
                                            role="separator"
                                            aria-orientation="vertical"
                                            aria-label={t("files:column.resize")}
                                            className={cn(
                                                "absolute right-0 top-0 h-full w-1 cursor-col-resize select-none touch-none",
                                                "opacity-0 hover:opacity-100",
                                                header.column.getIsResizing()
                                                    ? "bg-primary opacity-100"
                                                    : "bg-border",
                                            )}
                                        />
                                    )}
                                </TableHead>
                            );
                        })}
                    </TableRow>
                ))}
            </StickyTableHeader>
            <TableBody>
                {entries.map((e) => (
                    <FileRow
                        key={e.name}
                        entry={e}
                        currentPath={currentPath}
                        isSelected={selectedNames.has(e.name)}
                        isDropTarget={dropTarget === e.name}
                        onRowClick={onRowClick}
                        onRowKey={onRowKey}
                        onToggle={onToggle}
                        onOpen={onOpenEntry}
                    />
                ))}
                {/* Empty / filter-narrowed-empty state lives in the
                    parent <FileBrowser> so it can offer CTAs. We
                    just render no rows. */}
            </TableBody>
        </Table>
    );
}
