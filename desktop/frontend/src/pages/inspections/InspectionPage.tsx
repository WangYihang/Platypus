import { useMemo } from "react";
import { History, Pencil, Play, Trash2 } from "lucide-react";
import { useNavigate, useParams } from "react-router-dom";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import { ScopeText } from "@/components/HostScope";
import PageShell from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { inspectionHref, inspectionRunHref } from "@/layout/nav";
import { type Inspection, type InspectionRun, listInspectionRuns } from "@/lib/api";
import { RUN_POLL_MS, useInspections } from "@/lib/queries/inspections";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { scheduleText } from "@/lib/schedule";
import { formatSeconds } from "@/lib/time";
import { FIXED_TABLE } from "@/lib/useTableState";
import { counted } from "@/lib/nouns";

import RunSummary from "./RunSummary";
import { NOT_PASSED, checkLabel, startedBy } from "./inspections";
import { useInspectionActions } from "./useInspectionActions";
import { locale, type T, useT } from "@/i18n";

// InspectionPage is one inspection with every run of it, the latest first.
export default function InspectionPage() {
    const t = useT();
    const project = useCurrentProject();
    const { inspectionId = "" } = useParams();
    const { data, error, refetch } = useInspections(project.id);
    const inspection = data?.find((i) => i.id === inspectionId);
    if (inspection) return <Runs inspection={inspection} />;
    return (
        <PageShell back={{ to: inspectionHref(project.slug), label: t("layout:nav.inspections") }} title={t("inspections:column.inspection")}>
            {data ? (
                <StateView state="empty" title={t("inspections:gone.title")} description={t("inspections:gone.why")} />
            ) : (
                <StateView state="loading" what={t("inspections:theInspection")} error={error} onRetry={refetch} />
            )}
        </PageShell>
    );
}

function Runs({ inspection }: { inspection: Inspection }) {
    const t = useT();
    const project = useCurrentProject();
    const navigate = useNavigate();
    const { mayRun, mayChange, run, starting, open, dialogs } = useInspectionActions(project, () =>
        navigate(inspectionHref(project.slug), { replace: true }),
    );
    const columns = useMemo(() => runColumns(t), [t]);
    const running = inspection.last_run?.state === "running";
    const page = usePagedList<InspectionRun>(
        qk.inspectionRuns(project.id, inspection.id),
        (cursor) => listInspectionRuns(project.id, inspection.id, cursor),
        { refetchInterval: running ? RUN_POLL_MS : undefined },
    );
    return (
        <PageShell
            back={{ to: inspectionHref(project.slug), label: t("layout:nav.inspections") }}
            title={inspection.name}
            subtitle={<About inspection={inspection} />}
            actions={
                <>
                    {mayChange && (
                        <>
                            <Button size="sm" variant="outline" onClick={() => open({ do: "edit", inspection })}>
                                <Pencil />
                                {t("common:actions.edit")}
                            </Button>
                            <Button size="sm" variant="outline" onClick={() => open({ do: "delete", inspection })}>
                                <Trash2 />
                                {t("common:actions.delete")}
                            </Button>
                        </>
                    )}
                    {mayRun && (
                        <Button size="sm" disabled={running} loading={!!starting} onClick={() => run(inspection.id)}>
                            <Play />
                            {t("inspections:runNow")}
                        </Button>
                    )}
                </>
            }
        >
            <DataTable<InspectionRun>
                mode="server"
                id="inspection-runs"
                noun="run"
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                rowID={(r) => r.id}
                rowHref={(r) => inspectionRunHref(project.slug, r.id, NOT_PASSED)}
                empty={
                    <StateView
                        state="empty"
                        icon={<History />}
                        title={t("inspections:notRun.title")}
                        description={
                            inspection.next_run_at_ms
                                ? t("inspections:notRun.due", { time: at(inspection.next_run_at_ms) })
                                : t("inspections:notRun.byHand")
                        }
                    />
                }
            />
            {dialogs}
        </PageShell>
    );
}

function About({ inspection: i }: { inspection: Inspection }) {
    const t = useT();
    return (
        <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span>
                <ScopeText {...i.scope} />
            </span>
            <span title={i.checks.map((c) => checkLabel(c.check)).join("\n")}>{counted(t, "check", i.checks.length, i.checks.length)}</span>
            <span>{scheduleText(i.schedule)}</span>
            {!!i.next_run_at_ms && <span>{t("inspections:next", { time: at(i.next_run_at_ms) })}</span>}
        </span>
    );
}

const at = (ms: number) => new Date(ms).toLocaleString(locale());

const secondary = "text-text-secondary";

const runColumns = (t: T): ServerColumn<InspectionRun>[] => [
    {
        id: "started",
        header: t("inspections:column.started"),
        primary: true,
        cell: (r) => <span className="font-medium tabular-nums">{at(r.started_at_ms)}</span>,
    },
    { id: "result", header: t("inspections:column.result"), phone: "below", className: "whitespace-normal", cell: (r) => <RunSummary run={r} /> },
    { id: "hosts", header: t("inspections:column.hosts"), className: `${secondary} tabular-nums`, cell: (r) => r.hosts },
    { id: "by", header: t("inspections:column.startedBy"), phone: "left", className: secondary, cell: startedBy },
    {
        id: "took",
        header: t("inspections:column.took"),
        hidden: true,
        className: `${secondary} tabular-nums`,
        cell: (r) => (r.finished_at_ms ? formatSeconds(Math.max(1, (r.finished_at_ms - r.started_at_ms) / 1000)) : "—"),
    },
];
