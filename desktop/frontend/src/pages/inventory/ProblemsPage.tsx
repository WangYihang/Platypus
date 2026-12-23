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
import { useCurrentProject } from "@/layout/ProjectShell";
import {
    type Problem,
    type ProblemCoverage,
    type ProblemsPage as Page,
    expectProblem,
    listProblems,
    unexpectProblem,
} from "@/lib/api";
import { type InventoryKind, inventoryLabel } from "@/lib/inventoryKinds";
import { useHostFilter, useHostFilters } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { sortOf, useTableState } from "@/lib/useTableState";
import { SEVERITIES } from "@/pages/alerts/kinds";
import { plural } from "@/pages/fleet/agentUpgrades";

const FILTERS = ["severity", "kind", "host_id", "tag", "expected"] as const;
// The server's order: the worst first, and of those the newest.
const WORST = { id: "severity", desc: false };
const SORTED = [
    { id: "severity", sort: true },
    { id: "since", sort: true },
];

/** The views of the host that show a problem's thing. */
const VIEWS: Partial<Record<InventoryKind, string>> = { hardware: "hardware" };

const at = (unix: number) => <RelativeTime value={new Date(unix * 1000)} />;

// ProblemsPage is what is broken on the hosts of the project, one row for
// each thing (#583, #584, #585). What is unsafe is on the Security page.
export default function ProblemsPage() {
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
        () => problemColumns(project.slug, first, host, canMark ? setMarking : undefined),
        [project.slug, first, host, canMark],
    );
    const known = first?.expected ?? 0;
    return (
        <PageBody>
            <DataTable<Problem>
                key={project.id}
                mode="server"
                id="problems"
                noun="problem"
                state={state}
                columns={columns}
                page={page}
                total={first && SEVERITIES.reduce((n, s) => n + first.counts[s], expected ? known : 0)}
                rowID={(p) => [p.host_id, p.kind, p.item, p.problem].join("\n")}
                search="Search problem or host"
                detail={(p) => <Details problem={p} />}
                toolbar={
                    <>
                        <TagFilter projectID={project.id} value={filters.tag[0] ?? ""} onChange={(tag) => state.setFilter("tag", tag ? [tag] : [])} />
                        {(known > 0 || expected) && (
                            <CheckboxLabel checked={expected} onChange={(on) => state.setFilter("expected", on ? ["true"] : [])}>
                                Show {known} expected
                            </CheckboxLabel>
                        )}
                    </>
                }
                notice={first && <Coverage coverage={first.coverage} />}
                empty={<Nothing page={first} />}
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
    const { data } = useHostFilters(projectID);
    const tags = data?.tag.map((t) => t.value) ?? [];
    if (tags.length === 0 && !value) return null;
    if (value && !tags.includes(value)) tags.push(value);
    return (
        <OptionSelect
            size="sm"
            aria-label="Tag of the host"
            value={value}
            onChange={onChange}
            options={[{ value: "", label: "All tags" }, ...tags]}
        />
    );
}

