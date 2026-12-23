import { authFetch, authJSON } from "../auth";
import type { InventoryKind } from "../inventoryKinds";
import { type PageOf, pagePath } from "./paging";
import type { Refine } from "./refine";
import type * as api from "./schema.gen";

/** A thing on a host and what is wrong with it. Without host_id it is the
 *  problem on every host of the project. */
export type ProblemKey = Pick<api.Problem, "host_id" | "kind" | "item" | "problem">;

/** Something on a host that is broken (#583, #584, #585). */
export type Problem = Refine<api.Problem, { host_id: string }>;

/** How many hosts were looked at for problems of a kind. */
export type ProblemCoverage = api.ProblemCoverage;

export type ProblemsPage = Refine<PageOf<api.Problems, "problems">, { items: Problem[]; kinds: Partial<Record<InventoryKind, number>> }>;

export interface ProblemsQuery {
    kind: readonly string[];
    severity: readonly string[];
    host_id?: string;
    tag?: string;
    q: string;
    /** Found as well as what has q in its text, such as hardware.raid_degraded. */
    problem: readonly string[];
    expected: boolean;
    sort: string;
    desc: boolean;
}

const base = (pid: string) => `/api/v1/projects/${pid}/problems`;

export async function listProblems(pid: string, query: ProblemsQuery, cursor?: string): Promise<ProblemsPage> {
    const params = new URLSearchParams([
        ...query.kind.map((k) => ["kind", k]),
        ...query.severity.map((s) => ["severity", s]),
        ...query.problem.map((p) => ["problem", p]),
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
