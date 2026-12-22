import { useQuery } from "@tanstack/react-query";

import { listProjectMembers } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { qk } from "@/lib/queryKeys";

// useProjectRole is the caller's role in one project, or undefined while it
// is unknown. A global admin is an admin of every project. It only decides
// what to offer: the server checks every request.
export function useProjectRole(projectID: string) {
    const me = getSessionUser();
    const isGlobalAdmin = me?.role === "admin";
    const { data: members } = useQuery({
        queryKey: qk.members(projectID),
        queryFn: () => listProjectMembers(projectID),
        enabled: !isGlobalAdmin,
    });
    if (isGlobalAdmin) return "admin";
    return members?.find((m) => m.user_id === me?.id)?.role;
}

// belowAdmin is true for a role known to reach neither the project's
// administration nor its enrollment.
export function belowAdmin(role: ReturnType<typeof useProjectRole>): boolean {
    return role === "viewer" || role === "operator";
}
