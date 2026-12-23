import { useMemo } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import { locale, type T, t, useT, word } from "@/i18n";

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

const state = (t: ScheduledTask) => t.state || "Unknown"; // i18n-ignore: a state of Windows
const at = (unix?: number) => (unix && unix > 0 ? new Date(unix * 1000).toLocaleString(locale()) : "—");

function action({ actions = [] }: ScheduledTask) {
    const [first, ...others] = actions;
    if (!first) return undefined;
    const { execute = "—", arguments: args } = first;
    const more = others.length > 0 && t("system:tasks.moreActions", { n: others.length });
    return [execute, args, more].filter(Boolean).join(" ");
}

const stateLabel = (s: string) => word("system:tasks.states", s);

const columns = (t: T): readonly CompleteColumn<ScheduledTask>[] => [
    field("taskName", t("system:tasks.task"), { primary: true }),
    field("taskPath", t("system:columns.path"), { mono: true, cut: true, phone: "below" }),
    field("state", t("system:columns.state"), {
        text: state,
        label: stateLabel,
        filter: true,
        phone: "beside",
        cell: (task) => <Badge tone={STATE_TONE[state(task)] ?? "neutral"}>{stateLabel(state(task))}</Badge>,
    }),
    field("triggers", t("system:tasks.triggers"), { cut: true, text: (task) => task.triggers?.join("; ") }),
    field("actions", t("system:tasks.action"), { mono: true, cut: true, text: action }),
    field("nextRunUnix", t("system:tasks.nextRun"), { phone: "left", search: undefined, cell: (task) => at(task.nextRunUnix) }),
    field("lastRunUnix", t("system:tasks.lastRun"), { search: undefined, cell: (task) => at(task.lastRunUnix) }),
    field("runAsUser", t("system:tasks.runAs"), { filter: true, phone: "right" }),
];

const BY_NAME = { id: "taskName", desc: false };

export function Tasks(plugin: PluginUIProps) {
    const t = useT();
    return (
        <PluginTable<ListTasksResponse, ScheduledTask>
            plugin={plugin}
            method="list_tasks"
            id="scheduled-tasks"
            noun="task"
            toggles={[{ id: "include_disabled", label: t("system:shared.includeDisabled") }]}
            request={(on) => ({ include_disabled: on.includes("include_disabled") })}
            paged
            hostSearch="filter"
            rowsFrom={(r) => r.tasks}
            rowID={(task) => `${task.taskPath}${task.taskName}`}
            columns={useMemo(() => columns(t), [t])}
            defaultSort={BY_NAME}
            search={t("system:tasks.search")}
            empty={t("system:tasks.none")}
        />
    );
}
