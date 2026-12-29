import {
    type ColumnDef,
    type SortDirection,
    columnFilteringFeature,
    columnVisibilityFeature,
    createFilteredRowModel,
    createSortedRowModel,
    globalFilteringFeature,
    rowSortingFeature,
    tableFeatures,
    useTable,
} from "@tanstack/react-table";
import { ArrowDown, ArrowUp, ChevronRight, ChevronsUpDown } from "lucide-react";
import {
    type MouseEvent,
    type ReactNode,
    type RefObject,
    memo,
    useCallback,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
} from "react";
import { Link, useNavigate } from "react-router-dom";

import DataTableToolbar from "@/components/DataTableToolbar";
import InlineError from "@/components/InlineError";
import LoadMoreButton from "@/components/LoadMoreButton";
import StateView from "@/components/StateView";
import StickyTableHeader from "@/components/StickyTableHeader";
import Toolbar from "@/components/Toolbar";
import { Button } from "@/components/ui/button";
import { useKeepRow } from "@/components/useKeepRow";
import { KEY_ROW, rowKeyProps, searchToRows, useRowKeys } from "@/components/useRowKeys";
import { useRowWindow } from "@/components/useRowWindow";
import { InRow, discardFirst, unsavedNow } from "@/components/unsaved";
import { Checkbox } from "@/components/ui/checkbox";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableRow } from "@/components/ui/table";
import { byText } from "@/lib/byName";
import { cn } from "@/lib/cn";
import { nth } from "@/lib/list";
import { type Noun, counted, nameOf, spaced, written } from "@/lib/nouns";
import { usePreference } from "@/lib/preferences";
import type { CompleteRows, PagedList } from "@/lib/queries/paged";
import { useShowMore } from "@/lib/queries/showMore";
import { useIsPhone } from "@/lib/useMediaQuery";
import { FIXED_TABLE, type TableState, toggled } from "@/lib/useTableState";
import { type T, useT } from "@/i18n";

interface BaseColumn<T> {
    /** Also the column's name in the URL (?sort=, and its filter). */
    id: string;
    header: string;
    cell: (row: T) => ReactNode;
    /** Hidden until the user chooses it. */
    hidden?: boolean;
    /** What the row is: links to rowHref and cannot be hidden. */
    primary?: boolean;
    /** The row's buttons: they cannot be hidden, and only screen readers
     *  get the header. */
    actions?: boolean;
    className?: string;
    /** For numbers, and not together with sort. */
    align?: "right";
    /** Where a stacked row on a phone shows it: beside the primary column,
     *  under it on the left or right, or on a line of its own. */
    phone?: "beside" | "left" | "right" | "below";
}

export interface FilterLook {
    /** The name on a chip, where it is not the header: "Tag" for "Tags". */
    chip?: string;
    /** Under "+ Filter" instead of a button of its own. */
    more?: boolean;
    /** The values are machine values. */
    mono?: boolean;
    /** One value at a time: another one takes its place. */
    single?: boolean;
}

export interface FilterOption {
    value: string;
    label?: string;
    count?: number;
}

/** A column of a table that has every row: the browser does the work. */
export interface CompleteColumn<T> extends BaseColumn<T> {
    /** The value to sort by; undefined goes last. */
    sort?: (row: T) => string | number | undefined;
    /** The text the search box looks in. */
    search?: (row: T) => string | undefined;
    /** The values a filter on this column matches a row by. */
    filter?: FilterLook & { values: (row: T) => readonly string[]; label?: (value: string) => string };
}

/** A column of a table whose rows come page by page: the server sorts
 *  and filters, so there is nothing to compute from a row. */
export interface ServerColumn<T> extends BaseColumn<T> {
    sort?: true;
    filter?: FilterLook & FilterValues;
}

/** What a filter offers when the browser does not have every row. */
export interface FilterValues {
    /** The values to choose from, and the names of those that are on. */
    options?: readonly FilterOption[];
    /** Takes any value; this is the placeholder of its box. */
    text?: string;
    /** Looks values up as the user types, for more than fit a menu. */
    find?: (text: string) => { queryKey: readonly unknown[]; queryFn: () => Promise<FilterOption[]> };
}

/** One column's filter, as the toolbar shows it. */
export interface TableFilter extends FilterLook, FilterValues {
    id: string;
    label: string;
}

export interface TableSelection<T> {
    /** What a row's checkbox selects, for screen readers. */
    label: (row: T) => string;
    /** The buttons of the selection bar. */
    actions: (rows: T[]) => ReactNode;
}

