import type { BulkTask } from "@/lib/api";

// In a file of its own for the status bar, which would otherwise load the
// texts of tasks with every page.
/** How many hosts are done. */
export function hostsDone(t: BulkTask): number {
    return t.hosts - (t.counts.queued ?? 0) - (t.counts.running ?? 0);
}
