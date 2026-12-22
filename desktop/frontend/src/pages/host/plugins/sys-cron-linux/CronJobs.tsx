import type { CompleteColumn } from "@/components/DataTable";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import { ToAutostart } from "../sys-autostart/ToAutostart";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";

interface CronJob {
    source?: string;
    user?: string;
    schedule?: string;
    command?: string;
    kind?: string;
    lineNo?: number;
    enabled?: boolean;
}

interface ListCronJobsResponse extends PluginAnswer {
    jobs?: CronJob[];
}

const KIND_LABEL: Record<string, string> = {
    crontab: "user",
    system_crontab: "system",
    cron_d: "cron.d",
    run_parts: "run-parts",
    anacron: "anacron",
};

const COLUMNS: readonly CompleteColumn<CronJob>[] = [
    field("command", "Command", { primary: true, mono: true, cut: true }),
    field("schedule", "Schedule", { mono: true, phone: "left" }),
    field("user", "User", { filter: true, phone: "right" }),
    field("kind", "Kind", { filter: true, text: (j) => KIND_LABEL[j.kind ?? ""] ?? j.kind }),
    field("source", "Source", { mono: true, cut: true }),
    field("enabled", "Enabled", { filter: true, text: (j) => (j.enabled === false ? "Off" : "On") }),
];

const TOGGLES = [{ id: "include_disabled", label: "Include disabled / commented-out" }];

export function CronJobs(plugin: PluginUIProps) {
    return (
        <PluginTable<ListCronJobsResponse, CronJob>
            plugin={plugin}
            method="list_cron_jobs"
            id="cron-jobs"
            noun="job"
            toggles={TOGGLES}
            request={(on) => ({ include_disabled: on.includes("include_disabled") })}
            rowsFrom={(r) => r.jobs}
            rowID={(j) => JSON.stringify(j)}
            columns={COLUMNS}
            search="Search command, user or file"
            aside={<ToAutostart kind="cron" />}
            empty="No cron jobs"
        />
    );
}