interface CommonProps<T> {
    /** Names the table in the preferences and in test ids. */
    id: string;
    /** One row, in lower case: "host". */
    noun: Noun;
    /** From useTableState, or FIXED_TABLE. */
    state: TableState;
    rowID: (row: T) => string;
    rowHref?: (row: T) => string;
    /** What a row opens beneath itself, for a list without rowHref. */
    detail?: (row: T) => ReactNode;
    /** The heading a row belongs under; the rows must come in its order. */
    group?: (row: T) => string;
    /** The placeholder of the search box; without it there is none. */
    search?: string;
    selection?: TableSelection<T>;
    /** The start of the toolbar, also there without any rows. */
    leading?: ReactNode;
    /** No toolbar and no count: a short list right below its own heading. */
    bare?: boolean;
    /** Below the toolbar, above the table. */
    notice?: ReactNode;
    /** More filters or menus, after the column filters. */
    toolbar?: ReactNode;
    /** Stands in for the table while there are no rows at all. */
    empty: ReactNode;
    /** Says it better than "No … match" that the filters leave nothing. */
    noMatch?: ReactNode;
    /** Rows of another kind inside the table's box, above its header. */
    banner?: ReactNode;
}

/** The browser has every row and may sort and filter them. */
interface CompleteProps<T> {
    mode: "complete";
    columns: readonly CompleteColumn<T>[];
    /** Every row, null while loading. The rows of usePagedList do not fit. */
    rows: CompleteRows<T> | null | undefined;
    error?: unknown;
    refetch?: () => unknown;
}

/** The browser has some pages; the server sorts and filters. */
interface ServerProps<T> {
    mode: "server";
    columns: readonly ServerColumn<T>[];
    /** From usePagedList, fetched with what state asks for. */
    page: PagedList<T>;
    /** How many rows match, over all pages. Without it the count is of
     *  the rows loaded so far, and says so. */
    total?: number;
    /** The server stopped counting at total. */
    totalCapped?: boolean;
    /** How many there are without search and filters. */
    totalUnfiltered?: number;
    /** Every matching row, over all pages: offers "Select all matching". */
    loadAll?: () => Promise<T[]>;
}

export type DataTableProps<T> = CommonProps<T> & (CompleteProps<T> | ServerProps<T>);

type Column<T> = CompleteColumn<T> | ServerColumn<T>;

const features = tableFeatures({
    columnVisibilityFeature,
    rowSortingFeature,
    columnFilteringFeature,
    globalFilteringFeature,
    sortedRowModel: createSortedRowModel(),
    filteredRowModel: createFilteredRowModel(),
});

const STACK = "grid grid-cols-[minmax(0,1fr)] gap-3";

/**
 * DataTable is a list of things: toolbar, chips, selection bar, table or,
 * on a phone, stacked rows, and every state a list can be in.
 *
 * mode says what the browser has. "complete": every row, so it sorts,
 * searches and filters them itself. "server": the pages of usePagedList;
 * what the user asks for goes to the server through state. The types keep
 * the two apart: a partly loaded list cannot be sorted or filtered here.
 *
 * columns, and in complete mode rows, must keep their identity between
 * renders. A row is drawn again only when it, the columns or its own state
 * changed, so what a cell shows must come from these, or from a component
 * that follows it by itself, as RelativeTime follows the clock.
 */
export default function DataTable<T extends object>(props: DataTableProps<T>) {
    const t = useT();
    const { id, noun, state, rowID, selection } = props;
    const phone = useIsPhone();
    const data = useRows(props);
    const { all, rows } = data;
    const selected = useSelection(state.key, rowID, data.settled ? all : null);
    const [density] = usePreference("ui.density");

    if (all?.length === 0 && !state.active && !data.error && !data.more) {
        return (
            <div className={STACK} data-testid={`${id}-table`}>
                {props.leading && <Toolbar leading={props.leading} />}
                {props.notice}
                <Box>
                    {props.banner}
                    {props.empty}
                </Box>
            </div>
        );
    }

    return (
        // It only takes a key from the search field, which is a control.
        // oxlint-disable-next-line jsx-a11y/no-static-element-interactions
        <div className={STACK} data-testid={`${id}-table`} onKeyDown={searchToRows}>
            {selection && selected.rows.length > 0 ? (
                <SelectionBar noun={noun} selection={selection} selected={selected} rows={rows} {...data.beyond} />
            ) : !props.bare && (
                <DataTableToolbar
                    id={id}
                    state={state}
                    phone={phone}
                    fixed={state === FIXED_TABLE}
                    leading={props.leading}
                    search={props.search}
                    columns={props.columns}
                    visibility={data.visibility}
                    filters={data.filters}
                    count={countLabel(t, noun, data, state.active)}
                >
                    {props.toolbar}
                </DataTableToolbar>
            )}
            {props.notice}
            {all && <InlineError error={data.error} onRetry={data.refetch} />}
            <Box busy={data.stale}>
                {props.banner}
                <Rows
                    {...props}
                    columns={phone ? props.columns : data.columns}
                    rows={data.visible}
                    selected={selected}
                    dense={density === "compact"}
                    phone={phone}
                    loaded={!!all}
                    error={data.error}
                    refetch={data.refetch}
                    of={data.of}
                />
                {data.more && (
                    <LoadMoreButton loading={data.more.loading} onClick={data.more.load} label={data.more.label} />
                )}
            </Box>
        </div>
    );
}

