import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Copy } from "lucide-react";
import { Link, useParams, useSearchParams } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataList, { type DataListItem } from "@/components/DataList";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import PageShell from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref, taskHref } from "@/layout/nav";
import {
    type BulkTask,
    type BulkTaskHost,
    type Project,
    cancelBulkTask,
    listAllBulkTaskHosts,
    listBulkTaskHosts,
} from "@/lib/api";
import { copyText } from "@/lib/clipboard";
import { cn } from "@/lib/cn";
import { TASK_POLL_MS, useBulkTask } from "@/lib/queries/bulkTasks";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { formatSeconds } from "@/lib/time";
import { useTableState } from "@/lib/useTableState";
import { plural } from "@/pages/fleet/agentUpgrades";

import HostResultSheet, { hostTook } from "./HostResultSheet";
import RetryDialog from "./RetryDialog";
import ScopeApprovalGroups from "./ScopeApprovalGroups";
import TaskProgress, { TaskCounts, progressText } from "./TaskProgress";
import {
    HOST_OUTCOMES,
    TASK_KINDS,
    hostOutcome,
    hostSentence,
    noRetryReason,
    outcomeCount,
    outcomeCounts,
    outcomeStates,
    retryChoices,
    taskState,
    taskTitle,
    unknownMeaning,
    waitsForApproval,
} from "./tasks";
import { useOpenTask } from "./useOpenTask";

// TaskPage is one bulk task: how far it is, what became of it on each host,
// and what can be done about that. It follows a running task and stays
// after it.
export default function TaskPage() {
    const project = useCurrentProject();
    const { taskId = "" } = useParams();
    const { data: task, error, refetch } = useBulkTask(project.id, taskId);
    if (!task) {
        return (
            <PageShell back={backTo(project)} title="Task">
                <StateView state="loading" what="the task" error={error} onRetry={refetch} />
            </PageShell>
        );
    }
    // The key: a retry leads from one task's page to another's.
    return <Task key={task.id} project={project} task={task} />;
}

const backTo = (project: Project) => ({ to: projectHref(project.slug, "activity/tasks"), label: "Tasks" });

function Task({ project, task }: { project: Project; task: BulkTask }) {
    const { label, tone } = taskState(task);
    const openTask = useOpenTask();
    return (
        <PageShell
            back={backTo(project)}
            title={
                <span className={cn(task.kind === "exec" && "font-mono text-lg")} title={taskTitle(task)}>
                    {taskTitle(task)}
                </span>
            }
            status={
                <Badge tone={tone} dot className="text-sm font-normal">
                    {label}
                </Badge>
            }
            subtitle={<About project={project} task={task} />}
            actions={<Actions project={project} task={task} onRetried={openTask} />}
        >
            <div className="grid gap-2" data-testid="task-progress">
                <TaskProgress task={task} />
                <div className="flex flex-wrap items-center gap-x-6 gap-y-1 text-sm">
                    <span className="text-text-secondary tabular-nums">{progressText(task)}</span>
                    <TaskCounts task={task} />
                </div>
            </div>
            <Notices task={task} />
            {waitsForApproval(task) && <ScopeApprovalGroups projectID={project.id} task={task} onRetried={openTask} />}
            <Disclosure summary="What was asked for">
                <DataList items={requestFacts(task)} />
            </Disclosure>
            <TaskHosts project={project} task={task} />
        </PageShell>
    );
}

function About({ project, task }: { project: Project; task: BulkTask }) {
    return (
        <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span>{TASK_KINDS[task.kind]}</span>
            <span>
                Started by {task.created_by_name || "a deleted user"}{" "}
                <RelativeTime value={new Date(task.created_at_ms)} />
            </span>
            {!!task.finished_at_ms && (
                <span>Took {formatSeconds(Math.max(1, (task.finished_at_ms - task.created_at_ms) / 1000))}</span>
            )}
            {task.retry_of && (
                <Link to={taskHref(project.slug, task.retry_of)} className="underline underline-offset-2 hover:text-text-primary">
                    Retry of an earlier task
                </Link>
            )}
        </span>
    );
}

