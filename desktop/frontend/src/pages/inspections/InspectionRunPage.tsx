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
    type InspectionFinding,
    type InspectionResult,
    type InspectionResultName,
    type InspectionRunDetail,
    exportInspectionResults,
    listInspectionResults,
} from "@/lib/api";
import { findingText } from "@/lib/findingText";
import { humanizeError } from "@/lib/humanizeError";
import { counted } from "@/lib/nouns";
import { RUN_POLL_MS, useInspectionRun } from "@/lib/queries/inspections";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { saveBlob } from "@/lib/saveBlob";
import { sentences } from "@/lib/sentence";
import { severityLabel, severityTone } from "@/lib/severity";
import { FIXED_TABLE, useTableState } from "@/lib/useTableState";

import RunSummary from "./RunSummary";
import { CHANGES, RESULTS, changeOptions, checkLabel, checkView, resultOptions, startedBy } from "./inspections";
import { locale, type T, t, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

// InspectionRunPage is one run: how many hosts passed each check, what is
// different from the run before, and every result.
export default function InspectionRunPage() {
    const t = useT();
    const project = useCurrentProject();
    const { runId = "" } = useParams();
    const { data: run, error, refetch } = useInspectionRun(project.id, runId);
    if (!run) {
        return (
            <PageShell back={{ to: inspectionHref(project.slug), label: t("layout:nav.inspections") }} title={t("inspections:run.title")}>
                <StateView state="loading" what={t("inspections:theRun")} error={error} onRetry={refetch} />
            </PageShell>
        );
    }
    return (
        <PageShell
            back={{ to: inspectionHref(project.slug, run.inspection_id), label: t("inspections:allRuns") }}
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
    const t = useT();
    return (
        <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span>
                {t("inspections:run.startedBy", { time: new Date(run.started_at_ms).toLocaleString(locale()), who: startedBy(run) })}
            </span>
            <span>
                <ScopeText {...run.scope} />
            </span>
            {run.state !== "running" && <span>{counted(t, "host", run.hosts, run.hosts)}</span>}
        </span>
    );
}

function Notices({ run, slug }: { run: InspectionRunDetail; slug: string }) {
    const t = useT();
    const { gone_checks = [], gone_hosts = [], gone_hosts_total = 0 } = run;
    const more = gone_hosts_total - gone_hosts.length;
    return (
        <>
            {run.state === "failed" && (
                <Alert tone="warning" title={t("inspections:run.isGivenUp")}>
                    {t("inspections:run.onlyBelow")} {run.error}
                </Alert>
            )}
            {run.hidden_checks > 0 && (
                <Alert>
                    {t("inspections:run.hidden", { count: run.hidden_checks })}
                </Alert>
            )}
            {run.previous_run_id && run.previous_started_at_ms ? (
                <p className="text-sm text-text-secondary">
                    <Trans
                        k="inspections:compared.with"
                        values={{ time: new Date(run.previous_started_at_ms).toLocaleString(locale()) }}
                        parts={{
                            run: (
                                <Link
                                    to={inspectionRunHref(slug, run.previous_run_id)}
                                    className="underline underline-offset-2 hover:text-text-primary"
                                />
                            ),
                        }}
                    />
                    {gone_checks.length > 0 &&
                        t("common:space") + t("inspections:compared.goneChecks", { checks: gone_checks.map(checkLabel).join(t("common:listComma")) })}
                    {gone_hosts_total > 0 &&
                        t("common:space") +
                            t(more > 0 ? "inspections:compared.goneHostsMore" : "inspections:compared.goneHosts", {
                                hosts: gone_hosts.join(t("common:listComma")),
                                n: more,
                            })}
                </p>
            ) : (
                run.state !== "running" && <p className="text-sm text-text-secondary">{t("inspections:compared.none")}</p>
            )}
        </>
    );
}

type RunCheck = InspectionRunDetail["checks"][number];

function Checks({ run, slug }: { run: InspectionRunDetail; slug: string }) {
    const t = useT();
    const columns = useMemo(() => checkColumns(t, run.id, slug), [t, run.id, slug]);
    return (
        <DataTable<RunCheck>
            mode="complete"
            id="inspection-checks"
            noun="check"
            state={FIXED_TABLE}
            columns={columns}
            rows={run.checks}
            rowID={(c) => c.check}
            empty={<StateView state="empty" title={t("inspections:run.noChecks")} />}
        />
    );
}

// The numbers lead to their hosts in the table below.
function checkColumns(t: T, runID: string, slug: string): CompleteColumn<RunCheck>[] {
    const filtered = (check: string, name: "result" | "change", value: string) =>
        inspectionRunHref(slug, runID, [["check", check], [name, value]]);
    return [
        {
            id: "check",
            header: t("inspections:column.check"),
            primary: true,
            cell: (c) => <span className="font-medium">{checkLabel(c.check)}</span>,
        },
        {
            id: "limit",
            header: t("inspections:column.failsOn"),
            phone: "left",
            className: "text-text-secondary",
            cell: limitText,
        },
        {
            id: "counts",
            header: t("inspections:column.hosts"),
            phone: "below",
            className: "whitespace-normal",
            cell: ({ check, counts }) => (
                <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    {(Object.keys(RESULTS) as InspectionResultName[]).map(
                        (r) =>
                            !!counts?.[r] && (
                                <Link key={r} to={filtered(check, "result", r)} className="hover:underline">
                                    <Badge tone={RESULTS[r]} dot className="tabular-nums">
                                        {t("inspections:hostsWith", { n: counts[r], what: t(`inspections:result.${r}`).toLowerCase() })}
                                    </Badge>
                                </Link>
                            ),
                    )}
                </span>
            ),
        },
        {
            id: "changes",
            header: t("inspections:column.since"),
            phone: "below",
            className: "text-text-secondary tabular-nums",
            cell: ({ check, counts }) => (
                <span className="flex gap-4">
                    {(["newly_failed", "fixed"] as const).map(
                        (c) =>
                            !!counts?.[c] && (
                                <Link key={c} to={filtered(check, "change", c)} className="hover:underline">
                                    {t("inspections:hostsWith", { n: counts[c], what: t(`inspections:change.${c}`).toLowerCase() })}
                                </Link>
                            ),
                    )}
                </span>
            ),
        },
    ];
}

function limitText({ severity, ports, percent }: RunCheck): string {
    if (severity) {
        return t(severity === "critical" ? "inspections:limit.severity" : "inspections:limit.orWorse", { severity: severityLabel(severity) });
    }
    if (percent) return t("inspections:limit.full", { percent });
    return ports?.length ? t("inspections:limit.otherPorts", { ports: ports.join(", ") }) : t("inspections:limit.anyPort");
}

const FILTERS = ["result", "check", "change"] as const;

function Results({ run }: { run: InspectionRunDetail }) {
    const t = useT();
    const project = useCurrentProject();
    const state = useTableState(FILTERS);
    const { q, filters } = state;
    const columns = useMemo(() => resultColumns(t, project.slug, run), [t, project.slug, run]);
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
        onError: (e) => toast.error(t("inspections:exportFailed", { error: humanizeError(e) })),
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
            search={t("inspections:results.search")}
            toolbar={
                run.state !== "running" && (
                    <Button size="sm" variant="outline" loading={save.isPending} onClick={() => save.mutate()}>
                        <Download />
                        {t("inspections:export")}
                    </Button>
                )
            }
            empty={
                <StateView
                    state="empty"
                    title={t(run.state === "running" ? "inspections:results.noneYet" : "inspections:results.none")}
                    description={t(run.state === "running" ? "inspections:results.noneYetWhy" : "inspections:results.noneWhy")}
                />
            }
            noMatch={
                run.hosts > 0 &&
                run.state === "finished" &&
                onlyNotPassed(q, filters) && (
                    <StateView
                        state="empty"
                        icon={<CircleCheck />}
                        title={t("inspections:results.nothingFailed")}
                        description={t("inspections:results.nothingFailedWhy")}
                        action={
                            <Button size="sm" variant="outline" onClick={state.clear}>
                                {t("inspections:results.showAll")}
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


function resultColumns(t: T, slug: string, run: InspectionRunDetail): ServerColumn<InspectionResult>[] {
    return [
        {
            id: "host",
            header: t("inspections:column.host"),
            primary: true,
            cell: (r) => <HostLink project={slug} id={r.host_id} name={r.hostname} view={checkView(r.check)} />,
        },
        {
            id: "check",
            header: t("inspections:column.check"),
            phone: "left",
            cell: (r) => checkLabel(r.check),
            filter: { options: run.checks.map(({ check }) => ({ value: check, label: checkLabel(check) })) },
        },
        {
            id: "result",
            header: t("inspections:column.result"),
            phone: "beside",
            cell: (r) => <Badge tone={RESULTS[r.result]}>{t(`inspections:result.${r.result}`)}</Badge>,
            filter: { options: resultOptions() },
        },
        {
            id: "found",
            header: t("inspections:column.found"),
            phone: "below",
            className: "w-full whitespace-normal wrap-anywhere text-text-secondary",
            cell: found,
        },
        {
            id: "change",
            header: t("inspections:column.change"),
            phone: "right",
            cell: (r) =>
                r.change && (
                    <Badge tone={CHANGES[r.change]} dot>
                        {t(`inspections:change.${r.change}`)}
                    </Badge>
                ),
            filter: { options: changeOptions() },
        },
        {
            id: "collected",
            header: t("inspections:column.dataFrom"),
            hidden: true,
            className: "text-text-secondary",
            cell: (r) => <RelativeTime value={r.collected_at_ms ? new Date(r.collected_at_ms) : null} />,
        },
    ];
}

const titleOf = (f: InspectionFinding) => (f.title_text ? sentences(f.title, f.title_text) : findingText(f.id, f).title);

// found is the worst finding, how many more there are, or why nothing is
// known.
function found({ findings, findings_total, reason, reason_text }: InspectionResult) {
    const [worst] = findings;
    if (!worst) return reason && sentences(reason, reason_text);
    const title = titleOf(worst);
    return findings_total > 1 ? t("inspections:foundMore", { title, n: findings_total - 1 }) : title;
}

function ResultDetail({ result: r, slug }: { result: InspectionResult; slug: string }) {
    const t = useT();
    const more = r.findings_total - r.findings.length;
    return (
        <div className="grid max-w-prose gap-2 text-sm">
            {r.reason && <p>{sentences(r.reason, r.reason_text)}</p>}
            {r.findings.length > 0 && (
                <ul className="grid gap-1.5">
                    {r.findings.map((f, i) => (
                        <li key={`${f.id} ${i}`} className="flex items-start gap-2">
                            {f.severity && <Badge tone={severityTone(f.severity)}>{severityLabel(f.severity)}</Badge>}
                            <span className="min-w-0 break-words">{titleOf(f)}</span>
                        </li>
                    ))}
                </ul>
            )}
            {more > 0 && <p className="text-text-secondary">{t("inspections:detail.notKept", { n: more })}</p>}
            <p className="flex flex-wrap gap-x-4 text-xs text-text-muted">
                <span>{r.collected_at_ms ? t("inspections:detail.dataFrom", { time: new Date(r.collected_at_ms).toLocaleString(locale()) }) : t("inspections:detail.neverCollected")}</span>
                {r.previous && <span>{t("inspections:detail.before", { result: t(`inspections:result.${r.previous}`).toLowerCase() })}</span>}
                <Link to={hostHref(slug, r.host_id, checkView(r.check))} className="underline underline-offset-2 hover:text-text-primary">
                    {t("inspections:detail.seeHost")}
                </Link>
            </p>
        </div>
    );
}