interface RowsProps<T> extends ListProps<T> {
    noun: Noun;
    phone: boolean;
    loaded: boolean;
    error: unknown;
    refetch?: () => unknown;
    /** How many rows there are without search and filters. */
    of?: number;
    noMatch?: ReactNode;
}

// Rows are the rows, or what stands in for them.
function Rows<T>({ noun, phone, loaded, error, refetch, of, noMatch, ...list }: RowsProps<T>) {
    const t = useT();
    if (!loaded && error) return <StateView state="error" what={nameOf(t, noun)} error={error} onRetry={refetch} />;
    if (loaded && list.rows.length === 0) {
        if (noMatch) return noMatch;
        return (
            <StateView
                state="no-match"
                what={nameOf(t, noun)}
                description={of ? t("common:table.noneFits", { all: counted(t, noun, of) }) : undefined}
                onClear={list.state.clear}
            />
        );
    }
    if (!phone) return <WideTable {...list} />;
    return loaded ? <StackedRows {...list} /> : <StackedSkeleton id={list.id} />;
}


interface Counted {
    all: readonly unknown[] | null;
    total?: number;
    /** total is only as far as the server counted. */
    capped?: boolean;
    /** How many there are without search and filters. */
    of?: number;
    error: unknown;
    more: unknown;
}

function countLabel(
    t: T,
    noun: Noun,
    { all, total, of, error, more, capped }: Counted,
    active: boolean,
) {
    if (!all) return error ? null : t("common:state.loading", { what: spaced(nameOf(t, noun)) });
    const orMore = (n: number) => counted(t, noun, 2, `${written(n)}+`);
    if (total === undefined) return more ? orMore(all.length) : counted(t, noun, all.length);
    if (capped) return orMore(total);
    return active && of !== undefined
        ? t("common:table.someOf", { some: written(total), all: counted(t, noun, of) })
        : counted(t, noun, total);
}

// useRows is what the two modes differ in: where the rows come from and
// who sorts and filters them.
function useRows<T extends object>(props: DataTableProps<T>) {
    const t = useT();
    const { id, state, rowID } = props;
    const columns: readonly Column<T>[] = props.columns;
    const complete = props.mode === "complete";
    const all: readonly T[] | null = (complete ? props.rows : props.page.items) ?? null;
    const byID = useMemo(() => new Map<string, Column<T>>(columns.map((c) => [c.id, c])), [columns]);
    const defs = useMemo(() => columns.map(columnDef), [columns]);

    const [stored, setStored] = usePreference("ui.tables.columns");
    const chosen = stored[id];
    const visibility = useMemo(
        () => Object.fromEntries(columns.map((c) => [c.id, c.primary || c.actions || (chosen?.[c.id] ?? !c.hidden)])),
        [columns, chosen],
    );
    const shownColumns = useMemo(() => columns.filter((c) => visibility[c.id]), [columns, visibility]);
    const { filters: on, sort } = state;
    const columnFilters = useMemo(
        () => Object.entries(on).flatMap(([col, value]) => (value.length > 0 ? [{ id: col, value }] : [])),
        [on],
    );
    // searchFn keeps a row whose text in this column has the search in it.
    const searchFn = useCallback(
        (row: { original: T }, col: string, q: string) => {
            const c = byID.get(col);
            return !!c && "search" in c && !!c.search?.(row.original)?.toLowerCase().includes(q);
        },
        [byID],
    );
    const sorting = useMemo(() => (sort && byID.has(sort.id) ? [sort] : []), [sort, byID]);

    // useTable returns new functions each call, which React Compiler
    // cannot memoise; a property of the library.
    // oxlint-disable-next-line react/incompatible-library
    const table = useTable({
        features,
        data: all ?? (NO_ROWS as readonly T[]),
        columns: defs,
        getRowId: rowID,
        state: { sorting, columnFilters, columnVisibility: visibility, globalFilter: state.q.trim().toLowerCase() },
        manualSorting: !complete,
        manualFiltering: !complete,
        globalFilterFn: searchFn,
    });
    const rows = table.getRowModel().rows.map((r) => r.original);
    const shown = useShowMore(rows, state.key);
    const filters = useMemo(() => columns.flatMap((c) => filterOf(c, all) ?? []), [columns, all]);

    const common = {
        all,
        rows,
        columns: shownColumns,
        filters,
        visibility: {
            shown: visibility,
            show: (col: string, visible: boolean) => setStored({ ...stored, [id]: { ...chosen, [col]: visible } }),
        },
    };
    if (props.mode === "complete") {
        return {
            ...common,
            visible: shown.visible,
            total: rows.length,
            of: all?.length,
            error: props.error,
            refetch: props.refetch,
            // Every row is here, so a selected row that is not is gone.
            settled: true,
            stale: false,
            beyond: {},
            more: shown.remaining > 0 && {
                loading: false,
                load: shown.more,
                label: t("common:table.showMore", { n: shown.remaining }),
            },
        };
    }
    const { page, total, totalCapped, totalUnfiltered, loadAll } = props;
    return {
        ...common,
        visible: rows,
        total,
        capped: totalCapped,
        of: totalUnfiltered,
        error: page.error,
        refetch: page.refetch,
        settled: !page.hasMore && !page.isPlaceholderData,
        stale: page.isPlaceholderData,
        beyond: { total, loadAll },
        more: page.hasMore && !page.isPlaceholderData && { loading: page.loadingMore, load: page.loadMore, label: undefined },
    };
}

