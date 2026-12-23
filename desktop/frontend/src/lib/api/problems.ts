import { authFetch, authJSON } from "../auth";
import type { InventoryKind } from "../inventoryKinds";
import type { Severity, SeverityCounts } from "./hosts";
import { type Page, pagePath } from "./paging";

/** A thing on a host and what is wrong with it. */
export interface ProblemKey {
    /** Absent for the problem on every host of the project. */
    host_id?: string;
    kind: InventoryKind;
    item: string;
    problem: string;
}

/** Something on a host that is broken (#583, #584, #585). */
export interface Problem extends ProblemKey {
    host_id: string;
    hostname: string;
    /** What people call the item; absent when a host has only one. */
    name?: string;
    severity: Severity;
    title: string;
    detail?: string;
    explanation?: string;
    remediation?: string;
    first_seen_unix: number;
    checked_at_unix: number;
    expected?: { everywhere?: boolean; note?: string; marked_by: string; marked_at_unix: number };
}

/** How many hosts were looked at for problems of a kind. */
export interface ProblemCoverage {
    kind: InventoryKind;
    checked: number;
    /** The last attempt failed: what is listed is older. */
    failed: number;
    /** Nothing is known of these, which is not the same as good. */
    never: number;
}

export interface ProblemsPage extends Page<Problem> {
    // Over all pages, without what is expected.
    counts: SeverityCounts;
    kinds: Partial<Record<InventoryKind, number>>;
    hosts: number;
    expected: number;
    coverage: ProblemCoverage[];
    can_mark: boolean;
    all_kinds: InventoryKind[];
}

export interface ProblemsQuery {
    kind: readonly string[];
    severity: readonly string[];
    host_id?: string;
    tag?: string;
    q: string;
    expected: boolean;
    sort: string;
    desc: boolean;
}

const base = (pid: string) => `/api/v1/projects/${pid}/problems`;

export async function listProblems(pid: string, query: ProblemsQuery, cursor?: string): Promise<ProblemsPage> {
    const params = new URLSearchParams([
        ...query.kind.map((k) => ["kind", k]),
        ...query.severity.map((s) => ["severity", s]),
        ["sort", query.sort],
        ["desc", String(query.desc)],
    ]);
    for (const id of ["host_id", "tag", "q"] as const) if (query[id]) params.set(id, query[id]);
    if (query.expected) params.set("expected", "true");
    const { problems, ...page } = await authJSON<Omit<ProblemsPage, "items"> & { problems: Problem[] }>(
        pagePath(`${base(pid)}?${params}`, { cursor }),
    );
    return { ...page, items: problems };
}

/** Says that a problem that is there now is known and no reason to act. */
export async function expectProblem(pid: string, key: ProblemKey, note: string): Promise<void> {
    await authFetch(`${base(pid)}/expected`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...key, note }),
    });
}

export async function unexpectProblem(pid: string, { host_id, kind, item, problem }: ProblemKey): Promise<void> {
    const params = new URLSearchParams({ kind, item, problem, ...(host_id && { host_id }) });
    await authFetch(`${base(pid)}/expected?${params}`, { method: "DELETE" });
}
