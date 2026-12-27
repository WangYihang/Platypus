import { ListChecks } from "lucide-react";
import { useMemo } from "react";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import { taskHref } from "@/layout/nav";
import type { BulkTask, BulkTaskKind } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useBulkTaskPages } from "@/lib/queries/bulkTasks";
import { listWords } from "@/lib/listWords";
import { useAccess } from "@/lib/useAccess";
import { useIsPhone } from "@/lib/useMediaQuery";
import { useTableState } from "@/lib/useTableState";

import TaskProgress, { TaskCounts, progressText } from "./TaskProgress";
import { TASK_NEEDS, isCommand, kindLabel, taskState, taskTitle } from "./tasks";
import { type T, useT } from "@/i18n";
import { personName } from "@/lib/personName";

const TASK_KIND_LIST = Object.keys(TASK_NEEDS) as BulkTaskKind[];

const FILTERS = ["kind", "state"] as const;

type Kinds = readonly { value: string; label: string }[];

const secondary = "text-text-secondary";

function taskColumns(t: T, kinds: Kinds): ServerColumn<BulkTask>[] {
    return [
        {
            id: "title",
            header: t("tasks:task"),
            primary: true,
            cell: (task) => (
                <span className={cn("block max-w-80 truncate", isCommand(task) && "font-mono")} title={taskTitle(task)}>
                    {taskTitle(task)}
                </span>
            ),
        },
        {
            id: "state",
            header: t("common:column.status"),
            phone: "beside",
            cell: (task) => {
                const { label, tone } = taskState(task);
                return (
                    <Badge tone={tone} dot className="text-sm font-normal">
                        {label}
                    </Badge>
                );
            },
            filter: { options: [{ value: "running", label: t("tasks:state.running") }] },
        },
        {
            id: "kind",
            header: t("common:column.kind"),
            className: secondary,
            cell: (task) => (task.script_id ? t("tasks:script") : kindLabel(task.kind)),
            filter: kinds.length > 1 ? { options: kinds } : undefined,
        },
        {
            id: "progress",
            header: t("common:column.progress"),
            className: secondary,
            cell: (task) => (
                <span className="flex items-center gap-3">
                    <TaskProgress task={task} className="w-20" />
                    <span className="tabular-nums">{progressText(task)}</span>
                </span>
            ),
        },
        { id: "outcome", header: t("tasks:column.outcome"), phone: "below", cell: (task) => <Outcome task={task} /> },
        {
            id: "by",
            header: t("tasks:column.by"),
            phone: "left",
            className: secondary,
            cell: (task) => personName(t, task.created_by_name, t("tasks:deletedUser")),
        },
        {
            id: "created",
            header: t("common:column.started"),
            phone: "right",
            className: secondary,
            cell: (task) => <RelativeTime value={new Date(task.created_at_ms)} className={secondary} />,
        },
    ];
}

// TasksPage lists what goes on, or went on, on the hosts, newest first. The
// server leaves out the kinds the caller may not see.
export default function TasksPage() {
    const t = useT();
    const project = useCurrentProject();
    const { can } = useAccess(project.id);
    const state = useTableState(FILTERS);
    const { kind, state: status } = state.filters;
    const page = useBulkTaskPages(project.id, { kinds: kind, active: status.includes("running") });
    const columns = useMemo(
        () => taskColumns(t, TASK_KIND_LIST.filter((k) => can(TASK_NEEDS[k])).map((value) => ({ value, label: kindLabel(value) }))),
        [t, can],
    );
    const ways = [
        can(TASK_NEEDS.exec) && t("tasks:empty.command"),
        can(TASK_NEEDS.agent_upgrade) && t("tasks:empty.upgrade"),
        can(TASK_NEEDS.plugin_install) && t("tasks:empty.plugin"),
    ].filter((w) => w !== false);
    return (
        <PageBody>
            <DataTable<BulkTask>
                key={project.id}
                mode="server"
                id="tasks"
                noun="task"
                state={state}
                columns={columns}
                page={page}
                rowID={taskID}
                rowHref={(task) => taskHref(project.slug, task.id)}
                empty={
                    <StateView
                        state="empty"
                        icon={<ListChecks />}
                        title={t("tasks:empty.title")}
                        description={ways.length ? t("tasks:empty.description", { ways: listWords(ways, "or") }) : t("tasks:empty.report")}
                    />
                }
            />
        </PageBody>
    );
}

/** On a phone, which has no column for the progress, also how far the only host is. */
function Outcome({ task }: { task: BulkTask }) {
    const phone = useIsPhone();
    return (
        <span className="flex flex-wrap items-center gap-x-3">
            <TaskCounts task={task} />
            {phone && task.hostname && <span className="text-xs text-text-secondary tabular-nums">{progressText(task)}</span>}
        </span>
    );
}

const taskID = (task: BulkTask) => task.id;