const NO_ROWS: readonly never[] = [];

type Def<T extends object> = ColumnDef<typeof features, T>;

function columnDef<T extends object>(c: Column<T>): Def<T> {
    const { sort, filter } = c;
    return {
        id: c.id,
        header: c.header,
        accessorFn: (row) => (typeof sort === "function" ? sort(row) : undefined),
        enableSorting: !!sort,
        sortUndefined: "last",
        sortFn: (a, b) => (typeof sort === "function" ? compare(sort(a.original), sort(b.original)) : 0),
        filterFn: (row, _id, on: readonly string[]) =>
            !!filter && "values" in filter && filter.values(row.original).some((v) => on.includes(v)),
        enableGlobalFilter: "search" in c,
    };
}

function compare(a: string | number | undefined, b: string | number | undefined): number {
    if (typeof a === "number" && typeof b === "number") return a - b;
    return byText(String(a), String(b));
}

// filterOf is what the toolbar offers to filter a column by. With every
// row here the values are counted; else the page got them from the server.
function filterOf<T>(c: Column<T>, rows: readonly T[] | null): TableFilter | undefined {
    if (!c.filter) return undefined;
    const look = { ...c.filter, id: c.id, label: c.header };
    if (!("values" in c.filter)) return look;
    const { values, label } = c.filter;
    const counts = new Map<string, number>();
    for (const row of rows ?? []) for (const v of values(row)) counts.set(v, (counts.get(v) ?? 0) + 1);
    const options = [...counts].map(([value, count]) => ({ value, label: label?.(value), count }));
    return { ...look, options: options.sort((a, b) => compare(a.label ?? a.value, b.label ?? b.value)) };
}

interface Selected<T> {
    rows: T[];
    has: (row: T) => boolean;
    toggle: (row: T) => void;
    set: (rows: readonly T[]) => void;
}

// useSelection keeps the selected rows themselves, so they stay selected
// while more pages load, and drops them when the search or a filter
// changes: nothing out of view is ever acted on. whole is the list once
// all of it is here; a selected row that left it is dropped too.
function useSelection<T>(key: string, rowID: (row: T) => string, whole: readonly T[] | null): Selected<T> {
    const [state, setState] = useState<{ key: string; rows: ReadonlyMap<string, T> }>({ key, rows: new Map() });
    const rows = useMemo(() => {
        const picked = state.key === key ? state.rows : new Map<string, T>();
        if (!whole || picked.size === 0) return picked;
        return new Map(whole.flatMap((r) => (picked.has(rowID(r)) ? [[rowID(r), r] as const] : [])));
    }, [state, key, whole, rowID]);
    const set = (next: ReadonlyMap<string, T>) => setState({ key, rows: next });
    return {
        rows: [...rows.values()],
        has: (row) => rows.has(rowID(row)),
        toggle: (row) => {
            const next = new Map(rows);
            if (!next.delete(rowID(row))) next.set(rowID(row), row);
            set(next);
        },
        set: (list) => set(new Map(list.map((r) => [rowID(r), r]))),
    };
}

// SelectionBar takes the toolbar's place while rows are selected. It says
// how many are, and "all" is offered only where every matching row can
// really be loaded.
function SelectionBar<T>({
    noun,
    selection,
    selected,
    rows,
    total,
    loadAll,
}: {
    noun: Noun;
    selection: TableSelection<T>;
    selected: Selected<T>;
    rows: readonly T[];
    total?: number;
    loadAll?: () => Promise<T[]>;
}) {
    const t = useT();
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<unknown>(null);
    const n = selected.rows.length;
    const offerAll = loadAll && total !== undefined && n < total && rows.every(selected.has);
    const selectAll = async () => {
        setLoading(true);
        setError(null);
        try {
            selected.set(await loadAll!());
        } catch (e) {
            setError(e);
        } finally {
            setLoading(false);
        }
    };
    return (
        <div className="grid gap-2">
            <div
                role="group"
                aria-label={t("common:table.selection", { what: nameOf(t, noun) })}
                data-testid="selection-bar"
                className="flex min-h-8 flex-wrap items-center gap-2"
            >
                <span aria-live="polite" className="mr-2 text-sm font-semibold tabular-nums">
                    {t("common:table.selected", { n: written(n) })}
                </span>
                {offerAll && (
                    <Button size="sm" variant="ghost" loading={loading} onClick={() => void selectAll()}>
                        {t("common:table.selectAll", { all: counted(t, noun, total) })}
                    </Button>
                )}
                {selection.actions(selected.rows)}
                <Button size="sm" variant="ghost" className="text-text-secondary" onClick={() => selected.set([])}>
                    {t("common:table.clearSelection")}
                </Button>
            </div>
            <InlineError error={error} what={t("common:table.notAllLoaded", { what: spaced(nameOf(t, noun, 1)) })} />
        </div>
    );
}

