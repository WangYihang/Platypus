import { useQuery } from "@tanstack/react-query";

import { listHostWork } from "@/lib/api";
import type { Access, Permission } from "@/lib/permissions";
import { qk } from "@/lib/queryKeys";

/** What it takes to see who works on a host. */
export const SEE_HOST_WORK: Permission = "activity:read";

/** Who works on a host now, or on any host of the project. */
export function useHostWork(projectID: string, access: Access, hostID?: string) {
    return useQuery({
        queryKey: qk.hostWork(projectID, hostID),
        queryFn: () => listHostWork(projectID, hostID),
        enabled: access.can(SEE_HOST_WORK),
        refetchInterval: 15_000,
        // A question must not show who worked there a minute ago.
        refetchOnMount: "always",
        gcTime: 0,
    });
}
