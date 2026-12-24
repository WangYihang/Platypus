import { useQuery } from "@tanstack/react-query";

import { type T, word } from "@/i18n";
import { type Host, getHost } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

export const fieldLabel = (t: T, host: Host) =>
    word("hosts:conflict.field", host.conflict_field ?? "", t("hosts:conflict.identity"));

// useConflictTarget loads the host a pending host conflicts with, for
// its name. Disabled (and so harmless) for hosts without a conflict.
export const useConflictTarget = (host: Host) => useHost(host.project_id, host.conflict_host_id ?? "");

export function useHost(projectID: string, id: string) {
    return useQuery({
        queryKey: qk.host(projectID, id),
        queryFn: () => getHost(projectID, id),
        enabled: id !== "",
        staleTime: 30_000,
    });
}
