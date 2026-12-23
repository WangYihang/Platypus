import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { HeartPulse } from "lucide-react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import DataList from "@/components/DataList";
import DataTable, { type FilterLook, type FilterValues, type ServerColumn } from "@/components/DataTable";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import HostLink from "@/components/HostLink";
import Mono from "@/components/Mono";
import OptionSelect from "@/components/OptionSelect";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { type T, useT, word } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import {
    type Problem,
    type ProblemCoverage,
    type ProblemsPage as Page,
    expectProblem,
    listProblems,
    unexpectProblem,
} from "@/lib/api";
import { inventoryLabel } from "@/lib/inventoryKinds";
import { useHostFilter, useHostFilters } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { sortOf, useTableState } from "@/lib/useTableState";
import { useIsPhone } from "@/lib/useMediaQuery";
import { SEVERITIES } from "@/pages/alerts/kinds";

import { PROBLEM_VIEWS, problemDetail, problemTitle } from "./problemText";

const FILTERS = ["severity", "kind", "host_id", "tag", "expected"] as const;
// The server's order: the worst first, and of those the newest.
const WORST = { id: "severity", desc: false };
const SORTED = [
    { id: "severity", sort: true },
    { id: "since", sort: true },
];

const at = (unix: number) => <RelativeTime value={new Date(unix * 1000)} />;

// ProblemsPage is what is broken on the hosts of the project, one row for
// each thing (#583, #584, #585). What is unsafe is on the Security page.
export default function ProblemsPage() {
    const t = useT();
    const phone = useIsPhone();
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const [marking, setMarking] = useState<Problem | null>(null);
    const state = useTableState(FILTERS, WORST);
    const { filters } = state;
    const sort = sortOf(state, SORTED, WORST);
    const expected = filters.expected.includes("true");
    const query = {
        kind: filters.kind, severity: filters.severity, host_id: filters.host_id[0], tag: filters.tag[0],
        q: state.q.trim(), expected, sort: sort.id, desc: sort.desc,
    };
    const page = usePagedList<Problem, Page>(
        qk.problems(project.id, query),
        (cursor) => listProblems(project.id, query, cursor),
        { keepPrevious: true },
    );
    const { first } = page;
    const host = useHostFilter(project.id, filters.host_id);
    const canMark = !!first?.can_mark;
    const columns = useMemo(
        () => problemColumns(t, project.slug, first, host, canMark ? setMarking : undefined),
        [t, project.slug, first, host, canMark],
    );
    const known = first?.expected ?? 0;
    return (
        <PageBody>
            <DataTable<Problem>
                key={project.id}
                mode="server"
                id="problems"
                // i18n-ignore: the shared table makes its sentences from it
                noun="problem"
                state={state}
                columns={columns}
                page={page}
                total={first && SEVERITIES.reduce((n, s) => n + first.counts[s], expected ? known : 0)}
                rowID={(p) => [p.host_id, p.kind, p.item, p.problem].join("\n")}
                search={t("problems:search")}
                detail={(p) => <Details problem={p} mark={canMark && phone ? setMarking : undefined} />}
                toolbar={
                    <>
                        <TagFilter projectID={project.id} value={filters.tag[0] ?? ""} onChange={(tag) => state.setFilter("tag", tag ? [tag] : [])} />
                        {(known > 0 || expected) && (
                            <CheckboxLabel checked={expected} onChange={(on) => state.setFilter("expected", on ? ["true"] : [])}>
                                {t("problems:showExpected", { n: known })}
                            </CheckboxLabel>
                        )}
                    </>
                }
                notice={first && <Coverage coverage={first.coverage} />}
                empty={<Nothing page={first} showExpected={() => state.setFilter("expected", ["true"])} />}
            />
            {marking && (
                <ExpectDialog
                    problem={marking}
                    projectID={project.id}
                    close={() => setMarking(null)}
                    done={() => {
                        setMarking(null);
                        void queryClient.invalidateQueries({ queryKey: qk.problems(project.id) });
                    }}
                />
            )}
        </PageBody>
    );
}

