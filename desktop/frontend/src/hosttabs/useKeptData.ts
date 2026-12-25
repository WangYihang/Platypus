import { useEffect } from "react";
import { QueryObserver, useQueryClient } from "@tanstack/react-query";

import type { Host } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

/**
 * useKeptData keeps what a hidden page had read, without reading it again. Without anyone
 * who looks at it, it would be gone after 5 minutes, and the page would begin anew.
 */
export function useKeptData(projectID: string, hostID: string, hidden: boolean) {
    const client = useQueryClient();
    useEffect(() => {
        if (!hidden) return;
        const agentID = client.getQueryData<Host>(qk.host(projectID, hostID))?.agent_id;
        const stops = client
            .getQueryCache()
            .findAll({ predicate: ({ queryHash }) => queryHash.includes(hostID) || (!!agentID && queryHash.includes(agentID)) })
            .map((q) => new QueryObserver(client, { ...q.options, queryKey: q.queryKey, enabled: false }).subscribe(() => {}));
        return () => stops.forEach((stop) => stop());
    }, [client, projectID, hostID, hidden]);
}
