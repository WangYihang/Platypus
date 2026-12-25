import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import { getAccess } from "@/lib/api/account";
import { getSessionUser } from "@/lib/auth";
import { type Access, toAccess } from "@/lib/permissions";
import { qk } from "@/lib/queryKeys";
import { NO_AGE } from "@/lib/refreshPage";

export const accessQuery = (projectID?: string) => ({
    queryKey: qk.access(getSessionUser()?.id, projectID),
    queryFn: () => getAccess(projectID),
    meta: NO_AGE,
});

// useAccess is what the caller may do in a project, or without one on the
// server.
export function useAccess(projectID?: string): Access {
    const { data, error, refetch } = useQuery(accessQuery(projectID));
    return useMemo(() => toAccess(data?.permissions, { error, refetch, hostTags: data?.host_tags }), [data, error, refetch]);
}
