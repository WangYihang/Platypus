import { useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { type BulkTask, type BulkTaskQuery, getBulkTask, listBulkTasks } from "@/lib/api";
import { type BulkTaskUpdatedPayload, NotifyEvent, onNotify } from "@/lib/notify";
import { qk } from "@/lib/queryKeys";

import { usePagedList } from "./paged";

// How often unfinished tasks are read again. The server pushes every
// change, so this only covers a lost connection.
export const TASK_POLL_MS = 15_000;

/**
 * useLiveBulkTasks reads a project's bulk tasks again whenever the server
 * says that one changed. The shell calls it, once for every list and page.
 */
export function useLiveBulkTasks(projectID: string | undefined): void {
    const qc = useQueryClient();
    useEffect(
        () =>
            onNotify(NotifyEvent.BulkTaskUpdated, (data) => {
                const p = data as BulkTaskUpdatedPayload | null;
                if (!projectID || p?.project_id !== projectID) return;
                void qc.invalidateQueries({ queryKey: qk.bulkTasks(projectID) });
                void qc.invalidateQueries({ queryKey: qk.bulkTask(projectID, p.task_id) });
                void qc.invalidateQueries({ queryKey: qk.scripts(projectID) });
                // What a task changes elsewhere; read when it is next shown.
                for (const queryKey of [qk.agentUpgradeSummary(projectID), qk.pluginUpdates(projectID)]) {
                    void qc.invalidateQueries({ queryKey, refetchType: "none" });
                }
            }),
        [projectID, qc],
    );
}

/** A project's tasks, newest first, page by page. */
export function useBulkTaskPages(projectID: string, query: BulkTaskQuery, enabled = true) {
    return usePagedList(qk.bulkTaskPages(projectID, query), (cursor) => listBulkTasks(projectID, query, cursor), {
        keepPrevious: true,
        enabled,
        refetchInterval: TASK_POLL_MS,
    });
}

/** One task, polled until it has finished. */
export function useBulkTask(projectID: string, taskID: string) {
    return useQuery({
        queryKey: qk.bulkTask(projectID, taskID),
        queryFn: () => getBulkTask(projectID, taskID),
        refetchInterval: (q) => (q.state.data?.state === "finished" ? false : TASK_POLL_MS),
    });
}

/** How many hosts are done. */
export function hostsDone(task: BulkTask): number {
    return task.hosts - (task.counts.queued ?? 0) - (task.counts.running ?? 0);
}

/** Whether it waits for a free place on the server. Of these, only a reading does. */
export const waitsForPlace = ({ kind, state, counts }: Pick<BulkTask, "kind" | "state" | "counts">) =>
    kind === "inventory_read" && state === "running" && !!counts.queued;
