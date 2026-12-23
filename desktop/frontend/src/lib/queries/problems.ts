import { useQuery } from "@tanstack/react-query";

import { type ProblemsQuery, listProblems } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

/** Problems of these severities want somebody to act. The others are only
 *  on their page. */
export const URGENT = ["critical", "high", "medium"] as const;

/** The worst of the problems that want somebody to act, of a project or one
 *  host, and how many there are. */
export function useUrgentProblems(projectID: string, may: boolean, hostID?: string) {
    const query: ProblemsQuery = {
        kind: [], severity: URGENT, host_id: hostID, q: "", problem: [], expected: false, sort: "severity", desc: false,
    };
    return useQuery({
        queryKey: qk.problems(projectID, { urgent: hostID ?? "all" }),
        queryFn: () => listProblems(projectID, query),
        enabled: may,
        refetchInterval: 60_000,
    });
}
