import { useMemo } from "react";
import { useMutation } from "@tanstack/react-query";
import { CircleCheck, Download } from "lucide-react";
import { Link, useParams } from "react-router-dom";
import { toast } from "sonner";

import DataTable, { type CompleteColumn, type ServerColumn } from "@/components/DataTable";
import HostLink from "@/components/HostLink";
import { ScopeText } from "@/components/HostScope";
import PageShell from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref, inspectionHref, inspectionRunHref } from "@/layout/nav";
import {
    type InspectionResult,
    type InspectionResultName,
    type InspectionRunDetail,
    exportInspectionResults,
    listInspectionResults,
} from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { RUN_POLL_MS, useInspectionRun } from "@/lib/queries/inspections";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { saveBlob } from "@/lib/saveBlob";
import { severityTone } from "@/lib/severity";
import { FIXED_TABLE, useTableState } from "@/lib/useTableState";
import { plural } from "@/pages/fleet/agentUpgrades";

import RunSummary from "./RunSummary";
import { CHANGES, RESULTS, checkLabel, checkView, startedBy } from "./inspections";

// InspectionRunPage is one run: how many hosts passed each check, what is
// different from the run before, and every result.
export default function InspectionRunPage() {
    const project = useCurrentProject();
    const { runId = "" } = useParams();
    const { data: run, error, refetch } = useInspectionRun(project.id, runId);
    if (!run) {
        return (
            <PageShell back={{ to: inspectionHref(project.slug), label: "Inspections" }} title="Run">
                <StateView state="loading" what="the run" error={error} onRetry={refetch} />
            </PageShell>
        );
    }
    return (
        <PageShell
            back={{ to: inspectionHref(project.slug, run.inspection_id), label: "All runs" }}
            title={run.name}
            status={<RunSummary run={run} />}
            subtitle={<About run={run} />}
        >
            <Notices run={run} slug={project.slug} />
            {run.state !== "running" && <Checks run={run} slug={project.slug} />}
            <Results run={run} />
        </PageShell>
    );
}

function About({ run }: { run: InspectionRunDetail }) {
    return (
        <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span>
                {new Date(run.started_at_ms).toLocaleString()}, started by {startedBy(run)}
            </span>
            <span>
                <ScopeText {...run.scope} />
            </span>
            {run.state !== "running" && <span>{plural(run.hosts, "host")}</span>}
        </span>
    );
}

function Notices({ run, slug }: { run: InspectionRunDetail; slug: string }) {
    const { gone_checks = [], gone_hosts = [], gone_hosts_total = 0 } = run;
    const more = gone_hosts_total - gone_hosts.length;
    return (
        <>
            {run.state === "failed" && (
                <Alert tone="warning" title="This run was given up">
                    Only the hosts below have results. {run.error}
                </Alert>
            )}
            {run.hidden_checks > 0 && (
                <Alert>
                    {plural(run.hidden_checks, "check is", "checks are")} not shown, because your role does not give access to the data behind{" "}
                    {run.hidden_checks === 1 ? "it" : "them"}.
                </Alert>
            )}
            {run.previous_run_id && run.previous_started_at_ms ? (
                <p className="text-sm text-text-secondary">
                    Compared with the{" "}
                    <Link to={inspectionRunHref(slug, run.previous_run_id)} className="underline underline-offset-2 hover:text-text-primary">
                        run of {new Date(run.previous_started_at_ms).toLocaleString()}
                    </Link>
                    .
                    {gone_checks.length > 0 && ` Checks that only that run had: ${gone_checks.map(checkLabel).join(", ")}.`}
                    {gone_hosts_total > 0 && ` Hosts that only that run had: ${gone_hosts.join(", ")}${more > 0 ? ` and ${more} more` : ""}.`}
                </p>
            ) : (
                run.state !== "running" && <p className="text-sm text-text-secondary">There is no earlier run to compare with.</p>
            )}
        </>
    );
}

type RunCheck = InspectionRunDetail["checks"][number];