function Actions({ project, task, onRetried }: { project: Project; task: BulkTask; onRetried: (next: BulkTask) => void }) {
    const qc = useQueryClient();
    const [open, setOpen] = useState<"cancel" | "retry" | null>(null);
    const waiting = task.counts.queued ?? 0;
    const running = task.counts.running ?? 0;
    return (
        <>
            {waiting > 0 && (
                <Button size="sm" variant="outline" onClick={() => setOpen("cancel")}>
                    Cancel task…
                </Button>
            )}
            {retryChoices(task).length > 0 && !noRetryReason(task) && (
                <Button size="sm" variant="outline" onClick={() => setOpen("retry")}>
                    Retry…
                </Button>
            )}
            <ConfirmDialog
                open={open === "cancel"}
                onOpenChange={(o) => !o && setOpen(null)}
                title="Cancel this task?"
                description={
                    <>
                        This stops the hosts that have not started: {waiting} at the moment. What is running cannot be stopped
                        {running > 0 && `, so ${plural(running, "host")} will still finish`}.
                    </>
                }
                confirmLabel="Stop the waiting hosts"
                destructive
                onConfirm={async () => {
                    await cancelBulkTask(project.id, task.id);
                    void qc.invalidateQueries({ queryKey: qk.bulkTasks(project.id) });
                    await qc.invalidateQueries({ queryKey: qk.bulkTask(project.id, task.id) });
                }}
            />
            {open === "retry" && (
                <RetryDialog projectID={project.id} task={task} onClose={() => setOpen(null)} onRetried={onRetried} />
            )}
        </>
    );
}

function Notices({ task }: { task: BulkTask }) {
    const unknown = task.counts.unknown ?? 0;
    const waiting = outcomeCount(task, "needs_approval");
    const noRetry = retryChoices(task).length > 0 && noRetryReason(task);
    return (
        <>
            {task.cancelled_at_ms && task.state === "running" && (
                <Alert>Cancelled. {plural(task.counts.running ?? 0, "host")} had started already and cannot be stopped.</Alert>
            )}
            {unknown > 0 && (
                <Alert tone="warning" title={`Nobody knows how it ended on ${plural(unknown, "host")}`}>
                    The server lost touch after it may have sent the request. {unknownMeaning(task.kind)} Check before you
                    retry.
                </Alert>
            )}
            {waiting > 0 && task.state === "running" && (
                <Alert>
                    {plural(waiting, "host waits", "hosts wait")} for an approval, which you can give once the task has finished.
                </Alert>
            )}
            {noRetry && <Alert>{noRetry}</Alert>}
        </>
    );
}

const mono = (value?: string) => value && <span className="font-mono text-xs break-all whitespace-pre-wrap">{value}</span>;

function requestFacts(t: BulkTask): DataListItem[] {
    const r = t.request ?? {};
    const shell = r.command === "sh" && r.args?.[0] === "-c" && r.args.length === 2;
    const facts: [string, DataListItem["value"] | undefined][] = [
        ["Command", mono(shell ? r.args?.[1] : [r.command, ...(r.args ?? [])].filter(Boolean).join(" "))],
        ["Run through", shell && mono("sh -c")],
        ["Directory", mono(r.cwd)],
        ["Time limit", r.timeout_ms && `${formatSeconds(r.timeout_ms / 1000)} per host`],
        ["Environment", mono(r.env_names?.join(", "))],
        ["Version", t.kind === "agent_upgrade" && (mono(r.target_version) || "The latest published build")],
        ["Channel", r.channel],
        ["Plugin", mono(r.plugin_id)],
        ["Version", mono(r.version)],
        ["Publisher key", mono(r.publisher_key_id)],
        [t.kind === "plugin_upgrade" ? "Newly granted" : "Granted", mono(r.granted_capabilities?.join(", "))],
        ["Hosts chosen by", mono(t.selector)],
        ["At the same time", `Up to ${plural(t.max_concurrency, "host")}`],
    ];
    return facts.flatMap(([label, value]) => (value ? [{ label, value }] : []));
}

const FILTERS = ["state"] as const;

