import { useQuery } from "@tanstack/react-query";

import { listProjectMembers } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { qk } from "@/lib/queryKeys";
import type { Role } from "@/lib/roles";

// useProjectRole is the caller's role in one project, or undefined while it
// is unknown. A global admin is an admin of every project. It only decides
// what to offer: the server checks every request.
export function useProjectRole(projectID: string | undefined): Role | undefined {
    return useProjectRoleQuery(projectID).role;
}

// useProjectRoleQuery also says why the role is unknown: still loading,
// failed, or neither, when the caller has none here.
export function useProjectRoleQuery(projectID: string | undefined): {
    role: Role | undefined;
    known: boolean;
    error: unknown;
    refetch: () => unknown;
} {
    const me = getSessionUser();
    const isGlobalAdmin = me?.role === "admin";
    const { data: members, error, refetch } = useQuery({
        queryKey: qk.members(projectID ?? ""),
        queryFn: () => listProjectMembers(projectID as string),
        enabled: !isGlobalAdmin && !!projectID,
    });
    if (isGlobalAdmin) return { role: "admin", known: true, error: null, refetch };
    return { role: members?.find((m) => m.user_id === me?.id)?.role, known: !!members, error, refetch };
}
