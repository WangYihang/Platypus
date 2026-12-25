import { useMemo } from "react";
import { FileCode, LibraryBig, Plus } from "lucide-react";
import { Link } from "react-router-dom";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { ScopeText } from "@/components/HostScope";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { newScriptHref, readyScriptsHref, scriptHref, taskHref } from "@/layout/nav";
import type { Script } from "@/lib/api";
import { useScripts } from "@/lib/queries/scripts";
import { useAccess } from "@/lib/useAccess";
import { FIXED_TABLE } from "@/lib/useTableState";
import { TaskCounts } from "@/pages/tasks/TaskProgress";

import { savedBy, whenItRuns } from "./scripts";
import { type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

// ScriptsPage is the saved scripts of the project with how the last run of
// each ended.
export default function ScriptsPage() {
    const t = useT();
    const project = useCurrentProject();
    const { data, error, refetch } = useScripts(project.id);
    const columns = useMemo(() => scriptColumns(t, project.slug), [t, project.slug]);
    // Whoever sees only some hosts saves no script: others run it on all.
    const limited = useAccess(project.id).hostTags.length > 0;
    const add = limited ? null : (
        <div className="flex flex-wrap items-center gap-2">
            <Button asChild size="sm" variant="outline">
                <Link to={readyScriptsHref(project.slug)}>
                    <LibraryBig />
                    {t("scripts:ready.title")}
                </Link>
            </Button>
            <Button asChild size="sm">
                <Link to={newScriptHref(project.slug)}>
                    <Plus />
                    {t("scripts:add")}
                </Link>
            </Button>
        </div>
    );
    return (
        <PageBody>
            <p className="text-sm text-text-secondary">{t(limited ? "scripts:limited" : "scripts:subtitle")}</p>
            <DataTable<Script>
                mode="complete"
                id="scripts"
                noun="script"
                state={FIXED_TABLE}
                columns={columns}
                rows={data}
                error={error}
                refetch={refetch}
                rowID={(s) => s.id}
                rowHref={(s) => scriptHref(project.slug, s.id)}
                toolbar={add}
                empty={<StateView state="empty" icon={<FileCode />} title={t("scripts:none")} description={t("scripts:noneWhy")} action={add} />}
            />
        </PageBody>
    );
}

const secondary = "text-text-secondary";

const scriptColumns = (t: T, slug: string): CompleteColumn<Script>[] => [
    {
        id: "name",
        header: t("scripts:column.name"),
        primary: true,
        className: "whitespace-normal",
        cell: (s) => <span className="font-medium">{s.name}</span>,
    },
    { id: "scope", header: t("scripts:column.hosts"), phone: "left", className: secondary, cell: (s) => <ScopeText {...s.scope} /> },
    {
        id: "schedule",
        header: t("scripts:column.schedule"),
        phone: "below",
        className: secondary,
        cell: (s) =>
            s.stopped_at_ms ? (
                <>
                    <span className="text-warning">{t("scripts:stopped")}</span>
                    <span className="block text-xs">{t("scripts:stoppedWhy", { who: savedBy(s) })}</span>
                </>
            ) : (
                whenItRuns(s)
            ),
    },
    {
        id: "last_run",
        header: t("scripts:column.lastRun"),
        phone: "below",
        className: secondary,
        cell: ({ last_run: run }) =>
            run ? (
                <Link to={taskHref(slug, run.id)} className="grid gap-0.5 hover:underline">
                    <TaskCounts task={run} />
                    <RelativeTime value={new Date(run.created_at_ms)} className="text-xs" />
                </Link>
            ) : (
                t("scripts:never")
            ),
    },
    {
        id: "changed",
        header: t("scripts:column.changed"),
        phone: "right",
        className: secondary,
        cell: (s) => <Trans k="scripts:changedBy" values={{ who: savedBy(s) }} parts={{ time: <RelativeTime value={new Date(s.updated_at_ms)} /> }} />,
    },
];