// Box is the table's border. It clips without being a scroller, so the
// header can stick to the page's.
function Box({ busy = false, children }: { busy?: boolean; children: ReactNode }) {
    return (
        <div
            aria-busy={busy}
            className={cn(
                "overflow-clip rounded-lg border border-border transition-opacity",
                busy && "pointer-events-none opacity-60",
            )}
        >
            {children}
        </div>
    );
}

interface ListProps<T> {
    id: string;
    state: TableState;
    columns: readonly Column<T>[];
    rows: readonly T[];
    rowID: (row: T) => string;
    rowHref?: (row: T) => string;
    detail?: (row: T) => ReactNode;
    group?: (row: T) => string;
    selection?: TableSelection<T>;
    selected: Selected<T>;
    dense: boolean;
}

function WideTable<T>(props: ListProps<T>) {
    const t = useT();
    const { id, state, columns, rows, rowID, detail, selection, selected, dense } = props;
    const of = useRowProps(props);
    const lines = linesOf(props, of.opened);
    const window = useRowWindow(lines.keys, dense ? 41 : 49, state.key);
    const keep = useKeepRow(id, rows, window.body);
    const keys = useTableKeys(props, of.open, window.draw);
    const { ref, overflows, width: room } = useOverflows();
    const width = columns.length + (selection ? 1 : 0) + (detail ? 1 : 0);
    const { header, widths } = useSteadyColumns(window.on, `${room} ${dense} ${columns.map((c) => c.id).join()}`);
    const pad = PAD;
    const loading = rows.length === 0;
    return (
        <div ref={ref}>
            <Table
                containerClassName={overflows ? "max-h-[80dvh] overflow-auto" : "overflow-visible"}
                aria-busy={loading}
                aria-rowcount={window.on ? lines.keys.length + 1 : undefined}
            >
                {widths && (
                    <colgroup>
                        {widths.map((w, i) => (
                            <col key={i} style={{ width: w }} />
                        ))}
                    </colgroup>
                )}
                <StickyTableHeader>
                    <TableRow ref={header} className="hover:bg-transparent">
                        {selection && (
                            <TableHead className={cn("h-9 w-10", pad)}>
                                <SelectLoaded rows={rows} selected={selected} />
                            </TableHead>
                        )}
                        {detail && (
                            <TableHead className={cn("h-9 w-8", pad)}>
                                <span className="sr-only">{t("common:table.details")}</span>
                            </TableHead>
                        )}
                        {columns.map((c) => (
                            <HeaderCell key={c.id} column={c} state={state} className={cn("h-9 text-xs", pad)} />
                        ))}
                    </TableRow>
                </StickyTableHeader>
                <TableBody
                    ref={keep.ref}
                    onFocus={(e) => {
                        window.onUse(e);
                        keep.onFocus(e);
                        keys.onFocus(e);
                    }}
                    onKeyDown={keys.onKeyDown}
                    onPointerDown={window.onUse}
                >
                    {loading && <SkeletonRows id={id} columns={width} />}
                    {window.lines.map((l) => {
                        if ("gap" in l) return <tr key={`gap ${l.before}`} aria-hidden style={{ height: l.gap }} />;
                        const { kind, row, heading } = lines.at(l.index);
                        const key = lines.keys[l.index];
                        const place = window.on
                            ? { ref: window.measure, "data-index": l.index, "aria-rowindex": l.index + 2 }
                            : undefined;
                        if (kind === "heading") {
                            return (
                                <TableRow key={key} {...place} className="hover:bg-transparent">
                                    <TableHead scope="rowgroup" colSpan={width} className={cn("h-9 bg-surface text-xs", pad)}>
                                        {heading}
                                    </TableHead>
                                </TableRow>
                            );
                        }
                        if (kind === "detail") {
                            return (
                                <TableRow key={key} {...place} className="hover:bg-transparent">
                                    <TableCell colSpan={width} className="p-4 whitespace-normal">
                                        <InRow value={rowID(row)}>{detail?.(row)}</InRow>
                                    </TableCell>
                                </TableRow>
                            );
                        }
                        return (
                            <WideRow
                                key={key}
                                {...of.row(row)}
                                columns={columns}
                                dense={dense}
                                tabStop={rowID(row) === keys.stop}
                                index={place && l.index}
                                measure={place && window.measure}
                            />
                        );
                    })}
                </TableBody>
            </Table>
        </div>
    );
}

