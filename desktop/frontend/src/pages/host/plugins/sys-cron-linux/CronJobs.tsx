import { useMemo } from "react";

import type { CompleteColumn } from "@/components/DataTable";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import { ToAutostart } from "../sys-autostart/ToAutostart";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import { type T, useT, word } from "@/i18n";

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

const columns = (t: T): readonly CompleteColumn<CronJob>[] => [
    field("command", t("system:columns.command"), { primary: true, mono: true, cut: true }),
    field("schedule", t("system:cron.schedule"), { mono: true, phone: "left" }),
    field("user", t("system:columns.user"), { filter: true, phone: "right" }),
    field("kind", t("system:columns.kind"), { filter: true, label: (kind) => word("system:cron.kinds", kind) }),
    field("source", t("system:columns.source"), { mono: true, cut: true }),
    field("enabled", t("system:columns.enabled"), {
        filter: true,
        text: (j) => (j.enabled === false ? "off" : "on"),
        label: (v) => word("system:shared.onOff", v),
    }),
];

export function CronJobs(plugin: PluginUIProps) {
    const t = useT();
    return (
        <PluginTable<ListCronJobsResponse, CronJob>
            plugin={plugin}
            method="list_cron_jobs"
            id="cron-jobs"
            noun="job"
            toggles={[{ id: "include_disabled", label: t("system:cron.includeDisabled") }]}
            request={(on) => ({ include_disabled: on.includes("include_disabled") })}
            rowsFrom={(r) => r.jobs}
            rowID={(j) => JSON.stringify(j)}
            columns={useMemo(() => columns(t), [t])}
            search={t("system:cron.search")}
            aside={<ToAutostart kind="cron" />}
            empty={t("system:cron.none")}
        />
    );
}
