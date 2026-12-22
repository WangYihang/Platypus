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
import { formatSeconds } from "@/lib/time";
import { FIXED_TABLE } from "@/lib/useTableState";
import { plural } from "@/pages/fleet/agentUpgrades";

import RunSummary from "./RunSummary";
import { NOT_PASSED, checkLabel, scheduleText, startedBy } from "./inspections";
import { useInspectionActions } from "./useInspectionActions";

// InspectionPage is one inspection with every run of it, the latest first.
export default function InspectionPage() {
    const project = useCurrentProject();
    const { inspectionId = "" } = useParams();
    const { data, error, refetch } = useInspections(project.id);
    const inspection = data?.find((i) => i.id === inspectionId);
    if (inspection) return <Runs inspection={inspection} />;
    return (
        <PageShell back={{ to: inspectionHref(project.slug), label: "Inspections" }} title="Inspection">
            {data ? (
                <StateView state="empty" title="No such inspection" description="It may have been deleted, with its runs." />
            ) : (
                <StateView state="loading" what="the inspection" error={error} onRetry={refetch} />
            )}
        </PageShell>
    );
}

function Runs({ inspection }: { inspection: Inspection }) {
    const project = useCurrentProject();
    const navigate = useNavigate();
    const { mayRun, mayChange, run, starting, open, dialogs } = useInspectionActions(project, () =>
        navigate(inspectionHref(project.slug), { replace: true }),
    );
    const running = inspection.last_run?.state === "running";
    const page = usePagedList<InspectionRun>(
        qk.inspectionRuns(project.id, inspection.id),
        (cursor) => listInspectionRuns(project.id, inspection.id, cursor),
        { refetchInterval: running ? RUN_POLL_MS : undefined },
    );
    const columns = useMemo(runColumns, []);
    return (
        <PageShell
            back={{ to: inspectionHref(project.slug), label: "Inspections" }}
            title={inspection.name}
            subtitle={<About inspection={inspection} />}
            actions={
                <>
                    {mayChange && (
                        <>
                            <Button size="sm" variant="outline" onClick={() => open({ do: "edit", inspection })}>
                                <Pencil />
                                Edit
                            </Button>
                            <Button size="sm" variant="outline" onClick={() => open({ do: "delete", inspection })}>
                                <Trash2 />
                                Delete
                            </Button>
                        </>
                    )}
                    {mayRun && (
                        <Button size="sm" disabled={running} loading={!!starting} onClick={() => run(inspection.id)}>
                            <Play />
                            Run now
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
                        title="It has not run yet"
                        description={
                            inspection.next_run_at_ms
                                ? `The first run is due ${new Date(inspection.next_run_at_ms).toLocaleString()}.`
                                : "It runs only when someone starts it."
                        }
                    />
                }
            />
            {dialogs}
        </PageShell>
    );
}

function About({ inspection: i }: { inspection: Inspection }) {
    return (
        <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span>
                <ScopeText {...i.scope} />
            </span>
            <span title={i.checks.map((c) => checkLabel(c.check)).join("\n")}>{plural(i.checks.length, "check")}</span>
            <span>{scheduleText(i.schedule)}</span>
            {!!i.next_run_at_ms && <span>Next: {new Date(i.next_run_at_ms).toLocaleString()}</span>}
        </span>
    );
}

const secondary = "text-text-secondary";

function runColumns(): ServerColumn<InspectionRun>[] {
    return [
        {
            id: "started",
            header: "Started",
            primary: true,
            cell: (r) => <span className="font-medium tabular-nums">{new Date(r.started_at_ms).toLocaleString()}</span>,
        },
        { id: "result", header: "Result", phone: "below", className: "whitespace-normal", cell: (r) => <RunSummary run={r} /> },
        { id: "hosts", header: "Hosts", className: `${secondary} tabular-nums`, cell: (r) => r.hosts },
        { id: "by", header: "Started by", phone: "left", className: secondary, cell: startedBy },
        {
            id: "took",
            header: "Took",
            hidden: true,
            className: `${secondary} tabular-nums`,
            cell: (r) => (r.finished_at_ms ? formatSeconds(Math.max(1, (r.finished_at_ms - r.started_at_ms) / 1000)) : "—"),
        },
    ];
}
