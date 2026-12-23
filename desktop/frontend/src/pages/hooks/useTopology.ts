import { useQuery } from "@tanstack/react-query";

import { fetchTopologySnapshot } from "../../lib/api";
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
