import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";

import { listPluginReports, listPlugins } from "./api/agents/plugins";

// useInstalledPluginIDs is the set of enabled plugins on an agent, null
// while it is not known. An install or removal on the Plugins view
// invalidates it.
export function useInstalledPluginIDs(projectID: string, agentID: string) {
    const { data, isLoading, error, refetch } = useQuery({
        queryKey: ["agent-plugins", projectID, agentID],
        queryFn: () => listPlugins(projectID, agentID),
        enabled: agentID !== "",
        refetchOnWindowFocus: false,
        retry: false,
    });
    const ids = useMemo(() => (data ? new Set(data.filter((p) => p.enabled).map((p) => p.id)) : null), [data]);
    return { ids, isLoading, error, refetch };
}

/** Those of them that have a report, also for who may not see the others. The
 *  key begins like the one above, so an install refreshes both. */
export function usePluginReports(projectID: string, agentID: string) {
    return useQuery({
        queryKey: ["agent-plugins", projectID, agentID, "reports"],
        queryFn: () => listPluginReports(projectID, agentID),
        enabled: agentID !== "",
        refetchOnWindowFocus: false,
        retry: false,
    });
}