function TagFilter({ projectID, value, onChange }: { projectID: string; value: string; onChange: (tag: string) => void }) {
    const t = useT();
    const { data } = useHostFilters(projectID);
    const tags = data?.tag.map((t) => t.value) ?? [];
    if (tags.length === 0 && !value) return null;
    if (value && !tags.includes(value)) tags.push(value);
    return (
        <OptionSelect
            size="sm"
            aria-label={t("problems:tagLabel")}
            value={value}
            onChange={onChange}
            options={[{ value: "", label: t("problems:allTags") }, ...tags]}
        />
    );
}

/** Of which hosts nothing, or nothing new, is known. */
function Coverage({ coverage }: { coverage: readonly ProblemCoverage[] }) {
    const t = useT();
    const gaps = coverage.flatMap(({ kind, never, failed }) => {
        const label = inventoryLabel(kind);
        return [
            never > 0 && t("problems:coverage.never", { kind: label, count: never }),
            failed > 0 && t("problems:coverage.failed", { kind: label, count: failed }),
        ].filter((s) => s !== false);
    });
    if (gaps.length === 0) return null;
    return (
        <div className="text-sm text-text-secondary" data-testid="problems-coverage">
            {gaps.map((g) => (
                <p key={g}>{g}</p>
            ))}
        </div>
    );
}

function Nothing({ page, showExpected }: { page?: Page; showExpected: () => void }) {
    const t = useT();
    const checked = Math.max(0, ...(page?.coverage ?? []).map((c) => c.checked));
    if (checked === 0) {
        return (
            <StateView
                state="empty"
                icon={<HeartPulse />}
                title={t("problems:empty.unchecked")}
                description={t("problems:empty.uncheckedWhy")}
            />
        );
    }
    return (
        <StateView
            state="empty"
            icon={<HeartPulse />}
            title={t("problems:empty.none")}
            description={t("problems:empty.checked", { count: checked })}
            action={
                page?.expected ? (
                    <Button size="sm" variant="outline" onClick={showExpected}>
                        {t("problems:showExpected", { n: page.expected })}
                    </Button>
                ) : undefined
            }
        />
    );
}

const problemColumns = (
    t: T,
    slug: string,
    page: Page | undefined,
    host: FilterLook & FilterValues,
    mark?: (p: Problem) => void,
): ServerColumn<Problem>[] => [
    {
        id: "severity",
        header: t("problems:column.severity"),
        sort: true,
        phone: "beside",
        cell: (p) => <Badge tone={severityTone(p.severity)}>{word("security:severity", p.severity)}</Badge>,
        filter: { options: SEVERITIES.map((s) => ({ value: s, label: word("security:severity", s), count: page?.counts[s] ?? 0 })) },
    },
    {
        id: "problem",
        header: t("problems:column.problem"),
        primary: true,
        className: "whitespace-normal",
        cell: (p) => (
            <>
                <span className="font-medium">{problemTitle(p)}</span>
                <div className="text-xs text-text-secondary wrap-anywhere">{problemDetail(p)}</div>
                {p.expected && (
                    <div className="mt-1 text-xs text-text-secondary wrap-anywhere">
                        <Badge>{t("problems:mark.expected")}</Badge> {p.expected.note}
                    </div>
                )}
            </>
        ),
    },
    {
        id: "host_id",
        header: t("problems:column.host"),
        phone: "left",
        cell: (p) => <HostLink project={slug} id={p.host_id} name={p.hostname} view={PROBLEM_VIEWS[p.kind]} />,
        filter: host,
    },
    {
        id: "kind",
        header: t("problems:column.area"),
        className: "text-text-secondary",
        cell: (p) => inventoryLabel(p.kind),
        filter: { options: (page?.all_kinds ?? []).map((k) => ({ value: k, label: inventoryLabel(k), count: page?.kinds[k] ?? 0 })) },
    },
    { id: "since", header: t("problems:column.since"), sort: true, phone: "right", className: "text-text-secondary", cell: (p) => at(p.first_seen_unix) },
    ...(mark
        ? [
              {
                  id: "actions",
                  header: t("problems:column.actions"),
                  actions: true,
                  // On a phone it is in the opened row.
                  cell: (p: Problem) => <MarkButton problem={p} mark={mark} />,
              },
          ]
        : []),
];

