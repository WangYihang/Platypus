import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { type Span, SPANS, type Window } from "../../components/topology/past/spans";
import { fetchTopologyHistory } from "../../lib/api";
import { qk } from "../../lib/queryKeys";

/** How far the bar may be behind the clock where nothing happens; useLiveHosts
 *  reads it again when a host changes. */
const LIVE_MS = 60_000;

/** How the hosts were connected in window, or in the span up to now. ahead: by
 *  how much the clock of the server is ahead of the one here, in ms. */
export function useTopologyHistory(projectId: string, span: Span, window: Window | undefined, ahead: number) {
    return useQuery({
        queryKey: qk.topologyHistory(projectId, window ? `${window.from} ${window.to}` : span),
        queryFn: () => {
            const to = window?.to ?? Date.now() + ahead;
            return fetchTopologyHistory(projectId, window?.from ?? to - SPANS[span].ms, to);
        },
        refetchInterval: window ? false : LIVE_MS,
        refetchOnWindowFocus: false,
        placeholderData: keepPreviousData,
    });
}
