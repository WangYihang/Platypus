import { useQuery } from "@tanstack/react-query";

import { fetchTopologySnapshot, fetchTopologyTraffic } from "../../lib/api";
import { qk } from "../../lib/queryKeys";

/** The hosts, mesh nodes and links between them. useLiveHosts reads them
 *  again when the hosts change. */
export function useTopology(projectId: string) {
    return useQuery({
        queryKey: qk.topology(projectId),
        queryFn: () => fetchTopologySnapshot(projectId),
        refetchOnWindowFocus: false,
    });
}

/** The server gives a rate over at least two seconds. */
const TRAFFIC_MS = 3_000;
/** An older server has no answer, or there is none at all. */
const NO_TRAFFIC_MS = 60_000;

/** How much goes over the links just now, asked while it is shown. */
export function useTopologyTraffic(projectId: string) {
    return useQuery({
        queryKey: qk.topologyTraffic(projectId),
        queryFn: () => fetchTopologyTraffic(projectId),
        refetchInterval: (q) => (q.state.status === "error" ? NO_TRAFFIC_MS : TRAFFIC_MS),
        retry: false,
        // What was so when it was last shown is not so now.
        gcTime: 0,
    });
}
