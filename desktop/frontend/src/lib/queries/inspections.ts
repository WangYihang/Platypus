import { useEffect } from "react";
import { type QueryClient, useQuery, useQueryClient } from "@tanstack/react-query";

import { type Inspection, getInspectionRun, listInspections } from "@/lib/api";
import { type InspectionsChangedPayload, NotifyEvent, onNotify } from "@/lib/notify";
import { qk } from "@/lib/queryKeys";

/** reloadInspections reads what is shown of them again: the list first,
 *  so that nothing asks for the runs of an inspection that is gone. */
export async function reloadInspections(client: QueryClient, projectID: string) {
    const queryKey = qk.inspections(projectID);
    await client.invalidateQueries({ queryKey, exact: true });
    const left = client.getQueryData<Inspection[]>(queryKey);
    await client.invalidateQueries({
        queryKey,
        predicate: ({ queryKey: [, , what, id] }) => !!what && (what !== "runs" || !left || left.some((i) => i.id === id)),
    });
}

/** useLiveInspections keeps what is shown of a project's inspections
 *  current. */
export function useLiveInspections(projectID: string) {
    const client = useQueryClient();
    useEffect(
        () =>
            onNotify(NotifyEvent.InspectionsChanged, (data) => {
                const { project_id } = data as InspectionsChangedPayload;
                if (project_id === projectID) void reloadInspections(client, project_id);
            }),
        [client, projectID],
    );
}

// How often a run is read again until it ends. The server says when it
// does; this shows how far it is.
export const RUN_POLL_MS = 3_000;

/** All inspections of a project, each with its last run. */
export function useInspections(projectID: string) {
    return useQuery({
        queryKey: qk.inspections(projectID),
        queryFn: () => listInspections(projectID),
        refetchInterval: (q) => (q.state.data?.some((i) => i.last_run?.state === "running") ? RUN_POLL_MS : false),
    });
}

export function useInspectionRun(projectID: string, runID: string) {
    return useQuery({
        queryKey: qk.inspectionRun(projectID, runID),
        queryFn: () => getInspectionRun(projectID, runID),
        refetchInterval: (q) => (q.state.data?.state === "running" ? RUN_POLL_MS : false),
    });
}
