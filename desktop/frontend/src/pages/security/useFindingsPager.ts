import { useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { ListProjectFindingsOpts, ProjectFindingsPage, listProjectFindings } from "../../lib/api";
import { qk } from "../../lib/queryKeys";

// FINDINGS_PAGE_SIZES are the page sizes the findings table offers.
// The API serves at most 200 rows a page, so this stops short of the
// file browser's 500.
export const FINDINGS_PAGE_SIZES = [50, 100, 200] as const;
export type FindingsPageSize = (typeof FINDINGS_PAGE_SIZES)[number];

export type FindingsFilters = Omit<ListProjectFindingsOpts, "cursor" | "limit">;

export interface FindingsPager {
    page: ProjectFindingsPage | undefined;
    /** 1-based number of the page shown. */
    pageNumber: number;
    /** Page count, or null when the total is capped. */
    pageCount: number | null;
    total: number;
    totalCapped: boolean;
    pageSize: FindingsPageSize;
    canPrev: boolean;
    canNext: boolean;
    first: () => void;
    prev: () => void;
    next: () => void;
    setPageSize: (n: FindingsPageSize) => void;
    isFetching: boolean;
    error: unknown;
    refetch: () => void;
}

// useFindingsPager pages through the project's findings with previous
// and next over the keyset cursor API (#430). It keeps the cursors of
// the pages already visited as a stack: next pushes the shown page's
// next_cursor, previous pops. Changing a filter or the page size
// starts again at page 1. The total comes with the first page only, so
// that page stays loaded for it.
export function useFindingsPager(projectID: string, filters: FindingsFilters): FindingsPager {
    const [pageSize, setPageSize] = useState<FindingsPageSize>(FINDINGS_PAGE_SIZES[0]);
    const resetKey = JSON.stringify([projectID, filters, pageSize]);
    const [nav, setNav] = useState({ key: resetKey, cursors: [] as string[] });
    const cursors = nav.key === resetKey ? nav.cursors : [];
    const cursor = cursors.at(-1);
    const go = (next: string[]) => setNav({ key: resetKey, cursors: next });

    const base: ListProjectFindingsOpts = { ...filters, limit: pageSize };
    const firstQuery = useQuery({
        queryKey: qk.projectSecurityFindings(projectID, base),
        queryFn: () => listProjectFindings(projectID, base),
    });
    const laterQuery = useQuery({
        queryKey: qk.projectSecurityFindings(projectID, { ...base, cursor }),
        queryFn: () => listProjectFindings(projectID, { ...base, cursor }),
        enabled: cursor !== undefined,
        placeholderData: keepPreviousData,
    });
    const current = cursor === undefined ? firstQuery : laterQuery;
    // Until the next page arrives, keep showing the one it was
    // reached from rather than an empty table.
    const page = current.data ?? firstQuery.data;
    const settled = current.data !== undefined && !current.isPlaceholderData;

    const total = firstQuery.data?.total ?? 0;
    const totalCapped = firstQuery.data?.total_capped === true;
    const nextCursor = settled ? page?.next_cursor : undefined;
    return {
        page,
        pageNumber: cursors.length + 1,
        pageCount: totalCapped ? null : Math.max(1, Math.ceil(total / pageSize)),
        total,
        totalCapped,
        pageSize,
        canPrev: cursors.length > 0,
        canNext: !!nextCursor,
        first: () => go([]),
        prev: () => go(cursors.slice(0, -1)),
        next: () => {
            if (nextCursor) go([...cursors, nextCursor]);
        },
        setPageSize,
        isFetching: firstQuery.isFetching || laterQuery.isFetching,
        error: current.error ?? firstQuery.error,
        refetch: () => {
            void firstQuery.refetch();
            if (cursor !== undefined) void laterQuery.refetch();
        },
    };
}
