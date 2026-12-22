import { useMemo } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Columns3, RefreshCw } from "lucide-react";
import { toast } from "sonner";

import DataTable from "@/components/DataTable";
import { FilterMenu } from "@/components/DataTableToolbar";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import ViewTabs from "@/components/ViewTabs";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { projectHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import {
    type ComparedRow,
    type Comparison,
    type CompareStatus,
    MAX_COMPARE_HOSTS,
    MIN_COMPARE_HOSTS,
    compareHosts,
    compareParams,
    readHostLists,
} from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { useHostFilter } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { useIsPhone } from "@/lib/useMediaQuery";
import { useAccess } from "@/lib/useAccess";
import { useTableState } from "@/lib/useTableState";

import { ExportButtons } from "./SearchPanel";
import ComparedHosts from "./ComparedHosts";
import { SECTIONS } from "./compareSections";
import CompareDetail from "./CompareDetail";
import { compareColumns } from "./compareColumns";

const FILTERS = ["status"] as const;

// HostComparePage shows some hosts of the project side by side (#473),
// one section at a time. The hosts, the section and the filters are in
// the URL, so a comparison can be linked.
export default function HostComparePage() {
    const project = useCurrentProject();
    const [params, setParams] = useSearchParams();
    const ids = useMemo(() => [...new Set(params.getAll("host"))], [params]);
    const section = SECTIONS.find((s) => s.value === params.get("section")) ?? SECTIONS[0];
    const access = useAccess(project.id);
    const picker = useHostFilter(project.id, ids, { several: true });

    const change = (to: (p: URLSearchParams) => void) => {
        const next = new URLSearchParams(params);
        to(next);
        setParams(next, { replace: true });
    };
    const setHosts = (hosts: readonly string[]) => {
        if (hosts.length > MAX_COMPARE_HOSTS && hosts.length > ids.length) {
            toast.warning(`Up to ${MAX_COMPARE_HOSTS} hosts can be compared. Remove one to add another.`);
            return;
        }
        change((p) => {
            p.delete("host");
            hosts.forEach((h) => p.append("host", h));
        });
    };

    return (
        <PageBody>
            <div className="flex flex-wrap items-center gap-2">
                <FilterMenu
                    filter={{ ...picker, id: "host", label: "Hosts", text: "Find a host" }}
                    on={ids}
                    set={setHosts}
                />
                <ViewTabs
                    value={section.value}
                    onChange={(value) =>
                        change((p) => {
                            p.set("section", value);
                            p.delete("q");
                        })
                    }
                    options={SECTIONS}
                />
            </div>
            {section.onRequest && !access.can("rpc:invoke") ? (
                access.known ? (
                    <StateView state="denied" what={section.label.toLowerCase()} need={access.need("rpc:invoke")} />
                ) : (
                    <StateView state="loading" error={access.error} onRetry={access.refetch} />
                )
            ) : ids.length < MIN_COMPARE_HOSTS ? (
                <StateView
                    state="empty"
                    icon={<Columns3 />}
                    title="Choose hosts to compare"
                    description={`Add ${MIN_COMPARE_HOSTS} to ${MAX_COMPARE_HOSTS} hosts above, or select them in the host list and press Compare.`}
                    action={
                        <Button asChild size="sm" variant="outline">
                            <Link to={projectHref(project.slug, "hosts")}>Open the host list</Link>
                        </Button>
                    }
                />
            ) : (
                <ComparisonView key={`${project.id} ${section.value}`} ids={ids} section={section} names={picker.options} />
            )}
        </PageBody>
    );
}

interface ViewProps {
    ids: readonly string[];
    section: (typeof SECTIONS)[number];
    /** What the hosts are called, as far as it is known. */
    names: ReturnType<typeof useHostFilter>["options"];
}

function ComparisonView({ ids, section, names }: ViewProps) {
    const project = useCurrentProject();
    const phone = useIsPhone();
    const state = useTableState(FILTERS);
    const opts = { hosts: ids, section: section.value, status: state.filters.status, q: state.q.trim() };
    const page = usePagedList<ComparedRow, Comparison>(
        qk.inventoryCompare(project.id, opts),
        (cursor) => compareHosts(project.id, opts, cursor),
        { keepPrevious: true },
    );
    const { first } = page;
    const hosts = useMemo(
        () => first?.hosts.map((h) => ({ ...h, hostname: names?.find((n) => n.value === h.host_id)?.label ?? h.hostname })),
        [first?.hosts, names],
    );
    const columns = useMemo(
        () => compareColumns({ section, hosts: hosts ?? [], counts: first?.counts, phone }),
        [section, hosts, first?.counts, phone],
    );
    const read = useReadNow(section, ids);
    const nothing = hosts?.every((h) => !h.collected);

    return (
        <>
            {hosts && first && (
                <>
                    <ComparedHosts hosts={hosts} section={section} failed={read.failed} />
                    {first.counts.hidden > 0 && (
                        <Alert>
                            Hidden values are not compared:{" "}
                            {first.redaction === "all"
                                ? "your project role lacks inventory:secrets. Ask a project admin for access."
                                : "the inventory policy of at least one host masks secrets."}
                        </Alert>
                    )}
                    <NotCompared counts={first.counts} shown={state.filters.status} />
                </>
            )}
            {nothing ? (
                <StateView state="empty" title="Nothing to compare yet" description={section.whenEmpty} action={read.button} />
            ) : (
                <DataTable<ComparedRow>
                    mode="server"
                    id="comparison"
                    noun={section.noun}
                    state={state}
                    columns={columns}
                    page={page}
                    total={first && total(first.counts, state.filters.status)}
                    // The counts are of the rows that match the search.
                    totalUnfiltered={first && !opts.q ? total(first.counts, []) : undefined}
                    rowID={rowID}
                    detail={(row) => <CompareDetail row={row} hosts={hosts ?? []} section={section.value} />}
                    search={`Search ${section.search}`}
                    toolbar={
                        <>
                            {read.button}
                            <ExportButtons kind="compare" params={first ? compareParams(opts) : null} />
                        </>
                    }
                    empty={<StateView state="empty" title={section.none ?? `No ${section.noun} on these hosts`} action={read.button} />}
                />
            )}
        </>
    );
}

const rowID = (r: ComparedRow) => JSON.stringify([r.kind, r.group, r.name]);

/** The rows with one of these statuses, all of them for none. */
function total(counts: Comparison["counts"], statuses: readonly string[]): number {
    return Object.entries(counts).reduce((n, [st, c]) => (statuses.length === 0 || statuses.includes(st) ? n + c : n), 0);
}

// NotCompared says what a filter leaves out that could be a difference.
function NotCompared({ counts, shown }: { counts: Comparison["counts"]; shown: readonly string[] }) {
    if (shown.length === 0) return null;
    const left = (st: CompareStatus, why: string) => (counts[st] > 0 && !shown.includes(st) ? [`${counts[st]} ${why}`] : []);
    const parts = [...left("hidden", "with hidden values"), ...left("unknown", "without enough data")];
    if (parts.length === 0) return null;
    return (
        <p role="note" className="text-sm text-text-secondary">
            Not compared and not in this list: {parts.join(", ")}.
        </p>
    );
}

// useReadNow reads the section from the agents, where that is not done
// automatically and the caller may do it.
function useReadNow({ value, onRequest }: ViewProps["section"], ids: readonly string[]) {
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const client = useQueryClient();
    const read = useMutation({
        mutationFn: () => readHostLists(project.id, value, ids),
        onSuccess: () => client.invalidateQueries({ queryKey: qk.inventoryCompare(project.id) }),
        onError: (e) => toast.error(`Could not read from the hosts: ${humanizeError(e)}`),
    });
    return {
        failed: new Map(read.data?.hosts.flatMap((h) => (h.error ? [[h.host_id, h.error] as const] : []))),
        button: onRequest && access.can("rpc:invoke") && (
            <Button size="sm" variant="outline" loading={read.isPending} onClick={() => read.mutate()}>
                <RefreshCw />
                Read now
            </Button>
        ),
    };
}