function hostColumns(task: BulkTask): ServerColumn<BulkTaskHost>[] {
    const exec = task.kind === "exec";
    const columns: (ServerColumn<BulkTaskHost> | false)[] = [
        { id: "host", header: "Host", primary: true, cell: (h) => h.hostname || h.agent_id },
        {
            id: "state",
            header: "Status",
            phone: "beside",
            cell: (h) => {
                const { label, tone } = HOST_OUTCOMES[hostOutcome(h)];
                return (
                    <Badge tone={tone} dot className="text-sm font-normal" data-testid="host-state">
                        {label}
                    </Badge>
                );
            },
            filter: { options: outcomeCounts(task).map(({ outcome, label, count }) => ({ value: outcome, label, count })) },
        },
        exec && {
            id: "exit",
            header: "Exit code",
            className: "text-text-secondary tabular-nums",
            cell: (h) => h.exit_code ?? "—",
        },
        {
            id: "result",
            header: exec ? "Output" : "Result",
            phone: "below",
            className: "w-full max-w-0 text-text-secondary",
            cell: (h) => <Result kind={task.kind} host={h} />,
        },
        { id: "took", header: "Took", className: "text-text-secondary tabular-nums", cell: (h) => hostTook(h) ?? "—" },
    ];
    return columns.filter((c) => c !== false);
}

// Result is the start of what a command printed or, without that, what
// became of the host.
function Result({ kind, host }: { kind: BulkTask["kind"]; host: BulkTaskHost }) {
    const text = host.output ? host.output.split("\n", 1)[0] : hostSentence(kind, host);
    return (
        <span className={cn("block truncate text-text-secondary", host.output && "font-mono text-xs")} title={host.output || text}>
            {text}
        </span>
    );
}

const hostID = (h: BulkTaskHost) => String(h.seq);

function TaskHosts({ project, task }: { project: Project; task: BulkTask }) {
    const [params, setParams] = useSearchParams();
    const state = useTableState(FILTERS);
    const query = outcomeStates(state.filters.state);
    const page = usePagedList(
        // The state: read once more when the task ends.
        qk.bulkTaskHosts(project.id, task.id, { states: query, task: task.state }),
        (cursor) => listBulkTaskHosts(project.id, task.id, query, { cursor }),
        { keepPrevious: true, refetchInterval: task.state === "running" ? TASK_POLL_MS : undefined },
    );
    const columns = useMemo(() => hostColumns(task), [task]);
    const chosen = state.filters.state;
    const total = outcomeCounts(task).reduce((n, c) => (chosen.length === 0 || chosen.includes(c.outcome) ? n + c.count : n), 0);

    const hostParam = (seq?: number) => {
        const next = new URLSearchParams(params);
        if (seq === undefined) next.delete("host");
        else next.set("host", String(seq));
        return next;
    };
    const open = params.get("host");

    return (
        <>
            <DataTable<BulkTaskHost>
                mode="server"
                id="task-hosts"
                noun="host"
                state={state}
                columns={columns}
                page={page}
                total={total}
                totalUnfiltered={task.hosts}
                rowID={hostID}
                rowHref={(h) => `?${hostParam(h.seq)}`}
                toolbar={<CopyHosts projectID={project.id} task={task} states={query} count={total} />}
                empty={<StateView state="empty" title="No hosts" />}
            />
            {open !== null && /^\d+$/.test(open) && (
                <HostResultSheet
                    key={open}
                    project={project}
                    taskID={task.id}
                    kind={task.kind}
                    seq={Number(open)}
                    state={page.items?.find((h) => String(h.seq) === open)?.state ?? ""}
                    onClose={() => setParams(hostParam(), { replace: true })}
                />
            )}
        </>
    );
}

// CopyHosts copies names, one per line: of the failed hosts or, with a
// filter on, of the hosts it matches, over all pages.
function CopyHosts({
    projectID,
    task,
    states,
    count,
}: {
    projectID: string;
    task: BulkTask;
    states: readonly string[];
    count: number;
}) {
    const filtered = states.length > 0;
    const n = filtered ? count : outcomeCount(task, "failed");
    const copy = useMutation({
        mutationFn: async () => {
            const hosts = await listAllBulkTaskHosts(projectID, task.id, filtered ? states : outcomeStates(["failed"]));
            await copyText(hosts.map((h) => h.hostname || h.agent_id).join("\n"), `Copied ${plural(hosts.length, "host name")}`);
        },
    });
    if (n === 0) return null;
    return (
        <>
            <Button size="sm" variant="outline" loading={copy.isPending} onClick={() => copy.mutate()}>
                <Copy />
                {filtered ? "Copy these hosts" : "Copy failed hosts"}
            </Button>
            <InlineError error={copy.error} what="Could not load the hosts" />
        </>
    );
}