function Checks({ run, slug }: { run: InspectionRunDetail; slug: string }) {
    const columns = useMemo(() => checkColumns(run.id, slug), [run.id, slug]);
    return (
        <DataTable<RunCheck>
            mode="complete"
            id="inspection-checks"
            noun="check"
            state={FIXED_TABLE}
            columns={columns}
            rows={run.checks}
            rowID={(c) => c.check}
            empty={<StateView state="empty" title="No checks you may see" />}
        />
    );
}

// The numbers lead to their hosts in the table below.
function checkColumns(runID: string, slug: string): CompleteColumn<RunCheck>[] {
    const filtered = (check: string, name: "result" | "change", value: string) =>
        inspectionRunHref(slug, runID, [["check", check], [name, value]]);
    return [
        {
            id: "check",
            header: "Check",
            primary: true,
            cell: (c) => <span className="font-medium">{checkLabel(c.check)}</span>,
        },
        {
            id: "limit",
            header: "Fails on",
            phone: "left",
            className: "text-text-secondary",
            cell: limitText,
        },
        {
            id: "counts",
            header: "Hosts",
            phone: "below",
            className: "whitespace-normal",
            cell: ({ check, counts }) => (
                <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    {(Object.keys(RESULTS) as InspectionResultName[]).map(
                        (r) =>
                            !!counts?.[r] && (
                                <Link key={r} to={filtered(check, "result", r)} className="hover:underline">
                                    <Badge tone={RESULTS[r].tone} dot className="tabular-nums">
                                        {counts[r]} {RESULTS[r].label.toLowerCase()}
                                    </Badge>
                                </Link>
                            ),
                    )}
                </span>
            ),
        },
        {
            id: "changes",
            header: "Since the run before",
            phone: "below",
            className: "text-text-secondary tabular-nums",
            cell: ({ check, counts }) => (
                <span className="flex gap-4">
                    {(["newly_failed", "fixed"] as const).map(
                        (c) =>
                            !!counts?.[c] && (
                                <Link key={c} to={filtered(check, "change", c)} className="hover:underline">
                                    {counts[c]} {CHANGES[c].label.toLowerCase()}
                                </Link>
                            ),
                    )}
                </span>
            ),
        },
    ];
}

function limitText({ severity, ports, percent }: RunCheck): string {
    if (severity) return `${severity} severity${severity === "critical" ? "" : " or worse"}`;
    if (percent) return `${percent}% full`;
    return `ports other than ${ports?.join(", ") || "none"}`;
}

const FILTERS = ["result", "check", "change"] as const;

function Results({ run }: { run: InspectionRunDetail }) {
    const project = useCurrentProject();
    const state = useTableState(FILTERS);
    const { q, filters } = state;
    const columns = useMemo(() => resultColumns(project.slug, run), [project.slug, run]);
    const query = { q: q.trim(), result: filters.result, check: filters.check, change: filters.change };
    const page = usePagedList<InspectionResult>(
        // The state: when the run ends the results are read once more.
        qk.inspectionResults(project.id, run.id, { ...query, state: run.state }),
        (cursor) => listInspectionResults(project.id, run.id, query, cursor),
        { keepPrevious: true, refetchInterval: run.state === "running" ? RUN_POLL_MS : undefined },
    );
    const save = useMutation({
        mutationFn: () => exportInspectionResults(project.id, run.id, query),
        onSuccess: (blob) => saveBlob(blob, `inspection-${project.slug}-${new Date(run.started_at_ms).toISOString().slice(0, 10)}.csv`),
        onError: (e) => toast.error(`Could not export: ${humanizeError(e)}`),
    });
    return (
        <DataTable<InspectionResult>
            mode="server"
            id="inspection-results"
            noun="result"
            state={state}
            columns={columns}
            page={page}
            rowID={(r) => `${r.host_id} ${r.check}`}
            detail={(r) => <ResultDetail result={r} slug={project.slug} />}
            search="Host name"
            toolbar={
                run.state !== "running" && (
                    <Button size="sm" variant="outline" loading={save.isPending} onClick={() => save.mutate()}>
                        <Download />
                        Export CSV
                    </Button>
                )
            }
            empty={
                <StateView
                    state="empty"
                    title={run.state === "running" ? "No results yet" : "No results"}
                    description={run.state === "running" ? "They appear while it looks at the hosts." : "The run found no host in its scope."}
                />
            }
            noMatch={
                run.hosts > 0 &&
                run.state === "finished" &&
                onlyNotPassed(q, filters) && (
                    <StateView
                        state="empty"
                        icon={<CircleCheck />}
                        title="Nothing failed"
                        description="Every check shown here passed on every host it applies to."
                        action={
                            <Button size="sm" variant="outline" onClick={state.clear}>
                                Show all results
                            </Button>
                        }
                    />
                )
            }
        />
    );
}

