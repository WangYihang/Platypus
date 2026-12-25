import { useMemo } from "react";
import { ClipboardCheck, Pencil, Play, Plus, Trash2 } from "lucide-react";
import { Link } from "react-router-dom";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { ScopeText } from "@/components/HostScope";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { inspectionHref, inspectionRunHref } from "@/layout/nav";
import type { Inspection } from "@/lib/api";
import { useInspections } from "@/lib/queries/inspections";
import { scheduleText } from "@/lib/schedule";
import { FIXED_TABLE } from "@/lib/useTableState";

import RunSummary from "./RunSummary";
import { NOT_PASSED } from "./inspections";
import { useInspectionActions } from "./useInspectionActions";
import { type T, useT } from "@/i18n";

// InspectionsPage is the inspections of the project with how the last run
// of each ended.
export default function InspectionsPage() {
    const t = useT();
    const project = useCurrentProject();
    const { data, error, refetch } = useInspections(project.id);
    const { access, mayRun, mayChange, run, starting, open, dialogs } = useInspectionActions(project);
    const columns = useMemo(
        () => inspectionColumns(t, project.slug, { run: mayRun ? run : undefined, starting, open: mayChange ? open : undefined }),
        [t, project.slug, mayRun, mayChange, run, starting, open],
    );
    const add = mayChange && (
        <Button size="sm" onClick={() => open({ do: "edit", inspection: null })}>
            <Plus />
            {t("inspections:add")}
        </Button>
    );
    return (
        <PageBody>
            <DataTable<Inspection>
                mode="complete"
                id="inspections"
                noun="inspection"
                state={FIXED_TABLE}
                columns={columns}
                rows={data}
                error={error}
                refetch={refetch}
                rowID={(i) => i.id}
                rowHref={(i) => inspectionHref(project.slug, i.id)}
                toolbar={add}
                empty={
                    <StateView
                        state="empty"
                        icon={<ClipboardCheck />}
                        title={t("inspections:none")}
                        description={t("inspections:noneWhy")}
                        action={add || (access.known && <p className="text-xs text-text-muted">{access.need("alerts:manage")}{t("common:fullStop")}</p>)}
                    />
                }
            />
            {dialogs}
        </PageBody>
    );
}

const secondary = "text-text-secondary";

interface Actions {
    run?: (id: string) => void;
    starting?: string;
    open?: ReturnType<typeof useInspectionActions>["open"];
}

function inspectionColumns(t: T, slug: string, { run, starting, open }: Actions): CompleteColumn<Inspection>[] {
    const columns: CompleteColumn<Inspection>[] = [
        {
            id: "name",
            header: t("inspections:column.inspection"),
            primary: true,
            className: "whitespace-normal",
            cell: (i) => <span className="font-medium">{i.name}</span>,
        },
        { id: "scope", header: t("inspections:column.hosts"), phone: "left", className: secondary, cell: (i) => <ScopeText {...i.scope} /> },
        { id: "checks", header: t("inspections:column.checks"), className: `${secondary} tabular-nums`, cell: (i) => i.checks.length },
        {
            id: "schedule",
            header: t("inspections:column.runs"),
            phone: "below",
            className: secondary,
            cell: (i) => scheduleText(i.schedule),
        },
        {
            id: "last_run",
            header: t("inspections:column.lastRun"),
            phone: "right",
            className: secondary,
            cell: (i) =>
                i.last_run ? (
                    <Link to={inspectionRunHref(slug, i.last_run.id, NOT_PASSED)} className="hover:underline">
                        <RelativeTime value={new Date(i.last_run.started_at_ms)} />
                    </Link>
                ) : (
                    t("inspections:never")
                ),
        },
        {
            id: "result",
            header: t("inspections:column.result"),
            phone: "below",
            className: "whitespace-normal",
            cell: (i) => i.last_run && <RunSummary run={i.last_run} />,
        },
    ];
    if (!run && !open) return columns;
    return [
        ...columns,
        {
            id: "actions",
            header: t("inspections:column.actions"),
            actions: true,
            phone: "below",
            cell: (i) => (
                <span className="flex justify-end gap-1">
                    {run && (
                        <Button
                            size="sm"
                            variant="outline"
                            aria-label={t("inspections:runNamed", { name: i.name })}
                            disabled={i.last_run?.state === "running"}
                            loading={starting === i.id}
                            onClick={() => run(i.id)}
                        >
                            <Play />
                            {t("inspections:runNow")}
                        </Button>
                    )}
                    {open && (
                        <>
                            <Button size="sm" variant="ghost" aria-label={t("inspections:editNamed", { name: i.name })} onClick={() => open({ do: "edit", inspection: i })}>
                                <Pencil />
                            </Button>
                            <Button size="sm" variant="ghost" aria-label={t("inspections:delete.named", { name: i.name })} onClick={() => open({ do: "delete", inspection: i })}>
                                <Trash2 />
                            </Button>
                        </>
                    )}
                </span>
            ),
        },
    ];
}
