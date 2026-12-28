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
import { useKeepRow } from "@/components/useKeepRow";
import { KEY_ROW, rowKeyProps, useRowKeys } from "@/components/useRowKeys";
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
    setSelectedNames: (names: Set<string>, clicked?: FileEntryDTO) => void;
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
    // Finds the row that gets the keyboard when the one that had it is gone.
    nextRow?: (lines: HTMLElement[]) => HTMLElement | undefined;
}

// A row, memoised: its props are the entry, booleans and stable callbacks, so that a
// selection draws only the changed ones. It is only a drag source: the menu and the drop
// target are one for the whole list and find it by data-entry-*.
interface FileRowProps {
    entry: FileEntryDTO;
    currentPath: string;
    isSelected: boolean;
    isDropTarget: boolean;
    tabStop: boolean;
    onRowClick: (entry: FileEntryDTO, ev: React.MouseEvent) => void;
    onToggle: (entry: FileEntryDTO) => void;
    onOpen: (entry: FileEntryDTO) => void;
}

const FileRow = memo(function FileRow({
    entry,
    currentPath,
    isSelected,
    isDropTarget,
    tabStop,
    onRowClick,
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
            {...rowKeyProps(entry.name, tabStop)}
            data-selected={isSelected || undefined}
            className={cn(
                KEY_ROW,
                "cursor-pointer select-none",
                isSelected && "bg-accent",
                isDropTarget && "outline outline-2 outline-primary",
                drag.isDragging && "opacity-60",
            )}
            onClick={(e) => onRowClick(entry, e)}
            onDoubleClick={() => onOpen(entry)}
            {...drag.listeners}
        >
            <TableCell>
                <Checkbox
                    aria-label={t("common:table.selectRow", { row: spaced(entry.name) })}
                    checked={isSelected}
                    onCheckedChange={() => onToggle(entry)}
                    onClick={(ev) => {
                        ev.stopPropagation();
                        if (!ev.shiftKey) return;
                        ev.preventDefault();
                        onRowClick(entry, ev);
                    }}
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

interface SelectAllProps {
    entries: readonly FileEntryDTO[];
    selected: ReadonlySet<string>;
    select: (names: Set<string>) => void;
}

function SelectAll({ entries, selected, select }: SelectAllProps) {
    const t = useT();
    const all = entries.length > 0 && entries.every((e) => selected.has(e.name));
    return (
        <Checkbox
            aria-label={t("files:column.selectAll")}
            disabled={entries.length === 0}
            checked={all || (selected.size > 0 && "indeterminate")}
            onCheckedChange={() => select(new Set(all ? [] : entries.map(entryName)))}
        />
    );
}

const entryName = (e: FileEntryDTO) => e.name;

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
    nextRow,
}: Props) {
    const t = useT();
    const dropTarget = useRowDropTarget(onInternalMove);
    const { onRowClick, onToggle, onOpenEntry } = useSelectionCallbacks(
        entries,
        selectedNames,
        setSelectedNames,
        onOpen,
    );

    const keys = useRowKeys({ rows: entries, rowID: entryName, on: true, open: onOpenEntry, select: onToggle });
    const keep = useKeepRow("files", entries, undefined, nextRow);

    const modes = hasModes(currentPath);
    // Column definitions drive the header only (labels, sort toggles,
    // sizing); FileRow renders the cells, in the same order.
    const columns = useMemo<ColumnDef<typeof fileTableFeatures, FileEntryDTO>[]>(
        () => [
            {
                id: "select",
                header: "",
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

    // The agent sorts, or FileBrowser; the table only shows the order in its header.
    //
    // The column widths are a preference, so that they are the same in every folder and on
    // every host.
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
                "pointer-coarse:[&_td]:h-10!",
                density === "compact" &&
                    // Rows of 24 px, the least for a finger: the defaults of the table are
                    // for a few rows, and folders have hundreds.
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
                                        {header.id === "select" ? (
                                            <SelectAll entries={entries} selected={selectedNames} select={setSelectedNames} />
                                        ) : (
                                            flexRender(header.column.columnDef.header, header.getContext())
                                        )}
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
                                        // The handle lies over the header, where a click
                                        // sorts: it must not get that click.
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
            <TableBody
                ref={keep.ref}
                onFocus={(e) => {
                    keep.onFocus(e);
                    keys.onFocus(e);
                }}
                onKeyDown={keys.onKeyDown}
            >
                {entries.map((e) => (
                    <FileRow
                        key={e.name}
                        entry={e}
                        currentPath={currentPath}
                        isSelected={selectedNames.has(e.name)}
                        isDropTarget={dropTarget === e.name}
                        onRowClick={onRowClick}
                        tabStop={e.name === keys.stop}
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
