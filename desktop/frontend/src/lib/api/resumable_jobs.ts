// Frontend client for resumable plugin jobs (server-driven, segmented
// plugin work) and their schedules. See docs/plugins/RESUMABLE_JOBS.md
// and internal/api/handler_resumable_jobs_v1.go.

import { authFetch, authJSON } from "../auth";

export type ResumableJobState =
    | "running"
    | "paused"
    | "done"
    | "failed"
    | "cancelled";

export type ScheduleEvery = "once" | "hourly" | "daily" | "weekly";

export interface ResumableProgress {
    done: number;
    total: number;
    note?: string;
}

export interface ResumableJob {
    id: string;
    project_id: string;
    host_id: string;
    agent_id: string;
    plugin_id: string;
    method: string;
    request: unknown;
    state: ResumableJobState;
    progress: ResumableProgress;
    segments: number;
    error?: string;
    pause_ms: number;
    schedule_id?: string;
    created_by?: string;
    created_at_ms: number;
    updated_at_ms: number;
    next_run_at_ms: number;
    finished_at_ms?: number;
    /** Latest cumulative result. Only present on getResumableJob. */
    result?: unknown;
}

export interface ResumableSchedule {
    id: string;
    project_id: string;
    /** "" = every approved host of the project. */
    agent_id: string;
    plugin_id: string;
    method: string;
    request: unknown;
    pause_ms: number;
    every: ScheduleEvery;
    enabled: boolean;
    /** Why the server disabled the schedule (its creator may no longer start its jobs). */
    disabled_reason?: string;
    next_run_at_ms: number;
    last_run_at_ms?: number;
    created_by?: string;
    created_at_ms: number;
}

export interface JobTarget {
    agent_id: string;
    plugin_id: string;
    method: string;
    request?: Record<string, unknown>;
    pause_ms?: number;
}

export interface ListResumableJobsOpts {
    agent_id?: string;
    plugin_id?: string;
    method?: string;
    state?: ResumableJobState;
    limit?: number;
}

/** isActiveJob reports whether the server is still driving the job. */
export function isActiveJob(state: ResumableJobState): boolean {
    return state === "running" || state === "paused";
}

/**
 * progressPercent returns 0–100, or null when the plugin has not
 * reported a total (an indeterminate job). A finished job is 100.
 */
export function progressPercent(job: Pick<ResumableJob, "state" | "progress">): number | null {
    if (job.state === "done") return 100;
    const { done, total } = job.progress;
    if (!total) return null;
    return Math.max(0, Math.min(100, Math.round((done / total) * 100)));
}

function base(pid: string): string {
    return `/api/v1/projects/${encodeURIComponent(pid)}`;
}

export async function listResumableJobs(
    pid: string,
    opts: ListResumableJobsOpts = {},
): Promise<ResumableJob[]> {
    const qs = new URLSearchParams();
    for (const [k, v] of Object.entries(opts)) {
        if (v !== undefined && v !== "") qs.set(k, String(v));
    }
    const q = qs.toString();
    const j = await authJSON<{ jobs: ResumableJob[] }>(
        `${base(pid)}/resumable-jobs${q ? `?${q}` : ""}`,
    );
    return j.jobs ?? [];
}

export async function getResumableJob(pid: string, jobID: string): Promise<ResumableJob> {
    return authJSON<ResumableJob>(
        `${base(pid)}/resumable-jobs/${encodeURIComponent(jobID)}`,
    );
}

export async function startResumableJob(pid: string, target: JobTarget): Promise<ResumableJob> {
    return authJSON<ResumableJob>(`${base(pid)}/resumable-jobs`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(target),
    });
}

export async function cancelResumableJob(pid: string, jobID: string): Promise<ResumableJob> {
    return authJSON<ResumableJob>(
        `${base(pid)}/resumable-jobs/${encodeURIComponent(jobID)}/cancel`,
        { method: "POST" },
    );
}

export async function listResumableSchedules(
    pid: string,
    agentID?: string,
): Promise<ResumableSchedule[]> {
    const qs = agentID ? `?agent_id=${encodeURIComponent(agentID)}` : "";
    const j = await authJSON<{ schedules: ResumableSchedule[] }>(
        `${base(pid)}/resumable-job-schedules${qs}`,
    );
    return j.schedules ?? [];
}

export async function createResumableSchedule(
    pid: string,
    target: JobTarget & { every: ScheduleEvery; first_run_at_ms?: number },
): Promise<ResumableSchedule> {
    return authJSON<ResumableSchedule>(`${base(pid)}/resumable-job-schedules`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(target),
    });
}

export async function deleteResumableSchedule(pid: string, scheduleID: string): Promise<void> {
    await authFetch(
        `${base(pid)}/resumable-job-schedules/${encodeURIComponent(scheduleID)}`,
        { method: "DELETE" },
    );
}
