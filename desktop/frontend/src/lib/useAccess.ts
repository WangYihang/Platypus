import { useMemo } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";

import { getAccess } from "@/lib/api/account";
import { getSessionUser } from "@/lib/auth";
import { type Access, type Permission, toAccess } from "@/lib/permissions";
import { qk } from "@/lib/queryKeys";
import { NO_AGE } from "@/lib/refreshPage";

const accessQuery = (projectID?: string) => ({
    queryKey: qk.access(getSessionUser()?.id, projectID),
    queryFn: () => getAccess(projectID),
    meta: NO_AGE,
});

// useAccess is what the caller may do in a project, or without one on the
// server.
export function useAccess(projectID?: string): Access {
    const { data, error, refetch } = useQuery(accessQuery(projectID));
    return useMemo(() => toAccess(data, { error, refetch }), [data, error, refetch]);
}

// useProjectsWhere are the projects in which the caller has the permission.
export function useProjectsWhere<P extends { id: string }>(projects: readonly P[], permission: Permission): P[] {
    return useQueries({
        queries: projects.map((p) => accessQuery(p.id)),
        combine: (all) => projects.filter((_, i) => toAccess(all[i]?.data).can(permission)),
    });
}
