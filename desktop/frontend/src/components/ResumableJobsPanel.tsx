import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarClock, ChevronDown, ChevronRight, Play, Trash2, X } from "lucide-react";

import { Button } from "@/components/ui/button";

import { font, palette, radius, space } from "../layout/theme";
import {
    ResumableJob,
    ResumableJobState,
    ScheduleEvery,
    cancelResumableJob,
    createResumableSchedule,
    deleteResumableSchedule,
    getResumableJob,
    isActiveJob,
    listResumableJobs,
    listResumableSchedules,
    progressPercent,
    startResumableJob,
} from "../lib/api/resumable_jobs";
import { humanizeError } from "../lib/humanizeError";
import { qk } from "../lib/queryKeys";
import { fromNow } from "../lib/time";

import StatusPill from "./StatusPill";

interface Props {
    projectID: string;
    agentID: string;
    pluginID: string;
    method: string;
    /** Request sent with every new job / schedule (a JSON object). */
    request?: Record<string, unknown>;
    title?: string;
    /** Gate network work on visibility, like the host tabs do. */
    active: boolean;
    /** Called once when a job this panel saw running reaches "done". */
    onJobDone?: (job: ResumableJob) => void;
}

const POLL_MS = 2000;
const JOB_LIMIT = 5;

const stateTone: Record<ResumableJobState, "neutral" | "success" | "warning" | "danger" | "info"> = {
    running: "info",
    paused: "warning",
    done: "success",
    failed: "danger",
    cancelled: "neutral",
};

const EVERY_OPTIONS: ScheduleEvery[] = ["hourly", "daily", "weekly"];

