import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { hashKey, keepPreviousData, useInfiniteQuery } from "@tanstack/react-query";
import { toast } from "sonner";

import type { Page } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { t } from "@/i18n";

declare const partial: unique symbol;

/**
 * PartialRows are the rows of the pages fetched so far. The mark keeps
 * them out of what needs a whole list, such as a DataTable in "complete"
 * mode: sorting or filtering them in the browser would leave out the
 * rows not loaded yet.
 */
export type PartialRows<T> = T[] & { readonly [partial]: true };

/** Every row there is: any array but PartialRows. */
export type CompleteRows<T> = readonly T[] & { readonly [partial]?: never };

/** What a list takes from usePagedList to show it. */
export type PagedList<T> = Pick<
    ReturnType<typeof usePagedList<T>>,
    "items" | "hasMore" | "loadMore" | "loadingMore" | "isPlaceholderData" | "error" | "isFetching"
> & { refetch: () => unknown };

/** What usePagedList asks for, so that it can be asked for earlier. */
export const pagedQuery = <T, P extends Page<T> = Page<T>>(
    queryKey: readonly unknown[],
    fetchPage: (cursor?: string) => Promise<P & Page<T>>,
) => ({
    queryKey,
    queryFn: ({ pageParam }: { pageParam: string | null }) => fetchPage(pageParam ?? undefined),
    initialPageParam: null as string | null,
    getNextPageParam: (last: P & Page<T>) => last.next_cursor || null,
});

/**
 * usePagedList reads a list page by page: the first on mount, the next on loadMore. items
 * are the rows so far, first is the first page.
 *
 * Invalidating queryKey asks for the shown pages again. With keepPrevious the old rows stay
 * until a new queryKey has its first page. With once, only a new queryKey, more pages or
 * refetch ask the server: for lists whose every read is audited.
 */
export function usePagedList<T, P extends Page<T> = Page<T>>(
    queryKey: readonly unknown[],
    fetchPage: (cursor?: string) => Promise<P & Page<T>>,
    opts: { enabled?: boolean; keepPrevious?: boolean; refetchInterval?: number | ((rows: readonly T[], first?: P) => number | undefined); once?: boolean } = {},
) {
    const query = useInfiniteQuery({
        ...pagedQuery(queryKey, fetchPage),
        enabled: opts.enabled ?? true,
        placeholderData: opts.keepPrevious ? keepPreviousData : undefined,
        refetchInterval: ({ state: { data } }) =>
            (typeof opts.refetchInterval === "function" ? opts.refetchInterval(data?.pages.flatMap((p) => p.items) ?? [], data?.pages[0] as P | undefined) : opts.refetchInterval) ?? false,
        ...(opts.once && { staleTime: Infinity, refetchOnWindowFocus: false, refetchOnReconnect: false }),
    });
    const items = useMemo(
        () => (query.data ? (query.data.pages.flatMap((p) => p.items) as PartialRows<T>) : null),
        [query.data],
    );
    const { hasNextPage, fetchNextPage } = query;
    const loaded = query.data?.pages.length ?? 0;
    const key = hashKey(queryKey);
    const shown = useRef(key);
    useEffect(() => {
        shown.current = key;
    }, [key]);
    const [asked, setAsked] = useState<string | null>(null);
    // A query has one fetch at a time, and a refresh (by a live event, say)
    // ends the one for the next page. So ask goes on until the page is
    // there, and lets a refresh that runs already end first.
    const ask = useCallback(async () => {
        if (!hasNextPage) return;
        setAsked(key);
        try {
            for (let more = true; more && shown.current === key; ) {
                const now = await fetchNextPage({ cancelRefetch: false });
                more = !now.isError && now.hasNextPage && now.data!.pages.length <= loaded;
            }
        } catch (e) {
            toast.error(t("common:loadMoreFailed", { error: humanizeError(e) }));
        } finally {
            setAsked((was) => (was === key ? null : was));
        }
    }, [hasNextPage, fetchNextPage, key, loaded]);
    const loadMore = useCallback((): void => void ask(), [ask]);
    return {
        ...query,
        items,
        first: query.data?.pages[0],
        hasMore: !!hasNextPage,
        loadingMore: query.isFetchingNextPage || asked === key,
        loadMore,
    };
}