// useTableKeys leaves out a table that is only read: Tab need not stop there.
function useTableKeys<T>(props: ListProps<T>, open: (row: T) => void, draw: (row: string) => void) {
    const { columns, rows, rowID, rowHref, detail, selection, selected } = props;
    const opens = !!(rowHref || detail);
    return useRowKeys({
        rows,
        rowID,
        on: opens || !!selection || columns.some((c) => c.actions),
        open: opens ? open : undefined,
        select: selection && selected.toggle,
        draw,
    });
}

interface Line<T> {
    kind: "heading" | "row" | "detail";
    row: T;
    heading?: string;
}

// linesOf is the rows with what stands between them: the heading of each
// group above its first row, and an opened detail below its row.
function linesOf<T>({ rows, rowID, group }: Pick<ListProps<T>, "rows" | "rowID" | "group">, opened?: (row: T) => boolean) {
    const lines: Line<T>[] = [];
    const keys: string[] = [];
    const add = (key: string, line: Line<T>) => {
        lines.push(line);
        keys.push(key);
    };
    let before: string | undefined;
    rows.forEach((row, i) => {
        const id = rowID(row);
        const heading = group?.(row);
        if (group && (i === 0 || heading !== before)) add(`heading ${id}`, { kind: "heading", row, heading });
        before = heading;
        add(id, { kind: "row", row });
        if (opened?.(row)) add(`detail ${id}`, { kind: "detail", row });
    });
    return { keys, at: (i: number) => nth(lines, i) };
}

// useSteadyColumns keeps the columns as wide as they were while only the
// rows in view are drawn: they would change with every row that comes and
// goes. A longer value still widens its column. A new layout starts anew.
function useSteadyColumns(on: boolean, layout: string) {
    const header = useRef<HTMLTableRowElement>(null);
    const [kept, setKept] = useState<{ layout: string; widths: readonly number[] }>();
    const widths = on && kept?.layout === layout ? kept.widths : undefined;
    // It settles: only a column that grew sets the widths again.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
    useLayoutEffect(() => {
        if (!on || !header.current) return;
        const now = [...header.current.cells].map((c) => c.getBoundingClientRect().width);
        if (!widths || now.some((w, i) => w > (widths[i] ?? 0) + 1)) setKept({ layout, widths: now });
    });
    return { header, widths };
}

const PAD = "px-3 first:pl-4 last:pr-4";

/** What a row is drawn from, apart from the columns. */
interface RowProps<T> {
    id: string;
    row: T;
    href?: string;
    /** What its checkbox selects; without one there is no checkbox. */
    label?: string;
    selected: boolean;
    /** It has something to open beneath itself, and that is open. */
    hasDetail: boolean;
    opened: boolean;
    act: RefObject<RowActions<T>>;
}

/** Its place in a list of which only some rows are drawn. */
interface Placed {
    index?: number;
    measure?: (line: HTMLElement | null) => void;
}

interface RowActions<T> {
    select: (row: T) => void;
    toggle: (row: T) => void;
    click: (e: MouseEvent<HTMLElement>, row: T) => void;
}

// useRowProps gives each row props that stay the same until something about
// that row changes. The pages pass new functions on every render, so a row
// gets what they return, and what it does goes through a ref.
function useRowProps<T>({ rowHref, detail, selection, selected, rowID }: ListProps<T>) {
    const { opened, toggle, open, click } = useOpenRow({ rowID, rowHref, detail });
    const actions: RowActions<T> = { select: selected.toggle, toggle, click };
    const act = useRef(actions);
    useLayoutEffect(() => {
        act.current = actions;
    });
    return {
        opened,
        open,
        row: (row: T): RowProps<T> => ({
            id: rowID(row),
            row,
            href: rowHref?.(row),
            label: selection?.label(row),
            selected: selected.has(row),
            hasDetail: !!detail,
            opened: opened(row),
            act,
        }),
    };
}

type WideRowProps<T> = RowProps<T> & Placed & { columns: readonly Column<T>[]; dense: boolean; tabStop: boolean };

const WideRow = memo(function WideRow<T>({
    row,
    columns,
    dense,
    tabStop,
    index,
    measure,
    ...of
}: WideRowProps<T>) {
    return (
        <TableRow
            ref={measure}
            data-index={index}
            aria-rowindex={index === undefined ? undefined : index + 2}
            data-state={of.selected ? "selected" : undefined}
            {...rowKeyProps(of.id, tabStop)}
            className={cn(KEY_ROW, (of.href !== undefined || of.hasDetail) && "cursor-pointer")}
            onClick={(e) => of.act.current.click(e, row)}
        >
            {of.label !== undefined && (
                <TableCell className={PAD}>
                    <SelectRow label={of.label} selected={of.selected} onToggle={() => of.act.current.select(row)} />
                </TableCell>
            )}
            {of.hasDetail && (
                <TableCell className={cn("pr-0", PAD)}>
                    <DetailButton open={of.opened} onClick={() => of.act.current.toggle(row)} />
                </TableCell>
            )}
            {columns.map((c) => (
                <TableCell
                    key={c.id}
                    // Keeps two lines off the borders. More would
                    // make a row with a button higher than the rest.
                    className={cn(dense ? "h-10 py-[3px]" : "h-12 py-[7px]", PAD, c.align && "text-right", c.className)}
                >
                    <Cell column={c} row={row} href={of.href} />
                </TableCell>
            ))}
        </TableRow>
    );
}) as <T>(props: WideRowProps<T>) => ReactNode;