// ResumableJobsPanel is the generic UI for server-driven, segmented
// plugin jobs (see docs/plugins/RESUMABLE_JOBS.md): start a job in the
// background, watch its progress, cancel it, inspect the latest
// cumulative result, and keep an optional recurring schedule. It is
// keyed by (agent, plugin, method), so any plugin surface can mount it.
export default function ResumableJobsPanel({
    projectID,
    agentID,
    pluginID,
    method,
    request,
    title = "Background jobs",
    active,
    onJobDone,
}: Props) {
    const queryClient = useQueryClient();
    const jobsKey = qk.resumableJobs(projectID, agentID, pluginID, method);
    const schedulesKey = qk.resumableSchedules(projectID, agentID);

    const jobsQuery = useQuery({
        queryKey: jobsKey,
        queryFn: () =>
            listResumableJobs(projectID, {
                agent_id: agentID,
                plugin_id: pluginID,
                method,
                limit: JOB_LIMIT,
            }),
        enabled: active,
        refetchOnWindowFocus: false,
        refetchInterval: (q) =>
            active && (q.state.data ?? []).some((j) => isActiveJob(j.state)) ? POLL_MS : false,
    });

    const schedulesQuery = useQuery({
        queryKey: schedulesKey,
        queryFn: () => listResumableSchedules(projectID, agentID),
        enabled: active,
        refetchOnWindowFocus: false,
        select: (list) => list.filter((s) => s.plugin_id === pluginID && s.method === method),
    });

    const jobs = jobsQuery.data ?? [];
    const running = jobs.find((j) => isActiveJob(j.state));

    // Fire onJobDone once per job we watched go from active to done.
    const seenActive = useRef(new Set<string>());
    const jobsData = jobsQuery.data;
    useEffect(() => {
        for (const j of jobsData ?? []) {
            if (isActiveJob(j.state)) {
                seenActive.current.add(j.id);
            } else if (seenActive.current.has(j.id)) {
                seenActive.current.delete(j.id);
                if (j.state === "done") onJobDone?.(j);
            }
        }
    }, [jobsData, onJobDone]);

    const invalidateJobs = () => queryClient.invalidateQueries({ queryKey: jobsKey });
    const target = { agent_id: agentID, plugin_id: pluginID, method, request };

    const start = useMutation({
        mutationFn: () => startResumableJob(projectID, target),
        onSuccess: () => void invalidateJobs(),
    });
    const cancel = useMutation({
        mutationFn: (jobID: string) => cancelResumableJob(projectID, jobID),
        onSuccess: () => void invalidateJobs(),
    });

    const [every, setEvery] = useState<ScheduleEvery>("daily");
    const schedule = useMutation({
        mutationFn: () => createResumableSchedule(projectID, { ...target, every }),
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: schedulesKey }),
    });
    const unschedule = useMutation({
        mutationFn: (id: string) => deleteResumableSchedule(projectID, id),
        onSuccess: () => void queryClient.invalidateQueries({ queryKey: schedulesKey }),
    });

    const [expanded, setExpanded] = useState<string | null>(null);
    const mutationError = start.error ?? cancel.error ?? schedule.error ?? unschedule.error;
    // A schedule the server stopped (its creator lost access) stays
    // listed with the reason until someone deletes it.
    const schedules = (schedulesQuery.data ?? []).filter((s) => s.enabled || s.disabled_reason);

    return (
        <section
            aria-label={title}
            style={{
                border: `1px solid ${palette.border}`,
                borderRadius: radius.md,
                padding: space[3],
                display: "flex",
                flexDirection: "column",
                gap: space[2],
            }}
        >
            <div style={{ display: "flex", alignItems: "center", gap: space[2], flexWrap: "wrap" }}>
                <strong style={{ fontSize: font.size.sm, color: palette.textPrimary }}>{title}</strong>
                <span style={{ flex: 1 }} />
                <Button
                    type="button"
                    size="xs"
                    onClick={() => start.mutate()}
                    disabled={!!running || start.isPending}
                    title={running ? "A job is already running for this agent" : undefined}
                >
                    <Play /> Run in background
                </Button>
                <select
                    aria-label="Schedule cadence"
                    value={every}
                    onChange={(e) => setEvery(e.target.value as ScheduleEvery)}
                    style={{
                        fontSize: font.size.xs,
                        background: palette.surface,
                        color: palette.textPrimary,
                        border: `1px solid ${palette.border}`,
                        borderRadius: radius.sm,
                        height: 24,
                    }}
                >
                    {EVERY_OPTIONS.map((e) => (
                        <option key={e} value={e}>
                            {e}
                        </option>
                    ))}
                </select>
                <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={() => schedule.mutate()}
                    disabled={schedule.isPending}
                >
                    <CalendarClock /> Schedule
                </Button>
            </div>

            {mutationError && (
                <div role="alert" style={{ fontSize: font.size.xs, color: palette.danger }}>
                    {humanizeError(mutationError)}
                </div>
            )}
            {jobsQuery.error && (
                <div role="alert" style={{ fontSize: font.size.xs, color: palette.danger }}>
                    {humanizeError(jobsQuery.error)}
                </div>
            )}

            {schedules.map((s) => (
                <div
                    key={s.id}
                    style={{ display: "flex", alignItems: "center", gap: space[2], fontSize: font.size.xs, color: palette.textSecondary }}
                >
                    <CalendarClock className="size-3" />
                    {s.enabled ? (
                        <span>
                            Runs {s.every}
                            {s.agent_id === "" ? " on every host" : ""} · next {fromNow(new Date(s.next_run_at_ms))}
                        </span>
                    ) : (
                        <span style={{ color: palette.danger }}>
                            {s.every} schedule stopped: {s.disabled_reason}
                        </span>
                    )}
                    <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label={`Delete ${s.every} schedule`}
                        onClick={() => unschedule.mutate(s.id)}
                    >
                        <Trash2 />
                    </Button>
                </div>
            ))}

            {jobs.length === 0 && !jobsQuery.isLoading && (
                <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>No background jobs yet.</div>
            )}

            {jobs.map((j) => (
                <JobRow
                    key={j.id}
                    projectID={projectID}
                    job={j}
                    expanded={expanded === j.id}
                    onToggle={() => setExpanded(expanded === j.id ? null : j.id)}
                    onCancel={() => cancel.mutate(j.id)}
                    cancelling={cancel.isPending && cancel.variables === j.id}
                />
            ))}
        </section>
    );
}

