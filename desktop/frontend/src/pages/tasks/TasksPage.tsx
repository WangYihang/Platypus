import { ListChecks } from "lucide-react";
import { useMemo } from "react";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import { taskHref } from "@/layout/nav";
import type { BulkTask } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useBulkTaskPages } from "@/lib/queries/bulkTasks";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";
import { useTableState } from "@/lib/useTableState";

import TaskProgress, { TaskCounts, progressText } from "./TaskProgress";
import { TASK_KINDS, taskState, taskTitle } from "./tasks";

const FILTERS = ["kind", "state"] as const;

const KIND_OPTIONS = Object.entries(TASK_KINDS).map(([value, label]) => ({ value, label }));

const secondary = "text-text-secondary";

function taskColumns(everyKind: boolean): ServerColumn<BulkTask>[] {
    return [
        {
            id: "title",
            header: "Task",
            primary: true,
            cell: (t) => (
                <span className={cn("block max-w-80 truncate", t.kind === "exec" && "font-mono")} title={taskTitle(t)}>
                    {taskTitle(t)}
                </span>
            ),
        },
        {
            id: "state",
            header: "Status",
            phone: "beside",
            cell: (t) => {
                const { label, tone } = taskState(t);
                return (
                    <Badge tone={tone} dot className="text-sm font-normal">
                        {label}
                    </Badge>
                );
            },
            filter: { options: [{ value: "running", label: "Running" }] },
        },
        {
            id: "kind",
            header: "Kind",
            className: secondary,
            cell: (t) => TASK_KINDS[t.kind],
            // An operator sees one kind only: commands.
            filter: everyKind ? { options: KIND_OPTIONS } : undefined,
        },
        {
            id: "progress",
            header: "Progress",
            className: secondary,
            cell: (t) => (
                <span className="flex items-center gap-3">
                    <TaskProgress task={t} className="w-20" />
                    <span className="tabular-nums">{progressText(t)}</span>
                </span>
            ),
        },
        { id: "outcome", header: "Outcome", phone: "below", cell: (t) => <TaskCounts task={t} /> },
        {
            id: "by",
            header: "Started by",
            phone: "left",
            className: secondary,
            cell: (t) => t.created_by_name || "A deleted user",
        },
        {
            id: "created",
            header: "Started",
            phone: "right",
            className: secondary,
            cell: (t) => <RelativeTime value={new Date(t.created_at_ms)} className={secondary} />,
        },
    ];
}

// TasksPage lists what was done to many hosts at once, newest first. The
// server leaves out the kinds the caller may not see.
export default function TasksPage() {
    const project = useCurrentProject();
    const admin = hasRole(useProjectRole(project.id), "admin");
    const state = useTableState(FILTERS);
    const { kind, state: status } = state.filters;
    const page = useBulkTaskPages(project.id, { kinds: kind, active: status.includes("running") });
    const columns = useMemo(() => taskColumns(admin), [admin]);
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
                rowHref={(t) => taskHref(project.slug, t.id)}
                empty={
                    <StateView
                        state="empty"
                        icon={<ListChecks />}
                        title="No tasks yet"
                        description={`Select hosts under Hosts to run a command on them${
                            admin ? ", upgrade their agents or install a plugin" : ""
                        }. What becomes of it on each host is kept here.`}
                    />
                }
            />
        </PageBody>
    );
}

const taskID = (t: BulkTask) => t.id;
