import { useCallback, useMemo } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { toast } from "sonner";

import type { Page } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";

/**
 * usePagedList reads a server-paged list (#518) page by page: the
 * first page on mount, the next one on loadMore. items are the rows of
 * every page fetched so far; hasMore says the server has another page.
 * first is the first page, for what comes with it.
 * Invalidating queryKey refetches the pages already shown.
 */
export function usePagedList<T, P extends Page<T> = Page<T>>(
    queryKey: readonly unknown[],
    fetchPage: (cursor?: string) => Promise<P & Page<T>>,
    opts: { enabled?: boolean } = {},
) {
    const query = useInfiniteQuery({
        queryKey,
        queryFn: ({ pageParam }) => fetchPage(pageParam ?? undefined),
        initialPageParam: null as string | null,
        getNextPageParam: (last) => last.next_cursor || null,
        enabled: opts.enabled ?? true,
    });
    const items = useMemo<T[] | null>(
        () => (query.data ? query.data.pages.flatMap((p) => p.items) : null),
        [query.data],
    );
    const { hasNextPage, fetchNextPage } = query;
    const loadMore = useCallback(() => {
        if (!hasNextPage) return;
        fetchNextPage().catch((e) => toast.error(`load more: ${humanizeError(e)}`));
    }, [hasNextPage, fetchNextPage]);
    return {
        ...query,
        items,
        first: query.data?.pages[0],
        hasMore: !!hasNextPage,
        loadingMore: query.isFetchingNextPage,
        loadMore,
    };
}
