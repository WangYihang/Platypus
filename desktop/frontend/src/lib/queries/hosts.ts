import { useQuery } from "@tanstack/react-query";

import {
    type Host,
    type HostQuery,
    listHostFilters,
    listHostPage,
    listHosts,
    listPendingApprovals,
    pendingApprovalCount,
} from "../api";
import { usePagedList } from "./paged";
import { qk } from "../queryKeys";
import { hostPending } from "../time";

// pendingFirst puts the hosts waiting for approval at the top, the
// server's order otherwise. Module scope, so react-query reuses the
// result while the list is unchanged.
function pendingFirst(hosts: Host[]): Host[] {
    if (!hosts.some(hostPending)) return hosts;
    return [...hosts.filter(hostPending), ...hosts.filter((h) => !hostPending(h))];
}

/**
 * The project's host list, hosts waiting for approval first.
 *
 * This exact query — `qk.hosts(id)` paired with `() => listHosts(id)` —
 * was written out in seven components, and two more hand-rolled it as
 * an effect with a cancelled flag and a catch that swallowed the
 * failure into an empty list. Nine call sites, one fetch.
 *
 * Repeating a query declaration is not free: the key and the function
 * have to agree for the cache to work at all, and nothing checks that
 * they do. A component that keys on qk.hosts(id) but fetches something
 * slightly different, or vice versa, gets a cache that silently serves
 * the wrong rows.
 */
export function useProjectHosts(
    projectID: string | undefined,
    opts: { enabled?: boolean; refetchInterval?: number } = {},
) {
    const { enabled = true, refetchInterval } = opts;
    return useQuery({
        // The key still says "" when there is no project so the shape
        // stays stable, but `enabled` keeps the fetch from running.
        queryKey: qk.hosts(projectID ?? ""),
        queryFn: () => listHosts(projectID as string),
        select: pendingFirst,
        enabled: enabled && !!projectID,
        refetchInterval,
    });
}

/** The list, defaulted — for the many call sites that only want rows. */
export function useProjectHostList(
    projectID: string | undefined,
    opts: { enabled?: boolean; refetchInterval?: number } = {},
): Host[] {
    return useProjectHosts(projectID, opts).data ?? [];
}

/** The hosts matching query, page by page. Unlike useProjectHosts this
 *  never reads the whole list. */
export function useHostPages(projectID: string, query: HostQuery, refetchInterval?: number) {
    return usePagedList(qk.hostPages(projectID, query), (cursor) => listHostPage(projectID, query, cursor), {
        keepPrevious: true,
        refetchInterval,
    });
}

/** What the host list can be filtered by, with counts. */
export function useHostFilters(projectID: string, refetchInterval?: number) {
    return useQuery({
        queryKey: qk.hostFilters(projectID),
        queryFn: () => listHostFilters(projectID),
        refetchInterval,
    });
}

/** The hosts waiting for approval, oldest first. */
export function usePendingHosts(projectID: string, refetchInterval?: number) {
    return useQuery({
        queryKey: qk.pendingHosts(projectID),
        queryFn: () => listPendingApprovals(projectID),
        refetchInterval,
    });
}

/** How many hosts wait for approval. Every role may read it. */
export function usePendingHostCount(projectID: string | undefined): number {
    const { data } = useQuery({
        queryKey: qk.pendingHostsCount(projectID ?? ""),
        queryFn: () => pendingApprovalCount(projectID as string),
        enabled: !!projectID,
        refetchInterval: 10_000,
    });
    return data ?? 0;
}