// useOverflows says whether the table inside ref is wider than it. Only
// then does the table scroll by itself; else its header sticks to the
// page, which a scroller in between would prevent. width is ref's.
function useOverflows() {
    const [overflows, setOverflows] = useState(false);
    const [width, setWidth] = useState(0);
    const ref = useCallback((box: HTMLDivElement | null) => {
        const table = box?.querySelector("table");
        if (!box || !table) return;
        const watch = new ResizeObserver(() => {
            setOverflows(table.offsetWidth > box.clientWidth);
            setWidth(box.clientWidth);
        });
        watch.observe(box);
        watch.observe(table);
        return () => watch.disconnect();
    }, []);
    return { ref, overflows, width };
}

// useOpenRow opens a row's page, or its detail, also from a click anywhere
// on it. Screen readers have the link in the primary column, or the
// detail's button.
function useOpenRow<T>({ rowID, rowHref, detail }: Pick<ListProps<T>, "rowID" | "rowHref" | "detail">) {
    const navigate = useNavigate();
    const [shown, setShown] = useState<readonly string[]>([]);
    const toggle = (row: T) => {
        const id = rowID(row);
        // Its details close with what is typed in them.
        const typed = shown.includes(id) ? unsavedNow().filter((u) => u.row === id) : [];
        discardFirst(typed, () => setShown((now) => toggled(now, id)));
    };
    const open = (row: T) => {
        if (rowHref) void navigate(rowHref(row));
        else toggle(row);
    };
    const click = (e: MouseEvent<HTMLElement>, row: T) => {
        const target = e.target as Element;
        if (!(rowHref || detail) || !e.currentTarget.contains(target)) return;
        if (target.closest("a, button, input, textarea, label") || window.getSelection()?.toString()) return;
        open(row);
    };
    return { opened: (row: T) => shown.includes(rowID(row)), toggle, open, click };
}

function DetailButton({ open, onClick }: { open: boolean; onClick: () => void }) {
    const t = useT();
    return (
        <Button size="icon-xs" variant="ghost" aria-label={t("common:table.details")} aria-expanded={open} onClick={onClick}>
            <ChevronRight className={cn("transition-transform", open && "rotate-90")} />
        </Button>
    );
}

const ARIA_SORT: Record<SortDirection, "ascending" | "descending"> = { asc: "ascending", desc: "descending" };

function HeaderCell<T>({ column, state, className }: { column: Column<T>; state: TableState; className: string }) {
    if (column.actions) {
        return (
            <TableHead className={cn("w-0", className)}>
                <span className="sr-only">{column.header}</span>
            </TableHead>
        );
    }
    if (!column.sort) return <TableHead className={cn("text-text-secondary", className, column.align && "text-right")}>{column.header}</TableHead>;
    const dir = state.sort?.id === column.id ? (state.sort.desc ? "desc" : "asc") : undefined;
    const Icon = dir ? (dir === "asc" ? ArrowUp : ArrowDown) : ChevronsUpDown;
    return (
        <TableHead aria-sort={dir ? ARIA_SORT[dir] : "none"} className={className}>
            <Button
                variant="ghost"
                size="xs"
                className={cn("-ml-2", !dir && "text-text-secondary")}
                onClick={() => state.setSort({ id: column.id, desc: dir === "asc" })}
            >
                {column.header}
                <Icon className={cn(!dir && "opacity-60")} />
            </Button>
        </TableHead>
    );
}

function Cell<T>({ column, row, href }: { column: Column<T>; row: T; href?: string }) {
    const content = column.cell(row);
    if (!column.primary || href === undefined) return content;
    return (
        <Link to={href} className="font-medium text-text-primary hover:underline">
            {content}
        </Link>
    );
}

// SelectLoaded selects the rows loaded so far; the bar then counts them
// and offers the rest.
function SelectLoaded<T>({ rows, selected }: { rows: readonly T[]; selected: Selected<T> }) {
    const t = useT();
    const all = rows.length > 0 && rows.every(selected.has);
    return (
        <Checkbox
            aria-label={t("common:table.selectLoaded")}
            disabled={rows.length === 0}
            checked={all || (selected.rows.length > 0 && "indeterminate")}
            onCheckedChange={() => selected.set(all ? [] : rows)}
        />
    );
}

function SelectRow({ label, selected, onToggle }: { label: string; selected: boolean; onToggle: () => void }) {
    const t = useT();
    return <Checkbox aria-label={t("common:table.selectRow", { row: spaced(label) })} checked={selected} onCheckedChange={onToggle} />;
}

