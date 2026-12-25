import { useEffect, useMemo } from "react";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation, useMatch } from "react-router-dom";

import type { FilterLook, FilterValues } from "@/components/DataTable";

import {
    type Host,
    type HostQuery,
    getHost,
    getHostSummary,
    listHostFilters,
    listHostPage,
    listHostPlaces,
    listPendingApprovals,
    pendingApprovalCount,
} from "../api";
import { hostName } from "../hostName";
import { pagedQuery, usePagedList } from "./paged";
import { qk } from "../queryKeys";
import { useDebouncedValue } from "../useDebouncedValue";
import { type TableSort, type TableState, tableOf } from "../useTableState";

/** The states of the hosts that are listed: those waiting for approval
 *  are in a band above the list. */
export const DECIDED = ["online", "offline", "rejected"];

// The filters and the orders of the host list: columns, and parameters of
// the hosts API.
export const HOST_FILTERS = ["status", "tag", "os", "agent", "machine_type", "machine"] as const;
type HostFilter = (typeof HOST_FILTERS)[number];
export const HOST_SORTS: readonly string[] = ["hostname", "os", "last_seen", "cpu", "memory"];
export const HOSTS_BY_NAME: TableSort = { id: "hostname", desc: false };

/** What the host list asks for with this search, filters and order. An
 *  edited link may ask for an order that no column has. */
export function hostListQuery({
    q,
    filters,
    sort,
}: Pick<TableState<HostFilter>, "q" | "filters" | "sort">): HostQuery {
    const by = sort && HOST_SORTS.includes(sort.id) ? sort : HOSTS_BY_NAME;
    return {
        ...filters,
        q: q.trim(),
        status: filters.status.length > 0 ? filters.status : DECIDED,
        sort: by.id,
        desc: by.desc,
    };
}

/** While hosts come back after a stop of the server: who does not is offline
 *  soon, and nothing else says so. */
export const WAITING_MS = 5_000;

const hostPages = (projectID: string, query: HostQuery) =>
    [qk.hostPages(projectID, query), (cursor?: string) => listHostPage(projectID, query, cursor)] as const;

/** useEarlyHostList asks for the host list while the code of its page is
 *  still on its way. The page then finds the same request, and makes none. */
export function useEarlyHostList(projectID: string | undefined) {
    const client = useQueryClient();
    const { search } = useLocation();
    const open = useMatch("/projects/:projectSlug/hosts") !== null;
    useEffect(() => {
        if (!open || !projectID) return;
        const query = hostListQuery(tableOf(new URLSearchParams(search), HOST_FILTERS, HOSTS_BY_NAME));
        void client.prefetchInfiniteQuery(pagedQuery(...hostPages(projectID, query)));
    }, [client, open, projectID, search]);
}

/** The hosts matching query, page by page. */
export function useHostPages(projectID: string, query: HostQuery, refetchInterval?: number) {
    return usePagedList(...hostPages(projectID, query), {
        keepPrevious: true,
        refetchInterval: (hosts) => (hosts.some((h) => h.waiting) ? WAITING_MS : refetchInterval),
    });
}

const oneHost = (projectID: string, hostID: string) => ({
    queryKey: qk.host(projectID, hostID),
    queryFn: () => getHost(projectID, hostID),
    enabled: projectID !== "" && hostID !== "",
});

/** One host; nothing is asked for while hostID is "". */
export function useHost(projectID: string, hostID: string) {
    return useQuery(oneHost(projectID, hostID));
}

/**
 * useHostFilter filters a list by one of the project's hosts, or with
 * several by any number of them. The server finds them as the user types.
 * on is what the filter is set to.
 */
export function useHostFilter(
    projectID: string,
    on: readonly string[],
    { several = false } = {},
): FilterLook & FilterValues {
    const chosen = useQueries({
        queries: (several ? on : on.slice(0, 1)).map((id) => oneHost(projectID, id)),
        combine: (results) => results.flatMap(({ data }) => (data ? [{ value: data.id, label: hostName(data) }] : [])),
    });
    return useMemo(
        () => ({
            single: !several,
            options: chosen,
            find: (q: string) => ({
                queryKey: qk.hostsNamed(projectID, q),
                queryFn: async () => {
                    const { items } = await listHostPage(projectID, { q, sort: "hostname" });
                    return items.map((h) => ({ value: h.id, label: hostName(h) }));
                },
            }),
        }),
        [projectID, chosen, several],
    );
}

/** The words of a search the server is asked for. */
const MAX_WORDS = 3;

/**
 * useHostSuggestions are hosts to pick from while text is typed: the first
 * page, and if there are more, the first page for every word, as in "web-01
 * logs" only one of them is of a host. more says that there are others.
 */
export function useHostSuggestions(projectID: string | undefined, text = "", enabled = true) {
    const typed = useDebouncedValue(text, 200).trim().toLowerCase();
    const words = [...new Set(typed.split(/\s+/))].filter(Boolean).slice(0, MAX_WORDS);
    const query = (q: string, on: boolean) => ({
        queryKey: qk.hostSuggestions(projectID ?? "", q),
        queryFn: () => listHostPage(projectID as string, { q, sort: "hostname" }),
        enabled: on && enabled && !!projectID,
    });
    const first = useQuery(query("", true));
    const more = !!first.data?.next_cursor;
    const found = useQueries({
        queries: words.map((w) => query(w, more)),
        combine: (results) => results.flatMap((r) => r.data?.items ?? []),
    });
    const hosts = useMemo(() => {
        const all = [...(first.data?.items ?? []), ...(more ? found : [])];
        return [...new Map(all.map((h) => [h.id, h])).values()];
    }, [first.data, more, found]);
    return { hosts, more };
}

const MAX_PROJECTS = 10;

/** Hosts that match a typed text, of the first projects, for a page outside of any. */
export function useHostsOfProjects(projects: readonly { id: string }[], text: string) {
    const q = useDebouncedValue(text, 200).trim().toLowerCase();
    return useQueries({
        queries: projects.slice(0, MAX_PROJECTS).map(({ id }) => ({
            queryKey: qk.hostSuggestions(id, q),
            queryFn: () => listHostPage(id, { q, sort: "hostname" }),
            enabled: q !== "",
        })),
        combine: hostsOf,
    });
}

const hostsOf = (results: { data?: { items: Host[] } }[]) => results.flatMap((r) => r.data?.items ?? []);

/** How many hosts are online, wait for the server, or are offline. */
export function useHostSummary(projectID: string, refetchInterval?: number) {
    return useQuery({
        queryKey: qk.hostSummary(projectID),
        queryFn: () => getHostSummary(projectID),
        refetchInterval: ({ state: { data } }) => (data?.waiting ? WAITING_MS : (refetchInterval ?? false)),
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

/** Where the hosts are, for the map. */
export function useHostPlaces(projectID: string, refetchInterval?: number, enabled = true) {
    return useQuery({
        queryKey: qk.hostPlaces(projectID),
        queryFn: () => listHostPlaces(projectID),
        enabled,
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
