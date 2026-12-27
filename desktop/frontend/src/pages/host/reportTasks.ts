import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { type BulkTask, type HostReport, listBulkTasks } from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";

// How often a report that is being made is asked for, should the server's own
// message about it not come through.
const POLL_MS = 3000;

export type Row = HostReport | { task: BulkTask; id: string };

/** The tasks that make reports on a host. What they made is read once they end. */
export function useReportTasks(projectID: string, hostID: string, active: boolean) {
    const client = useQueryClient();
    const query = { kinds: ["host_report"], host: hostID };
    const { items } = usePagedList<BulkTask>(qk.bulkTaskPages(projectID, query), (cursor) => listBulkTasks(projectID, query, cursor), {
        enabled: active,
        refetchInterval: (tasks) => (tasks.some((task) => task.state === "running") ? POLL_MS : undefined),
    });
    const ended = items?.filter((task) => task.state === "finished").map((task) => task.id).join();
    useEffect(() => {
        if (ended) void client.invalidateQueries({ queryKey: qk.hostReports(projectID, hostID) });
    }, [client, ended, projectID, hostID]);
    return items;
}

/**
 * The tasks to show among the reports: those being made, those whose report is
 * being read, and the last one if it made none.
 */
export function shownTasks(tasks: readonly BulkTask[], reports: readonly HostReport[], reading: boolean): BulkTask[] {
    return tasks.filter((task, i) => {
        if (task.state === "running") return true;
        if (reports.some((r) => r.id === task.id)) return false;
        return i === 0 && (reading || !task.counts.succeeded);
    });
}
