import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import { type InstalledPlugin, listAllPluginUpdates } from "@/lib/api/agents/plugins";
import { compareVersions, updateKey } from "./pluginVersions";

/**
 * usePluginLatest reads the project's available plugin updates (#475)
 * and answers, per installed plugin, the newest marketplace version
 * signed by the same key when it is newer than the one installed.
 */
export function usePluginLatest(projectID: string, enabled: boolean) {
    const updates = useQuery({
        queryKey: ["plugin-updates", projectID],
        queryFn: () => listAllPluginUpdates(projectID),
        enabled,
        refetchOnWindowFocus: false,
        retry: false,
    });
    const latest = useMemo(
        () => new Map((updates.data ?? []).map((u) => [updateKey(u.plugin_id, u.publisher_key_id), u.latest_version])),
        [updates.data],
    );
    return (p: InstalledPlugin): string | undefined => {
        const v = latest.get(updateKey(p.id, p.publisher_key_id));
        return v && compareVersions(v, p.version) > 0 ? v : undefined;
    };
}