/** Of which hosts nothing, or nothing new, is known. */
function Coverage({ coverage }: { coverage: readonly ProblemCoverage[] }) {
    const gaps = coverage.flatMap(({ kind, never, failed }) => {
        const label = inventoryLabel(kind);
        return [
            never > 0 && `${label} was never checked on ${plural(never, "host")}, so nothing is known there.`,
            failed > 0 && `${label} could not be checked last time on ${plural(failed, "host")}, so the list may be old there.`,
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

function Nothing({ page }: { page?: Page }) {
    const checked = Math.max(0, ...(page?.coverage ?? []).map((c) => c.checked));
    if (checked === 0) {
        return (
            <StateView
                state="empty"
                icon={<HeartPulse />}
                title="No host was checked yet"
                description="Problems appear here when the hardware of the hosts was collected."
            />
        );
    }
    return (
        <StateView
            state="empty"
            icon={<HeartPulse />}
            title="No known problem"
            description={`${plural(checked, "host was", "hosts were")} checked. Security findings are on the Security page.`}
        />
    );
}

const problemColumns = (
    slug: string,
    page: Page | undefined,
    host: FilterLook & FilterValues,
    mark?: (p: Problem) => void,
): ServerColumn<Problem>[] => [
    {
        id: "severity",
        header: "Severity",
        sort: true,
        phone: "beside",
        cell: (p) => <Badge tone={severityTone(p.severity)}>{p.severity}</Badge>,
        filter: { options: SEVERITIES.map((s) => ({ value: s, count: page?.counts[s] ?? 0 })) },
    },
    {
        id: "problem",
        header: "Problem",
        primary: true,
        className: "whitespace-normal",
        cell: (p) => (
            <>
                <span className="font-medium">{p.title}</span>
                <div className="text-xs text-text-secondary wrap-anywhere">
                    {/* Most details start with the name. */}
                    {[p.detail?.includes(p.name ?? "") ? "" : p.name, p.detail].filter(Boolean).join(": ")}
                </div>
                {p.expected && (
                    <div className="mt-1 text-xs text-text-secondary wrap-anywhere">
                        <Badge>Expected</Badge> {p.expected.note}
                    </div>
                )}
            </>
        ),
    },
    {
        id: "host_id",
        header: "Host",
        phone: "left",
        cell: (p) => <HostLink project={slug} id={p.host_id} name={p.hostname} view={VIEWS[p.kind]} />,
        filter: host,
    },
    {
        id: "kind",
        header: "Area",
        className: "text-text-secondary",
        cell: (p) => inventoryLabel(p.kind),
        filter: { options: (page?.all_kinds ?? []).map((k) => ({ value: k, label: inventoryLabel(k), count: page?.kinds[k] ?? 0 })) },
    },
    { id: "since", header: "Since", sort: true, phone: "right", className: "text-text-secondary", cell: (p) => at(p.first_seen_unix) },
    ...(mark
        ? [
              {
                  id: "actions",
                  header: "Actions",
                  actions: true,
                  phone: "below" as const,
                  cell: (p: Problem) => (
                      <Button size="sm" variant="outline" onClick={() => mark(p)}>
                          {p.expected ? "Not expected any more" : "Mark as expected"}
                      </Button>
                  ),
              },
          ]
        : []),
];

/** Text with its commands, which are between backticks, as code. */
function Commands({ text }: { text: string }) {
    return text.split("`").map((part, i) => (i % 2 ? <Mono key={i}>{part}</Mono> : part));
}

function Details({ problem: p }: { problem: Problem }) {
    return (
        <DataList
            items={[
                ...(p.explanation ? [{ label: "What it means", value: p.explanation }] : []),
                ...(p.remediation ? [{ label: "What to do", value: <Commands text={p.remediation} /> }] : []),
                { label: "First seen", value: at(p.first_seen_unix) },
                { label: "Last checked", value: at(p.checked_at_unix) },
                ...(p.expected
                    ? [
                          {
                              label: "Expected",
                              value: (
                                  <>
                                      on {p.expected.everywhere ? "all hosts" : "this host"}, by {p.expected.marked_by || "someone"}{" "}
                                      {at(p.expected.marked_at_unix)}
                                  </>
                              ),
                          },
                      ]
                    : []),
            ]}
        />
    );
}

function ExpectDialog({ problem, projectID, close, done }: { problem: Problem; projectID: string; close: () => void; done: () => void }) {
    const { host_id, kind, item, problem: id, expected } = problem;
    const [note, setNote] = useState("");
    const [everywhere, setEverywhere] = useState(false);
    const key = { kind, item, problem: id };
    const what = [problem.title, problem.name].filter(Boolean).join(", ");
    const save = async () => {
        if (expected) await unexpectProblem(projectID, expected.everywhere ? key : { ...key, host_id });
        else await expectProblem(projectID, everywhere ? key : { ...key, host_id }, note.trim());
        toast.success(expected ? "No longer marked" : "Marked as expected");
        done();
    };
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && close()}
            title={expected ? "Remove the mark?" : "Mark as expected"}
            description={
                expected
                    ? `${what}: it counts as a problem again${expected.everywhere ? " on all hosts" : ""} and can open an alert.`
                    : `${what}: it opens no alert and is left out of the list, until it gets worse.`
            }
            submitLabel={expected ? "Remove mark" : "Mark as expected"}
            onSubmit={save}
        >
            {!expected && (
                <>
                    <Field label="Why" hint="Optional, for everyone who can see the list.">
                        <Input placeholder="New disk is ordered" value={note} maxLength={500} onChange={(e) => setNote(e.target.value)} autoFocus />
                    </Field>
                    <CheckboxLabel checked={everywhere} onChange={setEverywhere}>
                        On all hosts of the project that have it
                    </CheckboxLabel>
                </>
            )}
        </FormDialog>
    );
}
