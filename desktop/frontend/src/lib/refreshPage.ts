import { useEffect, useRef } from "react";
import { type Query, type QueryClient, useIsFetching, useQueryClient } from "@tanstack/react-query";

/** A query with it is not the page's: refreshing leaves it alone, and it
 *  does not count for how old the page is. */
export const NOT_OF_PAGE = { page: false } as const;

/** A query with it loads again with the page, but does not count for how old
 *  the page is: nothing the user looks at comes from it. */
export const NO_AGE = { age: false } as const;

const ofPage = (query: Query) => query.isActive() && query.meta?.page !== false;

const before = new Set<() => void>();

/** useBeforeRefresh runs prepare each time the user refreshes the page,
 *  before its queries load again: to drop what they would answer from. */
export function useBeforeRefresh(prepare: () => void) {
    const latest = useRef(prepare);
    useEffect(() => {
        latest.current = prepare;
    }, [prepare]);
    useEffect(() => {
        const run = () => latest.current();
        before.add(run);
        return () => void before.delete(run);
    }, []);
}

/** refreshPage loads again whatever the open page shows, however fresh it
 *  is. What is loading already is not asked for twice. */
export function refreshPage(client: QueryClient): Promise<void> {
    before.forEach((prepare) => prepare());
    return client.refetchQueries({ type: "active", predicate: ofPage }, { cancelRefetch: false });
}

/** usePageLoad says whether anything of the page is loading, and since
 *  when all of it has been there: the time of its oldest answer. */
export function usePageLoad(): { loading: boolean; since: number | undefined } {
    const client = useQueryClient();
    const loading = useIsFetching({ predicate: ofPage }) > 0;
    const times = client
        .getQueryCache()
        .findAll({ type: "active", predicate: ofPage })
        .filter((q) => q.meta?.age !== false)
        .map((q) => q.state.dataUpdatedAt)
        .filter((at) => at > 0);
    return { loading, since: times.length > 0 ? Math.min(...times) : undefined };
}
