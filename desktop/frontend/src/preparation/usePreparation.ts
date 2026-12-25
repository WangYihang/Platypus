import { type Query, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { type Host, type Preparation, getPreparation, retryPreparation } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

import { merge } from "./state";

const POLL_MS = 1000;
// The server begins shortly after it has answered a retry.
const BEGINS_MS = 10_000;
const retried = new Map<string, number>();

/**
 * usePreparation is how far a host is, read once a second while plugins are
 * being installed. The row of the host says when there is something to read;
 * with `always` it is read anyway.
 */
export function usePreparation(host: Pick<Host, "id" | "project_id" | "preparing"> | undefined, always = false) {
    const client = useQueryClient();
    const [projectID, hostID] = [host?.project_id ?? "", host?.id ?? ""];
    const queryKey = qk.preparation(projectID, hostID);
    const running = (q: Query<Preparation>) =>
        q.state.data?.state === "running" || host?.preparing?.state === "running" || (retried.get(hostID) ?? 0) > Date.now();
    return useQuery<Preparation>({
        queryKey,
        queryFn: async () => {
            const before = client.getQueryData<Preparation>(queryKey);
            return merge(before, await getPreparation(projectID, hostID, before?.next));
        },
        enabled: (q) => hostID !== "" && (always || !!host?.preparing || running(q)),
        refetchInterval: (q) => (running(q) ? POLL_MS : false),
        staleTime: 0,
        retry: false,
    });
}

/** Installs what a host lacks. */
export function useRetryPreparation(projectID: string, hostID: string) {
    const client = useQueryClient();
    return useMutation({
        mutationFn: () => retryPreparation(projectID, hostID),
        onSuccess: () => {
            retried.set(hostID, Date.now() + BEGINS_MS);
            return client.invalidateQueries({ queryKey: qk.preparation(projectID, hostID) });
        },
        onError: (e) => toast.error(humanizeError(e)),
    });
}