// onlyNotPassed: the filters are those that the lists of runs link with.
const onlyNotPassed = (q: string, f: Record<(typeof FILTERS)[number], readonly string[]>) =>
    !q.trim() && f.check.length === 0 && f.change.length === 0 && [...f.result].sort().join() === "failed,unknown,warning";

const options = (all: Record<string, { label: string }>) => Object.entries(all).map(([value, { label }]) => ({ value, label }));

function resultColumns(slug: string, run: InspectionRunDetail): ServerColumn<InspectionResult>[] {
    return [
        {
            id: "host",
            header: "Host",
            primary: true,
            cell: (r) => <HostLink project={slug} id={r.host_id} name={r.hostname} view={checkView(r.check)} />,
        },
        {
            id: "check",
            header: "Check",
            phone: "left",
            cell: (r) => checkLabel(r.check),
            filter: { options: run.checks.map(({ check }) => ({ value: check, label: checkLabel(check) })) },
        },
        {
            id: "result",
            header: "Result",
            phone: "beside",
            cell: (r) => <Badge tone={RESULTS[r.result].tone}>{RESULTS[r.result].label}</Badge>,
            filter: { options: options(RESULTS) },
        },
        {
            id: "found",
            header: "Found",
            phone: "below",
            className: "w-full whitespace-normal wrap-anywhere text-text-secondary",
            cell: found,
        },
        {
            id: "change",
            header: "Change",
            phone: "right",
            cell: (r) =>
                r.change && (
                    <Badge tone={CHANGES[r.change].tone} dot>
                        {CHANGES[r.change].label}
                    </Badge>
                ),
            filter: { options: options(CHANGES) },
        },
        {
            id: "collected",
            header: "Data from",
            hidden: true,
            className: "text-text-secondary",
            cell: (r) => <RelativeTime value={r.collected_at_ms ? new Date(r.collected_at_ms) : null} />,
        },
    ];
}

// found is the worst finding, how many more there are, or why nothing is
// known.
function found({ findings, findings_total, reason }: InspectionResult) {
    if (findings.length === 0) return reason;
    return `${findings[0].title}${findings_total > 1 ? ` and ${findings_total - 1} more` : ""}`;
}

function ResultDetail({ result: r, slug }: { result: InspectionResult; slug: string }) {
    const more = r.findings_total - r.findings.length;
    return (
        <div className="grid max-w-prose gap-2 text-sm">
            {r.reason && <p>{r.reason}</p>}
            {r.findings.length > 0 && (
                <ul className="grid gap-1.5">
                    {r.findings.map((f, i) => (
                        <li key={`${f.id} ${i}`} className="flex items-start gap-2">
                            {f.severity && <Badge tone={severityTone(f.severity)}>{f.severity}</Badge>}
                            <span className="min-w-0 break-words">{f.title}</span>
                        </li>
                    ))}
                </ul>
            )}
            {more > 0 && <p className="text-text-secondary">And {more} more, which this run did not keep.</p>}
            <p className="flex flex-wrap gap-x-4 text-xs text-text-muted">
                <span>{r.collected_at_ms ? `Data from ${new Date(r.collected_at_ms).toLocaleString()}` : "Never collected"}</span>
                {r.previous && <span>Before: {RESULTS[r.previous].label.toLowerCase()}</span>}
                <Link to={hostHref(slug, r.host_id, checkView(r.check))} className="underline underline-offset-2 hover:text-text-primary">
                    See the host as it is now
                </Link>
            </p>
        </div>
    );
}