// SkeletonRows stand under the real header, so loaded rows only replace
// them. Test id: "<table id>-row-skeleton".
function SkeletonRows({ id, columns }: { id: string; columns: number }) {
    return Array.from({ length: 10 }, (_, i) => (
        <TableRow key={i} data-testid={`${id}-row-skeleton`}>
            {Array.from({ length: columns }, (__, j) => (
                <TableCell key={j} className="h-10 px-3 py-0 first:pl-4 last:pr-4">
                    <Skeleton className="h-3 w-4/5 min-w-4" />
                </TableCell>
            ))}
        </TableRow>
    ));
}

function StackedSkeleton({ id }: { id: string }) {
    return (
        <div aria-busy="true">
            {Array.from({ length: 6 }, (_, i) => (
                <div key={i} data-testid={`${id}-row-skeleton`} className="grid gap-3 border-b border-border p-4 last:border-0">
                    <Skeleton className="h-3 w-2/5" />
                    <Skeleton className="h-3 w-3/5" />
                </div>
            ))}
        </div>
    );
}

// StackedRows is the table on a phone: the primary column with the ones
// that have a place in a stacked row, whatever columns are chosen.
function StackedRows<T>(props: ListProps<T>) {
    const of = useRowProps(props);
    // An opened detail is part of its row here.
    const lines = linesOf(props);
    const window = useRowWindow(lines.keys, 69, props.state.key);
    return (
        <ul ref={window.body} onFocus={window.onUse} onPointerDown={window.onUse}>
            {window.lines.map((l) => {
                if ("gap" in l) return <li key={`gap ${l.before}`} aria-hidden style={{ height: l.gap }} />;
                const { kind, row, heading } = lines.at(l.index);
                const key = lines.keys[l.index];
                const place = window.on ? { index: l.index, measure: window.measure } : undefined;
                if (kind === "heading") {
                    return (
                        <li
                            key={key}
                            ref={place?.measure}
                            data-index={place?.index}
                            className="border-b border-border bg-surface px-4 py-2 text-xs font-medium"
                        >
                            {heading}
                        </li>
                    );
                }
                return (
                    <StackedRow
                        key={key}
                        {...of.row(row)}
                        {...place}
                        columns={props.columns}
                        total={place && lines.keys.length}
                        detail={of.opened(row) ? props.detail?.(row) : undefined}
                    />
                );
            })}
        </ul>
    );
}

type StackedRowProps<T> = RowProps<T> &
    Placed & { columns: readonly Column<T>[]; detail?: ReactNode; total?: number };

const StackedRow = memo(function StackedRow<T>({ columns, detail, index, measure, total, ...of }: StackedRowProps<T>) {
    const { row, act } = of;
    return (
        <li
            ref={measure}
            data-index={index}
            aria-posinset={index === undefined ? undefined : index + 1}
            aria-setsize={total}
            data-state={of.selected ? "selected" : undefined}
            className="flex gap-4 border-b border-border px-4 py-3 text-sm last:border-0 data-[state=selected]:bg-muted"
            onClick={(e) => act.current.click(e, row)}
        >
            {of.label !== undefined && (
                <div className="pt-0.5">
                    <SelectRow label={of.label} selected={of.selected} onToggle={() => act.current.select(row)} />
                </div>
            )}
            <StackedCells id={of.id} row={row} columns={columns} href={of.href} detail={detail} />
            {of.hasDetail && <DetailButton open={of.opened} onClick={() => act.current.toggle(row)} />}
        </li>
    );
}) as <T>(props: StackedRowProps<T>) => ReactNode;

function StackedCells<T>({
    id,
    row,
    columns,
    href,
    detail,
}: Pick<StackedRowProps<T>, "id" | "row" | "href" | "detail"> & { columns: readonly Column<T>[] }) {
    const at = (place: BaseColumn<T>["phone"] | "primary") =>
        columns.filter((c) => (c.primary ? "primary" : c.phone) === place);
    const cell = (c: Column<T>) => <Cell column={c} row={row} href={href} />;
    const inline = (c: Column<T>) => (
        <span key={c.id} className={c.className}>
            {cell(c)}
        </span>
    );
    return (
        <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-1">
            <div className="flex min-w-0 items-center justify-between gap-3">
                <div className="min-w-0 truncate">{at("primary").map(inline)}</div>
                <div className="shrink-0">{at("beside").map(inline)}</div>
            </div>
            <div className="flex min-w-0 items-center justify-between gap-3">
                <div className="min-w-0 truncate text-text-secondary">{at("left").map(inline)}</div>
                <div className="shrink-0">{at("right").map(inline)}</div>
            </div>
            {at("below").map((c) => (
                <div key={c.id} className={cn(c.className, "min-w-0 wrap-anywhere empty:hidden")}>
                    {cell(c)}
                </div>
            ))}
            {detail && <InRow value={id}><div className="cursor-auto py-2">{detail}</div></InRow>}
        </div>
    );
}
