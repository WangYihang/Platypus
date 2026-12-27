import { useEffect, useRef } from "react";
import { useQuery } from "@tanstack/react-query";

import { type ResumableJob, isActiveJob, listResumableJobs } from "@/lib/api/resumable_jobs";
import { qk } from "@/lib/queryKeys";

const POLL_MS = 2000;
const JOB_LIMIT = 5;

export interface JobsOf {
    projectID: string;
    agentID: string;
    pluginID: string;
    method: string;
    /** Nothing is asked while the tab is hidden. */
    active: boolean;
}

/** The last jobs of a plugin method on a host, asked for again while one is active.
 *  onDone is called once for each job that was seen active and ends well. */
export function useResumableJobs(of: JobsOf, onDone?: (job: ResumableJob) => void) {
    const { projectID, agentID, pluginID, method, active } = of;
    const query = useQuery({
        queryKey: qk.resumableJobs(projectID, agentID, pluginID, method),
        queryFn: () => listResumableJobs(projectID, { agent_id: agentID, plugin_id: pluginID, method, limit: JOB_LIMIT }),
        enabled: active,
        refetchOnWindowFocus: false,
        refetchInterval: (q) => (active && (q.state.data ?? []).some((j) => isActiveJob(j.state)) ? POLL_MS : false),
    });
    const jobs = query.data;
    const seenActive = useRef(new Set<string>());
    useEffect(() => {
        for (const j of jobs ?? []) {
            if (isActiveJob(j.state)) seenActive.current.add(j.id);
            else if (seenActive.current.delete(j.id) && j.state === "done") onDone?.(j);
        }
    }, [jobs, onDone]);
    return { query, jobs: jobs ?? [], running: jobs?.find((j) => isActiveJob(j.state)) };
}
