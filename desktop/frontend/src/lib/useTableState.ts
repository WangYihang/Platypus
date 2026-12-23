import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";

import { useOnValueChange } from "./useOnValueChange";

export interface TableSort {
    id: string;
    desc: boolean;
}

export interface TableState<F extends string = string> {
    /** What the search box shows. */
    text: string;
    setText: (text: string) => void;
    /** The search in force: text, once typing pauses. */
    q: string;
    filters: Readonly<Record<F, readonly string[]>>;
    setFilter(this: void, id: F, values: readonly string[]): void;
    toggleFilter(this: void, id: F, value: string): void;
    /** Undefined: the order the rows come in. */
    sort: TableSort | undefined;
    setSort: (sort: TableSort) => void;
    /** A search or filter is on. */
    active: boolean;
    /** Ends the search and every filter; the order stays. */
    clear: () => void;
    /** Changes with the search and the filters, not with the order. */
    key: string;
}

const SEARCH_PAUSE_MS = 250;

function changed(params: URLSearchParams, change: (p: URLSearchParams) => void): URLSearchParams {
    const next = new URLSearchParams(params);
    change(next);
    return next;
}

/** The order in force: what the URL asks for if a column has it, as one
 *  from an edited link may not, else fallback. */
export function sortOf<S extends TableSort | undefined>(
    { sort }: Pick<TableState, "sort">,
    columns: readonly { id: string; sort?: unknown }[],
    fallback: S,
): TableSort | S {
    return sort && columns.some((c) => c.sort && c.id === sort.id) ? sort : fallback;
}

/** values with value added, or without it where it was among them. */
export const toggled = (values: readonly string[], value: string): readonly string[] =>
    values.includes(value) ? values.filter((v) => v !== value) : [...values, value];

const nothing = () => undefined;

/** The state of a table too small for a search, filters or an order: it
 *  keeps nothing in the URL. */
export const FIXED_TABLE: TableState = {
    text: "",
    setText: nothing,
    q: "",
    filters: {},
    setFilter: nothing,
    toggleFilter: nothing,
    sort: undefined,
    setSort: nothing,
    active: false,
    clear: nothing,
    key: "",
};

/** The search, filters and order that a URL asks for. */
export function tableOf<F extends string>(
    params: URLSearchParams,
    filterIDs: readonly F[],
    defaultSort?: TableSort,
    searchParam = "q",
): Pick<TableState<F>, "q" | "sort"> & { filters: Record<F, string[]> } {
    const sortID = params.get("sort");
    return {
        q: params.get(searchParam) ?? "",
        filters: Object.fromEntries(filterIDs.map((id) => [id, params.getAll(id)])) as Record<F, string[]>,
        sort: sortID ? { id: sortID, desc: params.get("desc") === "true" } : defaultSort,
    };
}

/**
 * useTableState keeps a table's search, filters and order in the URL, so
 * a view can be linked and survives a reload: ?q=, one repeatable
 * parameter per filter named after its column, ?sort= and ?desc=true, as
 * the paged lists of the API take them. defaultSort is the order without
 * ?sort=. filterIDs and defaultSort must be constants. A second table on
 * a page names its search something else than q.
 */
export function useTableState<F extends string>(
    filterIDs: readonly F[],
    defaultSort?: TableSort,
    searchParam = "q",
): TableState<F> {
    const [params, setParams] = useSearchParams();
    const { q, filters, sort } = useMemo(
        () => tableOf(params, filterIDs, defaultSort, searchParam),
        [params, filterIDs, defaultSort, searchParam],
    );

    // The address as last written: the one drawn (params) can be older, and
    // written from that, a cleared filter came back.
    const address = useRef(params);
    useEffect(() => {
        address.current = params;
    }, [params]);
    const write = useCallback(
        (change: (p: URLSearchParams) => void) => {
            address.current = changed(address.current, change);
            setParams(address.current, { replace: true });
        },
        [setParams],
    );

    const [text, setText] = useState(q);
    // The last text this box put in the URL. When it comes back, the user
    // may have typed on; only another change of ?q= replaces the text.
    const [sent, setSent] = useState(q);
    useOnValueChange(q, (next) => next !== sent && setText(next));
    useEffect(() => {
        if (text === q) return;
        const id = window.setTimeout(() => {
            setSent(text);
            write((p) => (text ? p.set(searchParam, text) : p.delete(searchParam)));
        }, text ? SEARCH_PAUSE_MS : 0);
        return () => window.clearTimeout(id);
    }, [text, q, write, searchParam]);

    // Columns are built from these, so they change only with the URL.
    const inURL = useMemo(() => {
        const setFilter = (id: F, values: readonly string[]) =>
            write((p) => {
                p.delete(id);
                for (const v of values) p.append(id, v);
            });
        return {
            q,
            filters,
            sort,
            active: q.trim() !== "" || filterIDs.some((id) => filters[id].length > 0),
            key: JSON.stringify([q, ...filterIDs.map((id) => filters[id])]),
            setFilter,
            toggleFilter: (id: F, value: string) => setFilter(id, toggled(filters[id], value)),
            setSort: ({ id, desc }: TableSort) =>
                write((p) => {
                    p.delete("sort");
                    p.delete("desc");
                    if (id === defaultSort?.id && desc === defaultSort.desc) return;
                    p.set("sort", id);
                    if (desc) p.set("desc", "true");
                }),
            clear: () => {
                setText("");
                setSent("");
                write((p) => [searchParam, ...filterIDs].forEach((id) => p.delete(id)));
            },
        };
    }, [write, q, filters, sort, filterIDs, defaultSort, searchParam]);
    return { ...inURL, text, setText };
}