/** Text with its commands, which are between backticks, as code. */
function Commands({ text }: { text: string }) {
    return text.split("`").map((part, i) => (i % 2 ? <Mono key={i}>{part}</Mono> : part));
}

function MarkButton({ problem, mark }: { problem: Problem; mark: (p: Problem) => void }) {
    const t = useT();
    return (
        <Button size="sm" variant="outline" onClick={() => mark(problem)}>
            {t(problem.expected ? "problems:mark.undo" : "problems:mark.do")}
        </Button>
    );
}

function Details({ problem: p, mark }: { problem: Problem; mark?: (p: Problem) => void }) {
    const t = useT();
    const meaning = word("problems:meaning", p.problem, p.explanation ?? "");
    const remedy = word("problems:remedy", p.problem, p.remediation ?? "");
    const who = p.expected?.marked_by || t("problems:detail.someone");
    return (
        <div className="grid justify-items-start gap-3">
            <DataList
                className="w-full"
                items={[
                    ...(meaning ? [{ label: t("problems:detail.meaning"), value: meaning }] : []),
                    ...(remedy ? [{ label: t("problems:detail.remedy"), value: <Commands text={remedy} /> }] : []),
                    { label: t("problems:detail.firstSeen"), value: at(p.first_seen_unix) },
                    { label: t("problems:detail.lastChecked"), value: at(p.checked_at_unix) },
                    ...(p.expected
                        ? [
                              {
                                  label: t("problems:detail.expected"),
                                  value: (
                                      <>
                                          {t(p.expected.everywhere ? "problems:detail.onAll" : "problems:detail.onHost", { who })}{" "}
                                          {at(p.expected.marked_at_unix)}
                                      </>
                                  ),
                              },
                          ]
                        : []),
                ]}
            />
            {mark && <MarkButton problem={p} mark={mark} />}
        </div>
    );
}

function ExpectDialog({ problem, projectID, close, done }: { problem: Problem; projectID: string; close: () => void; done: () => void }) {
    const { host_id, kind, item, problem: id, expected } = problem;
    const t = useT();
    const [note, setNote] = useState("");
    const [everywhere, setEverywhere] = useState(false);
    const key = { kind, item, problem: id };
    const what = problem.name ? t("problems:mark.what", { title: problemTitle(problem), name: problem.name }) : problemTitle(problem);
    const save = async () => {
        if (expected) await unexpectProblem(projectID, expected.everywhere ? key : { ...key, host_id });
        else await expectProblem(projectID, everywhere ? key : { ...key, host_id }, note.trim());
        toast.success(t(expected ? "problems:mark.undone" : "problems:mark.done"));
        done();
    };
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && close()}
            title={t(expected ? "problems:mark.undoTitle" : "problems:mark.do")}
            description={t(
                !expected ? "problems:mark.description" : expected.everywhere ? "problems:mark.undoAll" : "problems:mark.undoHost",
                { what },
            )}
            submitLabel={t(expected ? "problems:mark.undoSubmit" : "problems:mark.do")}
            onSubmit={save}
        >
            {!expected && (
                <>
                    <Field label={t("problems:mark.why")} hint={t("problems:mark.whyHint")}>
                        <Input placeholder={t("problems:mark.whyExample")} value={note} maxLength={500} onChange={(e) => setNote(e.target.value)} autoFocus />
                    </Field>
                    <CheckboxLabel checked={everywhere} onChange={setEverywhere}>
                        {t("problems:mark.everywhere")}
                    </CheckboxLabel>
                </>
            )}
        </FormDialog>
    );
}
