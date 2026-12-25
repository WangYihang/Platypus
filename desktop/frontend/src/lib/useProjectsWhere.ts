import { useQueries } from "@tanstack/react-query";

import { type Permission, toAccess } from "@/lib/permissions";
import { accessQuery } from "@/lib/useAccess";

// useProjectsWhere are the projects in which the caller has the permission.
export function useProjectsWhere<P extends { id: string }>(projects: readonly P[], permission: Permission): P[] {
    return useQueries({
        queries: projects.map((p) => accessQuery(p.id)),
        combine: (all) => projects.filter((_, i) => toAccess(all[i]?.data?.permissions).can(permission)),
    });
}
