import { type ReactNode, useMemo } from "react";

import DataTable, { type CompleteColumn, type DataTableProps } from "@/components/DataTable";
import type { CompleteRows, PartialRows } from "@/lib/queries/paged";
import { useShowMore } from "@/lib/queries/showMore";
import type { TableState } from "@/lib/useTableState";

/** What a host answered: rows, and how many it has if it left some out. */
export interface LiveRows<T> {
    rows: readonly T[];
    /** Set when rows are not all: how many there are, "unknown" if the
     *  host did not say. */
    of?: number | "unknown";
}

interface Props<T extends object>
    extends Pick<DataTableProps<T>, "id" | "noun" | "rowID" | "search" | "detail" | "toolbar" | "empty"> {
    state: TableState;
    columns: readonly CompleteColumn<T>[];
    data?: LiveRows<T>;
    query: { error: Error | null; refetch: () => unknown; isPlaceholderData: boolean; isFetching: boolean };
    /** While rows are not all, the columns the host itself sorts by. */
    hostSorts?: readonly string[];
    /** Says what a list with rows left out covers. */
    partNote: (data: LiveRows<T>) => ReactNode;
}

/**
 * LiveTable lists what a host answers in one go: processes, services,
 * connections. As a rule that is everything, and the browser searches,
 * filters and sorts it. Where the host cuts a very long answer, the table
 * does none of that: it would leave out what is missing without a word.
 */
export default function LiveTable<T extends object>(props: Props<T>) {
    const { columns, data, query, hostSorts = [], partNote, state, rowID: naturalID, ...rest } = props;
    const table = { ...rest, rowID: useRowIDs(data?.rows, naturalID) };
    const shown = useShowMore(data?.rows ?? [], state.key);
    if (data?.of === undefined) {
        return (
            <DataTable<T>
                {...table}
                mode="complete"
                state={state}
                columns={columns}
                rows={data?.rows as CompleteRows<T> | undefined}
                error={query.error}
                refetch={query.refetch}
            />
        );
    }
    return (
        <>
            <p role="status" className="text-sm text-warning">
                {partNote(data)}
            </p>
            <DataTable<T>
                {...table}
                mode="server"
                state={state}
                columns={columns.map((c) => ({
                    ...c,
                    filter: undefined,
                    sort: hostSorts.includes(c.id) ? true : undefined,
                }))}
                page={{
                    ...query,
                    items: shown.visible as PartialRows<T>,
                    hasMore: shown.remaining > 0,
                    loadMore: shown.more,
                    loadingMore: false,
                }}
                total={data.of === "unknown" ? data.rows.length : data.of}
                totalCapped={data.of === "unknown"}
            />
        </>
    );
}

// useRowIDs are what rows are called, numbered where a host has the same
// one twice, as with two firewall rules that are alike.
function useRowIDs<T extends object>(rows: readonly T[] | undefined, name: (row: T) => string) {
    return useMemo(() => {
        const times = new Map<string, number>();
        const ids = new Map<T, string>();
        for (const row of rows ?? []) {
            const id = name(row);
            const n = times.get(id) ?? 0;
            times.set(id, n + 1);
            ids.set(row, n === 0 ? id : `${id} #${n + 1}`);
        }
        return (row: T) => ids.get(row) ?? name(row);
        // rowID props are written inline; what they return does not change.
        // oxlint-disable-next-line react-hooks/exhaustive-deps
    }, [rows]);
}