function JobRow({
    projectID,
    job,
    expanded,
    onToggle,
    onCancel,
    cancelling,
}: {
    projectID: string;
    job: ResumableJob;
    expanded: boolean;
    onToggle: () => void;
    onCancel: () => void;
    cancelling: boolean;
}) {
    const pct = progressPercent(job);
    const { done, total, note } = job.progress;
    return (
        <div
            data-testid="resumable-job"
            style={{ borderTop: `1px solid ${palette.border}`, paddingTop: space[2], fontSize: font.size.xs }}
        >
            <div style={{ display: "flex", alignItems: "center", gap: space[2] }}>
                <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-label={expanded ? "Hide result" : "Show result"}
                    aria-expanded={expanded}
                    onClick={onToggle}
                >
                    {expanded ? <ChevronDown /> : <ChevronRight />}
                </Button>
                <StatusPill tone={stateTone[job.state]}>{job.state}</StatusPill>
                <span style={{ color: palette.textSecondary }}>
                    {total > 0 ? `${done} / ${total}` : done > 0 ? `${done} done` : ""}
                    {note ? ` · ${note}` : ""}
                </span>
                <span style={{ flex: 1 }} />
                <span style={{ color: palette.textMuted }}>
                    {job.segments} segment{job.segments === 1 ? "" : "s"} · started{" "}
                    {fromNow(new Date(job.created_at_ms))}
                </span>
                {isActiveJob(job.state) && (
                    <Button
                        type="button"
                        size="xs"
                        variant="outline"
                        onClick={onCancel}
                        disabled={cancelling}
                    >
                        <X /> Cancel
                    </Button>
                )}
            </div>
            {isActiveJob(job.state) && (
                <div
                    role="progressbar"
                    aria-valuemin={0}
                    aria-valuemax={100}
                    aria-valuenow={pct ?? undefined}
                    style={{
                        marginTop: space[1],
                        height: 4,
                        background: palette.surface,
                        borderRadius: radius.pill,
                        overflow: "hidden",
                    }}
                >
                    <div
                        style={{
                            width: `${pct ?? 100}%`,
                            height: "100%",
                            background: job.state === "paused" ? palette.warning : palette.info,
                            opacity: pct === null ? 0.4 : 1,
                        }}
                    />
                </div>
            )}
            {job.error && (
                <div style={{ marginTop: space[1], color: job.state === "failed" ? palette.danger : palette.warning }}>
                    {job.error}
                </div>
            )}
            {expanded && <JobResult projectID={projectID} job={job} />}
        </div>
    );
}

function JobResult({ projectID, job }: { projectID: string; job: ResumableJob }) {
    const q = useQuery({
        queryKey: [...qk.resumableJob(projectID, job.id), job.segments, job.state],
        queryFn: () => getResumableJob(projectID, job.id),
        refetchOnWindowFocus: false,
    });
    if (q.isLoading) return <div style={{ color: palette.textMuted }}>Loading result…</div>;
    if (q.error) return <div style={{ color: palette.danger }}>{humanizeError(q.error)}</div>;
    const result = q.data?.result;
    if (result === undefined || result === null) {
        return <div style={{ color: palette.textMuted, marginTop: space[1] }}>No result yet.</div>;
    }
    return (
        <pre
            aria-label="Latest result"
            style={{
                marginTop: space[1],
                maxHeight: 320,
                overflow: "auto",
                background: palette.surface,
                padding: space[2],
                borderRadius: radius.sm,
                fontSize: font.size.xs,
                color: palette.textSecondary,
                whiteSpace: "pre-wrap",
                wordBreak: "break-all",
            }}
        >
            {JSON.stringify(result, null, 2)}
        </pre>
    );
}
