import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import { getAccess } from "@/lib/api/account";
import { getSessionUser } from "@/lib/auth";
import { type Access, toAccess } from "@/lib/permissions";
import { qk } from "@/lib/queryKeys";

// useAccess is what the caller may do in a project, or without one on the
// server.
export function useAccess(projectID?: string): Access {
    const { data, error, refetch } = useQuery({
        queryKey: qk.access(getSessionUser()?.id, projectID),
        queryFn: () => getAccess(projectID),
    });
    return useMemo(() => toAccess(data, { error, refetch }), [data, error, refetch]);
}
