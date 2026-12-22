import { useQuery } from "@tanstack/react-query";

import { listProjectMembers } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { qk } from "@/lib/queryKeys";
import type { Role } from "@/lib/roles";

// useProjectRole is the caller's role in one project, or undefined while it
// is unknown. A global admin is an admin of every project. It only decides
// what to offer: the server checks every request.
export function useProjectRole(projectID: string | undefined): Role | undefined {
    const me = getSessionUser();
    const isGlobalAdmin = me?.role === "admin";
    const { data: members } = useQuery({
        queryKey: qk.members(projectID ?? ""),
        queryFn: () => listProjectMembers(projectID as string),
        enabled: !isGlobalAdmin && !!projectID,
    });
    if (isGlobalAdmin) return "admin";
    return members?.find((m) => m.user_id === me?.id)?.role;
}
