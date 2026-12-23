import { useQuery } from "@tanstack/react-query";

import { listInstallPlatforms } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

/** The newest agent on the server, and whether there is one for platform
 *  ("os/arch") at all. */
export function useLatestAgent(platform: string | undefined, enabled = true): { latest?: string; missing: boolean } {
    const { data } = useQuery({
        queryKey: qk.installPlatforms(),
        queryFn: () => listInstallPlatforms(),
        staleTime: 5 * 60 * 1000,
        retry: false,
        enabled,
    });
    const latest = data?.version || undefined;
    // With `limited` the list is not whole.
    const missing = !!latest && !!platform && !data?.limited && !data?.platforms.some((p) => `${p.os}/${p.arch}` === platform);
    return { latest, missing };
}

/** A host's "os/arch", undefined if it has not reported both. */
export function agentPlatform(host: { os?: string; arch?: string } | null | undefined): string | undefined {
    return host?.os && host.arch ? `${host.os}/${host.arch}` : undefined;
}
