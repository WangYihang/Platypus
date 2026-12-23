import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarClock, ChevronDown, ChevronRight, Play, Trash2, X } from "lucide-react";

import GatedButton from "@/components/GatedButton";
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
import { qk } from "../lib/queryKeys";
import { fromNow } from "../lib/time";
import { Badge } from "@/components/ui/badge";
import OptionSelect from "@/components/OptionSelect";
import InlineError from "@/components/InlineError";
import StateView from "@/components/StateView";
import { useT, word } from "@/i18n";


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
    /** Why the caller may not start or schedule this job. */
    whyNotRun?: string;
    /** Why the caller may not cancel a job or delete a schedule. */
    whyNotStop?: string;
    /** Called once when a job this panel saw running reaches "done". */
    onJobDone?: (job: ResumableJob) => void;
}

const POLL_MS = 2000;
const JOB_LIMIT = 5;

const stateTone: Record<ResumableJobState, "neutral" | "success" | "warning" | "danger" | "info"> = {
    running: "info",
    paused: "warning",
    waiting: "warning",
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
    title,
    active,
    whyNotRun,
    whyNotStop,
    onJobDone,
}: Props) {
    const t = useT();
    const heading = title ?? t("plugins:jobs.title");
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
        <section aria-label={heading} className="grid gap-2 rounded-lg border border-border p-3">
            <div className="flex flex-wrap items-center gap-2">
                <strong className="grow text-sm font-semibold">{heading}</strong>
                <GatedButton
                    why={whyNotRun}
                    type="button"
                    size="sm"
                    onClick={() => start.mutate()}
                    disabled={!!running}
                    loading={start.isPending}
                    title={running ? t("plugins:jobs.alreadyRunning") : undefined}
                >
                    <Play /> {t("plugins:jobs.run")}
                </GatedButton>
                <OptionSelect
                    aria-label={t("plugins:jobs.cadence")}
                    size="sm"
                    value={every}
                    onChange={(v) => setEvery(v as ScheduleEvery)}
                    options={EVERY_OPTIONS.map((e) => ({ value: e, label: t(`plugins:jobs.every.${e}`) }))}
                />
                <GatedButton
                    why={whyNotRun}
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => schedule.mutate()}
                    loading={schedule.isPending}
                >
                    <CalendarClock /> {t("plugins:jobs.schedule")}
                </GatedButton>
            </div>

            <InlineError error={mutationError} />
            <InlineError error={jobsQuery.error} onRetry={jobsQuery.refetch} />

            {schedules.map((s) => (
                <div
                    key={s.id}
                    style={{ display: "flex", alignItems: "center", gap: space[2], fontSize: font.size.xs, color: palette.textSecondary }}
                >
                    <CalendarClock className="size-3" />
                    {s.enabled ? (
                        <span>
                            {t(s.agent_id === "" ? "plugins:jobs.runsEverywhere" : "plugins:jobs.runs", {
                                every: word("plugins:jobs.every", s.every),
                                time: fromNow(new Date(s.next_run_at_ms)),
                            })}
                        </span>
                    ) : (
                        <span style={{ color: palette.danger }}>
                            {t("plugins:jobs.stopped", { every: word("plugins:jobs.every", s.every), why: s.disabled_reason ?? "" })}
                        </span>
                    )}
                    <GatedButton
                        why={whyNotStop}
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label={t("plugins:jobs.deleteSchedule", { every: word("plugins:jobs.every", s.every) })}
                        onClick={() => unschedule.mutate(s.id)}
                    >
                        <Trash2 />
                    </GatedButton>
                </div>
            ))}

            {jobsQuery.data?.length === 0 && (
                <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>{t("plugins:jobs.none")}</div>
            )}

            {jobs.map((j) => (
                <JobRow
                    key={j.id}
                    projectID={projectID}
                    job={j}
                    expanded={expanded === j.id}
                    onToggle={() => setExpanded(expanded === j.id ? null : j.id)}
                    onCancel={() => cancel.mutate(j.id)}
                    whyNotStop={whyNotStop}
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
    whyNotStop,
    cancelling,
}: {
    projectID: string;
    job: ResumableJob;
    expanded: boolean;
    onToggle: () => void;
    onCancel: () => void;
    whyNotStop?: string;
    cancelling: boolean;
}) {
    const t = useT();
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
                    aria-label={expanded ? t("plugins:jobs.hideResult") : t("plugins:jobs.showResult")}
                    aria-expanded={expanded}
                    onClick={onToggle}
                >
                    {expanded ? <ChevronDown /> : <ChevronRight />}
                </Button>
                <Badge tone={stateTone[job.state]}>{word("plugins:jobs.state", job.state)}</Badge>
                <span style={{ color: palette.textSecondary }}>
                    {total > 0 ? `${done} / ${total}` : done > 0 ? t("plugins:jobs.done", { n: done }) : ""}
                    {note ? ` · ${note}` : ""}
                </span>
                <span style={{ flex: 1 }} />
                <span style={{ color: palette.textMuted }}>
                    {t("plugins:jobs.started", { count: job.segments, time: fromNow(new Date(job.created_at_ms)) })}
                </span>
                {isActiveJob(job.state) && (
                    <GatedButton
                        why={whyNotStop}
                        type="button"
                        size="xs"
                        variant="outline"
                        onClick={onCancel}
                        loading={cancelling}
                    >
                        <X /> {t("common:actions.cancel")}
                    </GatedButton>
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
                            background: job.state === "running" ? palette.info : palette.warning,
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
    const t = useT();
    const q = useQuery({
        queryKey: [...qk.resumableJob(projectID, job.id), job.segments, job.state],
        queryFn: () => getResumableJob(projectID, job.id),
        refetchOnWindowFocus: false,
    });
    if (!q.data) return <StateView state="loading" what={t("plugins:jobs.result")} error={q.error} onRetry={q.refetch} />;
    const result = q.data.result;
    if (result === undefined || result === null) {
        return <div style={{ color: palette.textMuted, marginTop: space[1] }}>{t("plugins:jobs.noResult")}</div>;
    }
    return (
        <pre
            aria-label={t("plugins:jobs.latest")}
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
