import { useMemo } from "react";
import { History } from "lucide-react";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import StateView from "@/components/StateView";
import { useCurrentProject } from "@/layout/ProjectShell";
import { taskHref } from "@/layout/nav";
import type { BulkTask, Script } from "@/lib/api";
import { useBulkTaskPages } from "@/lib/queries/bulkTasks";
import { FIXED_TABLE } from "@/lib/useTableState";
import { TaskCounts } from "@/pages/tasks/TaskProgress";

import { at } from "./scripts";
import { type T, useT } from "@/i18n";
import { personName } from "@/lib/personName";

const secondary = "text-text-secondary";

function startedBy(t: T, run: BulkTask): string {
    if (run.scheduled) return t("scripts:runs.scheduled");
    if (run.new_hosts) return t("scripts:runs.newHosts");
    return personName(t, run.created_by_name);
}

const runColumns = (t: T): ServerColumn<BulkTask>[] => [
    {
        id: "time",
        header: t("scripts:column.time"),
        primary: true,
        cell: (run) => <span className="tabular-nums">{at(run.created_at_ms)}</span>,
    },
    { id: "result", header: t("scripts:column.result"), phone: "below", className: "whitespace-normal", cell: (run) => <TaskCounts task={run} /> },
    {
        id: "by",
        header: t("scripts:column.by"),
        phone: "left",
        className: secondary,
        cell: (run) => startedBy(t, run),
    },
];

function firstRun(t: T, script: Script): string {
    if (script.next_run_at_ms) return t("scripts:runs.due", { time: at(script.next_run_at_ms) });
    return script.new_hosts ? t("scripts:runs.nextHost") : t("scripts:runs.byHand");
}

/** Every run of a script that is still there, the latest first. */
export default function ScriptRuns({ script }: { script: Script }) {
    const t = useT();
    const project = useCurrentProject();
    const page = useBulkTaskPages(project.id, { script: script.id });
    const columns = useMemo(() => runColumns(t), [t]);
    return (
        <DataTable<BulkTask>
            mode="server"
            id="script-runs"
            noun="run"
            state={FIXED_TABLE}
            columns={columns}
            page={page}
            rowID={(run) => run.id}
            rowHref={(run) => taskHref(project.slug, run.id)}
            empty={
                <StateView
                    state="empty"
                    icon={<History />}
                    title={t("scripts:runs.none")}
                    description={firstRun(t, script)}
                />
            }
        />
    );
}
