import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";

interface ScheduledTaskAction {
    execute?: string;
    arguments?: string;
}

interface ScheduledTask {
    taskName?: string;
    taskPath?: string;
    state?: string;
    triggers?: string[];
    actions?: ScheduledTaskAction[];
    lastRunUnix?: number;
    nextRunUnix?: number;
    runAsUser?: string;
}

interface ListTasksResponse extends PluginAnswer {
    tasks?: ScheduledTask[];
}

const STATE_TONE: Record<string, Tone> = { Ready: "success", Running: "success", Queued: "warning" };

const state = (t: ScheduledTask) => t.state || "Unknown";
const at = (unix?: number) => (unix && unix > 0 ? new Date(unix * 1000).toLocaleString() : "—");

function action({ actions = [] }: ScheduledTask) {
    if (actions.length === 0) return undefined;
    const [{ execute = "—", arguments: args }] = actions;
    const more = actions.length > 1 && `(+${actions.length - 1} more)`;
    return [execute, args, more].filter(Boolean).join(" ");
}

const COLUMNS: readonly CompleteColumn<ScheduledTask>[] = [
    field("taskName", "Task", { primary: true }),
    field("taskPath", "Path", { mono: true, cut: true, phone: "below" }),
    field("state", "State", {
        text: state,
        filter: true,
        phone: "beside",
        cell: (t) => <Badge tone={STATE_TONE[state(t)] ?? "neutral"}>{state(t)}</Badge>,
    }),
    field("triggers", "Triggers", { cut: true, text: (t) => t.triggers?.join("; ") }),
    field("actions", "Action", { mono: true, cut: true, text: action }),
    field("nextRunUnix", "Next run", { phone: "left", search: undefined, cell: (t) => at(t.nextRunUnix) }),
    field("lastRunUnix", "Last run", { search: undefined, cell: (t) => at(t.lastRunUnix) }),
    field("runAsUser", "Run as", { filter: true, phone: "right" }),
];

const TOGGLES = [{ id: "include_disabled", label: "Include disabled" }];
const BY_NAME = { id: "taskName", desc: false };

export function Tasks(plugin: PluginUIProps) {
    return (
        <PluginTable<ListTasksResponse, ScheduledTask>
            plugin={plugin}
            method="list_tasks"
            id="scheduled-tasks"
            noun="task"
            toggles={TOGGLES}
            request={(on) => ({ include_disabled: on.includes("include_disabled") })}
            paged
            hostSearch="filter"
            rowsFrom={(r) => r.tasks}
            rowID={(t) => `${t.taskPath}${t.taskName}`}
            columns={COLUMNS}
            defaultSort={BY_NAME}
            search="Search name, path or action"
            empty="No scheduled tasks"
        />
    );
}
