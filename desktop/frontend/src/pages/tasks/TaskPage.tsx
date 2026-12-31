import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Copy } from "lucide-react";
import { Link, useParams, useSearchParams } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataList, { type DataListItem } from "@/components/DataList";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import PageShell from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref, projectHref, scriptHref, taskHref } from "@/layout/nav";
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
import { TASK_POLL_MS, useBulkTask, waitsForPlace } from "@/lib/queries/bulkTasks";
import { type PagedList, usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { formatBytes } from "@/lib/format";
import { clockTime, formatSeconds } from "@/lib/time";
import { type TableState, useTableState } from "@/lib/useTableState";

import HostResultSheet, { hostTook } from "./HostResultSheet";
import InstallUpdatesDialog from "./InstallUpdatesDialog";
import LastWayIn from "./LastWayIn";
import RestoreDialog from "./RestoreDialog";
import RetryDialog from "./RetryDialog";
import ScopeApprovalGroups from "./ScopeApprovalGroups";
import { checkIsOld, isFix, isPackageKind } from "./packageUpdates";
import { canRestore, restoreLabel } from "./restore";
import { isOnePlace, placeOf } from "./onePlace";
import { folderView, isRemovalKind, remaining } from "./removed";
import { isFileKind } from "./sentFile";
import { isKeyKind, keyNames } from "./sshKeys";
import TaskProgress, { TaskCounts, progressText } from "./TaskProgress";
import {
    HOST_OUTCOMES,
    isCommand,
    harmless,
    kindLabel,
    hostOutcome,
    hostSentence,
    noRetryReason,
    outcomeCount,
    outcomeCounts,
    outcomeLabel,
    outcomeStates,
    runningPart,
    retryChoices,
    taskState,
    taskTitle,
    unknownMeaning,
    waitsForApproval,
} from "./tasks";
import { useOpenTask } from "./useOpenTask";
import { type T, t, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { personName } from "@/lib/personName";

// TaskPage is one bulk task: how far it is, what became of it on each host,
// and what can be done about that. It follows a running task and stays
// after it.
export default function TaskPage() {
    const t = useT(); // the parts below follow it
    const project = useCurrentProject();
    const { taskId = "" } = useParams();
    const { data: task, error, refetch } = useBulkTask(project.id, taskId);
    if (!task) {
        return (
            <PageShell back={backTo(project)} title={t("tasks:task")}>
                <StateView state="loading" what={t("tasks:theTask")} error={error} onRetry={refetch} />
            </PageShell>
        );
    }
    // The key: a retry leads from one task's page to another's.
    return <Task key={task.id} project={project} task={task} />;
}

const backTo = (project: Project) => ({ to: projectHref(project.slug, "activity/tasks"), label: t("layout:nav.tasks") });

function Task({ project, task }: { project: Project; task: BulkTask }) {
    const { label, tone } = taskState(task);
    const openTask = useOpenTask();
    const state = useTableState(FILTERS);
    const states = outcomeStates(state.filters.state, task);
    const page = usePagedList(
        // The state: read once more when the task ends.
        qk.bulkTaskHosts(project.id, task.id, { states, task: task.state }),
        (cursor) => listBulkTaskHosts(project.id, task.id, states, { cursor }),
        { keepPrevious: true, refetchInterval: task.state === "running" ? TASK_POLL_MS : undefined },
    );
    return (
        <PageShell
            back={backTo(project)}
            title={
                <span className={cn(isCommand(task) && "font-mono text-lg")} title={taskTitle(task)}>
                    {taskTitle(task)}
                </span>
            }
            status={
                <Badge tone={tone} dot className="text-sm font-normal">
                    {label}
                </Badge>
            }
            subtitle={<About project={project} task={task} />}
            actions={<Actions project={project} task={task} left={remaining(task, page.items)} onRetried={openTask} />}
        >
            <div className="grid gap-2" data-testid="task-progress">
                <TaskProgress task={task} part={runningPart(page.items ?? [])} />
                <div className="flex flex-wrap items-center gap-x-6 gap-y-1 text-sm">
                    <span className="text-text-secondary tabular-nums">{progressText(task)}</span>
                    <TaskCounts task={task} />
                </div>
            </div>
            <Notices task={task} />
            {waitsForApproval(task) &&
                (isKeyKind(task.kind) ? (
                    <LastWayIn projectID={project.id} task={task} onStarted={openTask} />
                ) : (
                    <ScopeApprovalGroups projectID={project.id} task={task} onRetried={openTask} />
                ))}
            {!isOnePlace(task.kind) && (
                <Disclosure summary={t("tasks:request.title")}>
                    <DataList items={requestFacts(task)} />
                </Disclosure>
            )}
            <TaskHosts project={project} task={task} state={state} states={states} page={page} />
        </PageShell>
    );
}

function About({ project, task }: { project: Project; task: BulkTask }) {
    return (
        <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            {task.script_id ? (
                <Link to={scriptHref(project.slug, task.script_id)} className="underline underline-offset-2 hover:text-text-primary">
                    {t("tasks:script")}
                </Link>
            ) : (
                kindLabel(task.kind) !== taskTitle(task) && <span>{kindLabel(task.kind)}</span>
            )}
            {task.scheduled && <span>{t("tasks:scheduled")}</span>}
            {task.new_hosts && <span>{t("tasks:newHosts")}</span>}
            <span>
                <Trans
                    k="tasks:startedBy"
                    values={{ user: personName(t, task.created_by_name, t("tasks:aDeletedUser")) }}
                    parts={{ time: <RelativeTime value={new Date(task.created_at_ms)} /> }}
                />
            </span>
            {task.host_user && (
                <span>
                    <Trans k="common:asHostUser" values={{ user: task.host_user }} parts={{ user: <Mono /> }} />
                </span>
            )}
            {!!task.finished_at_ms && (
                <span>{t("tasks:took", { time: formatSeconds(Math.max(1, (task.finished_at_ms - task.created_at_ms) / 1000)) })}</span>
            )}
            {task.retry_of && (
                <Link to={taskHref(project.slug, task.retry_of)} className="underline underline-offset-2 hover:text-text-primary">
                    {t("tasks:retryOf")}
                </Link>
            )}
            {task.retried_as && (
                <Link to={taskHref(project.slug, task.retried_as)} className="underline underline-offset-2 hover:text-text-primary">
                    {t("tasks:retriedAs")}
                </Link>
            )}
        </span>
    );
}

function Actions({ project, task, left, onRetried }: { project: Project; task: BulkTask; left?: number; onRetried: (next: BulkTask) => void }) {
    const [open, setOpen] = useState<"cancel" | "retry" | "install" | "restore" | null>(null);
    const checked = task.kind === "package_check" && task.state === "finished" && !!task.counts.succeeded;
    return (
        <>
            {checked && !checkIsOld(task) && (
                <Button size="sm" onClick={() => setOpen("install")}>
                    {t("tasks:updates.install.open")}
                </Button>
            )}
            {canRestore(task) && (
                <Button size="sm" variant="outline" onClick={() => setOpen("restore")}>
                    {restoreLabel(task.kind)}
                </Button>
            )}
            {task.can_cancel && (
                <Button size="sm" variant="outline" onClick={() => setOpen("cancel")}>
                    {t("tasks:cancel.open")}
                </Button>
            )}
            {retryChoices(task).length > 0 && !noRetryReason(task) && (
                <Button size="sm" variant="outline" onClick={() => setOpen("retry")}>
                    {t("tasks:retry.open")}
                </Button>
            )}
            <CancelDialog project={project} task={task} open={open === "cancel"} onClose={() => setOpen(null)} />
            {open === "install" && (
                <InstallUpdatesDialog projectID={project.id} check={task} onClose={() => setOpen(null)} onStarted={onRetried} />
            )}
            {open === "restore" && (
                <RestoreDialog projectID={project.id} task={task} onClose={() => setOpen(null)} onStarted={onRetried} />
            )}
            {open === "retry" && (
                <RetryDialog projectID={project.id} task={task} left={left} onClose={() => setOpen(null)} onRetried={onRetried} />
            )}
        </>
    );
}

function CancelDialog({ project, task, open, onClose }: { project: Project; task: BulkTask; open: boolean; onClose: () => void }) {
    const qc = useQueryClient();
    const { queued: waiting = 0, running = 0 } = task.counts;
    // Such a task stops at its next step; the others leave out the hosts that wait.
    const removal = isRemovalKind(task.kind);
    const stops = removal || isOnePlace(task.kind);
    const rest = running > 0 ? t("tasks:cancel.descriptionRunning", { waiting, count: running }) : t("tasks:cancel.description", { waiting });
    return (
        <ConfirmDialog
            open={open}
            onOpenChange={(o) => !o && onClose()}
            title={t("tasks:cancel.title")}
            description={stops ? t(removal ? "tasks:cancel.removal" : waitsForPlace(task) ? "tasks:cancel.read" : "tasks:cancel.scan") : rest}
            confirmLabel={t("tasks:cancel.confirm")}
            leaveLabel={t("tasks:cancel.keep")}
            destructive
            onConfirm={async () => {
                await cancelBulkTask(project.id, task.id);
                void qc.invalidateQueries({ queryKey: qk.bulkTasks(project.id) });
                await qc.invalidateQueries({ queryKey: qk.bulkTask(project.id, task.id) });
            }}
        />
    );
}

function Notices({ task }: { task: BulkTask }) {
    const waiting = outcomeCount(task, "needs_approval");
    const noRetry = retryChoices(task).length > 0 && noRetryReason(task);
    return (
        <>
            {task.cancelled_at_ms && task.state === "running" && !isRemovalKind(task.kind) && (
                <Alert>{t("tasks:cancel.stillRunning", { count: task.counts.running ?? 0 })}</Alert>
            )}
            <Warnings task={task} />
            {isFix(task) && task.state === "finished" && <WaitsForRestart task={task} />}
            {task.kind === "package_check" && task.state === "finished" && checkIsOld(task) && (
                <Alert>{t("tasks:updates.install.old")}</Alert>
            )}
            {waiting > 0 && task.state === "running" && (
                <Alert>
                    {t("tasks:approval.later", { count: waiting })}
                </Alert>
            )}
            {noRetry && <Alert>{noRetry}</Alert>}
        </>
    );
}

// WaitsForRestart says that the new version alone is not enough, and on which
// page the hosts are that did not get it.
function WaitsForRestart({ task }: { task: BulkTask }) {
    const project = useCurrentProject();
    const checkID = task.request?.check_id ?? "";
    const { data: check } = useBulkTask(project.id, checkID);
    const [hosts, services] = [outcomeCount(task, "needs_restart"), outcomeCount(task, "needs_service_restart")];
    const left = check ? outcomeCount(check, "cannot_update") : 0;
    if (hosts + services + left === 0) return null;
    return (
        <Alert
            tone="warning"
            title={hosts + services > 0 ? t("tasks:fix.waiting", { count: hosts + services }) : t("tasks:fix.left", { count: left })}
            action={
                left > 0 && (
                    <Button asChild size="sm" variant="outline">
                        <Link to={taskHref(project.slug, checkID)}>{t("tasks:fix.check")}</Link>
                    </Button>
                )
            }
        >
            {hosts + services > 0 && [
                t("tasks:fix.until"),
                hosts > 0 && t("tasks:fix.hosts", { count: hosts }),
                services > 0 && t("tasks:fix.services", { count: services }),
                left > 0 && t("tasks:fix.others", { count: left }),
            ].filter(Boolean).join(t("common:space"))}
        </Alert>
    );
}

function Warnings({ task }: { task: BulkTask }) {
    const unknown = task.counts.unknown ?? 0;
    const stopped = task.codes?.stopped ?? 0;
    return (
        <>
            {unknown > 0 && (
                <Alert tone="warning" title={t("tasks:unknown.title", { count: unknown })}>
                    {[!task.codes?.still_working && t("tasks:unknown.lostTouch"), unknownMeaning(task.kind), !isPackageKind(task.kind) && !harmless(task.kind) && !isRemovalKind(task.kind) && t("tasks:unknown.check")].filter(Boolean).join(t("common:space"))}
                </Alert>
            )}
            {stopped > 0 && (
                <Alert tone="warning" title={t("tasks:stopped.title", { count: stopped })}>
                    {t("tasks:stopped.why")}
                </Alert>
            )}
        </>
    );
}

const mono = (value?: string) => value && <span className="font-mono text-xs break-all whitespace-pre-wrap">{value}</span>;

// commandOf is the command line and what it ran through.
function commandOf({ command, args = [], shell, interpreter }: NonNullable<BulkTask["request"]>) {
    // Before there was `shell`, the web UI sent sh and -c itself.
    if (command === "sh" && args[0] === "-c" && args.length === 2) return { line: args[1], through: mono("sh -c") };
    if (interpreter) return { line: command, through: mono(interpreter) };
    return { line: [command, ...args].filter(Boolean).join(" "), through: shell && t("tasks:request.shell") };
}

function fileFacts({ kind, request: r = {}, file_until_ms: until }: BulkTask): [string, DataListItem["value"] | undefined][] {
    if (!isFileKind(kind)) return [];
    return [
        [t("tasks:request.file"), mono(`${r.name} (${formatBytes(r.size)})`)],
        [t("tasks:request.path"), mono(r.path)],
        [t("tasks:request.owner"), mono(r.owner)],
        [t("tasks:request.mode"), mono(r.mode)],
        ["SHA256", mono(r.sha256)],
        [t("tasks:request.fileUntil"), clockTime(until)],
    ];
}

function requestFacts(task: BulkTask): DataListItem[] {
    const r = task.request ?? {};
    const { line, through } = commandOf(r);
    const facts: [string, DataListItem["value"] | undefined][] = [
        [t("tasks:request.command"), mono(line)],
        [t("tasks:request.through"), through],
        [t("tasks:request.target"), task.kind === "connect_check" && mono(task.title)],
        [t("tasks:request.directory"), mono(r.cwd)],
        [t("tasks:request.timeout"), r.timeout_ms && t("tasks:request.perHost", { time: formatSeconds(r.timeout_ms / 1000) })],
        [t("tasks:request.environment"), mono(r.env_names?.join(", "))],
        [t("tasks:request.version"), task.kind === "agent_upgrade" && (mono(r.target_version) || t("tasks:request.latest"))],
        [t("tasks:request.channel"), r.channel],
        [t("tasks:request.plugin"), mono(r.plugin_id)],
        [t("tasks:request.version"), mono(r.version)],
        [t("tasks:request.publisherKey"), mono(r.publisher_key_id)],
        [task.kind === "plugin_upgrade" ? t("tasks:request.newlyGranted") : t("tasks:request.granted"), mono(r.granted_capabilities?.join(", "))],
        [t("tasks:request.keys"), mono(keyNames(task))],
        [t("tasks:request.user"), mono(r.user)],
        ...fileFacts(task),
        [t("tasks:request.paths"), mono(r.paths?.join("\n"))],
        [t("tasks:request.includes"), [r.commands && t("tasks:request.commands"), r.values && t("tasks:request.values")].filter(Boolean).join(t("common:comma"))],
        [t("tasks:request.updates"), isPackageKind(task.kind) && updatesOf(r)],
        [t("tasks:request.restart"), r.restart && t("tasks:request.restartIfNeeded")],
        [t("tasks:request.selector"), mono(task.selector)],
        [t("tasks:request.concurrency"), t("tasks:request.upTo", { count: task.max_concurrency })],
    ];
    return facts.flatMap(([label, value]) => (value ? [{ label, value }] : []));
}

const updatesOf = (r: NonNullable<BulkTask["request"]>) =>
    r.security_only ? t("tasks:request.securityOnly") : r.packages ? mono(r.packages.join(", ")) : t("tasks:request.allUpdates");

const FILTERS = ["state"] as const;

function hostColumns(t: T, task: BulkTask): ServerColumn<BulkTaskHost>[] {
    const exec = task.kind === "exec";
    const columns: (ServerColumn<BulkTaskHost> | false)[] = [
        { id: "host", header: t("common:column.host"), primary: true, cell: (h) => h.hostname || h.agent_id },
        {
            id: "state",
            header: t("common:column.status"),
            phone: "beside",
            cell: (h) => {
                const outcome = hostOutcome(h);
                return (
                    <Badge tone={HOST_OUTCOMES[outcome].tone} dot className="text-sm font-normal" data-testid="host-state">
                        {outcomeLabel(outcome)}
                    </Badge>
                );
            },
            filter: { options: outcomeCounts(task).map(({ outcome, label, count }) => ({ value: outcome, label, count })) },
        },
        exec && {
            id: "exit",
            header: t("common:column.exitCode"),
            className: "text-text-secondary tabular-nums",
            cell: (h) => h.exit_code ?? "—",
        },
        {
            id: "result",
            header: exec ? t("tasks:column.output") : t("tasks:column.result"),
            phone: "below",
            className: "w-full text-text-secondary md:max-w-0",
            cell: (h) => <Result kind={task.kind} host={h} />,
        },
        { id: "took", header: t("common:column.took"), align: "right", className: "text-text-secondary tabular-nums", cell: (h) => hostTook(h) ?? "—" },
    ];
    return columns.filter((c) => c !== false);
}

// Result is the start of what a command printed or, without that, what
// became of the host.
function Result({ kind, host }: { kind: BulkTask["kind"]; host: BulkTaskHost }) {
    const text = host.output ? host.output.split("\n", 1)[0] : hostSentence(kind, host);
    return (
        <span className={cn("line-clamp-2 text-text-secondary md:block md:truncate", host.output && "font-mono text-xs")} title={host.output || text}>
            {text}
        </span>
    );
}

const hostID = (h: BulkTaskHost) => String(h.seq);

interface TaskHostsProps {
    project: Project;
    task: BulkTask;
    state: TableState<(typeof FILTERS)[number]>;
    /** What the server is asked for. */
    states: readonly string[];
    page: PagedList<BulkTaskHost>;
}

function TaskHosts({ project, task, state, states, page }: TaskHostsProps) {
    const t = useT();
    const [params, setParams] = useSearchParams();
    const columns = useMemo(() => hostColumns(t, task), [t, task]);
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
                // A report has the id of its task.
                rowHref={(h) => {
                    if (h.state !== "succeeded") return `?${hostParam(h.seq)}`;
                    if (task.kind === "host_report") return `${hostHref(project.slug, h.host_id, "reports")}?report=${task.id}`;
                    const place = placeOf(task);
                    return place ? hostHref(project.slug, h.host_id, place) : `?${hostParam(h.seq)}`;
                }}
                toolbar={<CopyHosts projectID={project.id} task={task} states={states} count={total} />}
                empty={<StateView state="empty" title={t("tasks:noHosts")} />}
            />
            {open !== null && /^\d+$/.test(open) && (
                <HostResultSheet
                    key={open}
                    project={project}
                    taskID={task.id}
                    kind={task.kind}
                    view={placeOf(task) ?? folderView(task)}
                    folder={isRemovalKind(task.kind)}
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
            const hosts = await listAllBulkTaskHosts(projectID, task.id, filtered ? states : outcomeStates(["failed"], task));
            await copyText(hosts.map((h) => h.hostname || h.agent_id).join("\n"), t("tasks:copy.done", { count: hosts.length }));
        },
    });
    if (n === 0 || task.hosts === 1) return null;
    return (
        <>
            <Button size="sm" variant="outline" loading={copy.isPending} onClick={() => copy.mutate()}>
                <Copy />
                {filtered ? t("tasks:copy.filtered") : t("tasks:copy.failed")}
            </Button>
            <InlineError error={copy.error} what={t("tasks:copy.notLoaded")} />
        </>
    );
}
