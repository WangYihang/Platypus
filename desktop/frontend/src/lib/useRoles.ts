import { useCallback } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { type RoleChoice, listGlobalRoles, listProjectRoles } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { qk } from "@/lib/queryKeys";
import { type HostLimit, limitText } from "@/lib/hostLimit";
import { clockTime } from "@/lib/time";
import { t, translated } from "@/i18n";

// The roles a member can have in the project; none is asked for without one.
export function useProjectRoles(projectID: string) {
    return useQuery({
        queryKey: qk.projectRoles(getSessionUser()?.id, projectID),
        queryFn: () => listProjectRoles(projectID),
        enabled: projectID !== "",
    });
}

export function useGlobalRoles() {
    return useQuery({ queryKey: qk.globalRoles(getSessionUser()?.id), queryFn: listGlobalRoles });
}

export const roleName = (roles: readonly RoleChoice[] | undefined, slug: string) =>
    translated("common:roles", slug, roles?.find((r) => r.slug === slug)?.name ?? slug);

/** "web: Operator", with the end and the hosts if they are limited. */
export function roleUntil({ project, role, endsAt, hosts }: { project: string; role: string; endsAt: string | undefined; hosts: HostLimit }) {
    const what = endsAt ? t("common:end.roleUntil", { project, role, time: clockTime(endsAt) ?? "" }) : t("common:end.role", { project, role });
    return hosts.limited ? t("common:hostLimit.and", { what, hosts: limitText(t, hosts) }) : what;
}

// useMemberChange runs a change to a project's members, says it is done
// and reloads what shows members: the project, the users and, as it may
// have been the caller, what the caller may do.
export function useMemberChange() {
    const queryClient = useQueryClient();
    return useCallback(
        async (projectID: string, change: Promise<void>, done: string) => {
            await change;
            toast.success(done);
            for (const queryKey of [qk.members(projectID), qk.displays(projectID), qk.adminUsers(), ["access"], ["projectRoles"]]) {
                void queryClient.invalidateQueries({ queryKey });
            }
        },
        [queryClient],
    );
}
