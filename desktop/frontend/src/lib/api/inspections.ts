import { authFetch, authJSON } from "../auth";
import { postJSON } from "./bulk";
import { MAX_PAGE_LIMIT, type Page, pagePath } from "./paging";
import type * as api from "./schema.gen";
import type { Refine } from "./refine";

// Inspections (#470), the wire shapes of
// internal/operations/ops_inspections.go. Times are Unix milliseconds.

export type InspectionResultName = api.InspectionResultView["result"];
export type InspectionChange = NonNullable<api.InspectionResultView["change"]>;

export type InspectionCheckID = api.InspectionCheck["check"];

/** A check with the parameters it has. */
export type InspectionCheck = api.InspectionCheck;

export const WEEKDAYS = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"] as const;

export type InspectionSchedule = api.InspectionSchedule & Required<Pick<api.InspectionSchedule, "every" | "at" | "time_zone">>;

export type Inspection = Refine<api.InspectionView, { schedule?: InspectionSchedule }>;

export type InspectionCounts = api.InspectionRunCounts;

export type InspectionRun = api.InspectionRunView;

export type InspectionRunDetail = api.InspectionRunDetail;

export type InspectionResult = api.InspectionResultView;
export type InspectionFinding = api.InspectionFinding;

export type InspectionFields = Refine<Required<api.InspectionFields>, { schedule: InspectionSchedule | Record<string, never> }>;

export interface InspectionResultQuery {
    result?: readonly string[];
    check?: readonly string[];
    change?: readonly string[];
    q?: string;
}

const base = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}`;
const path = (pid: string, id: string) => `${base(pid)}/inspections/${encodeURIComponent(id)}`;
const runPath = (pid: string, id: string) => `${base(pid)}/inspection_runs/${encodeURIComponent(id)}`;

/** All of them: a project has at most 20. */
export async function listInspections(pid: string): Promise<Inspection[]> {
    const j = await authJSON<{ inspections: Inspection[] }>(`${base(pid)}/inspections?limit=${MAX_PAGE_LIMIT}`);
    return j.inspections;
}

export function createInspection(pid: string, fields: InspectionFields): Promise<Inspection> {
    return postJSON(`${base(pid)}/inspections`, fields);
}

export function updateInspection(pid: string, id: string, fields: InspectionFields): Promise<Inspection> {
    return authJSON(path(pid, id), {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(fields),
    });
}

export function deleteInspection(pid: string, id: string): Promise<{ deleted: boolean }> {
    return authJSON(path(pid, id), { method: "DELETE" });
}

export function runInspection(pid: string, id: string): Promise<InspectionRun> {
    return postJSON(`${path(pid, id)}/run`, {});
}

export async function listInspectionRuns(pid: string, id: string, cursor?: string): Promise<Page<InspectionRun>> {
    const j = await authJSON<{ runs: InspectionRun[]; next_cursor?: string }>(pagePath(`${path(pid, id)}/runs`, { cursor }));
    return { items: j.runs, next_cursor: j.next_cursor };
}

export function getInspectionRun(pid: string, id: string): Promise<InspectionRunDetail> {
    return authJSON(runPath(pid, id));
}

function resultParams(query: InspectionResultQuery): URLSearchParams {
    const p = new URLSearchParams();
    for (const [name, value] of Object.entries(query)) if (value?.length) p.set(name, String(value));
    return p;
}

export async function listInspectionResults(
    pid: string,
    runID: string,
    query: InspectionResultQuery,
    cursor?: string,
): Promise<Page<InspectionResult>> {
    const j = await authJSON<{ results: InspectionResult[]; next_cursor?: string }>(
        pagePath(`${runPath(pid, runID)}/results?${resultParams(query)}`, { cursor }),
    );
    return { items: j.results, next_cursor: j.next_cursor };
}

/** Every result that matches, as CSV. */
export async function exportInspectionResults(pid: string, runID: string, query: InspectionResultQuery): Promise<Blob> {
    const r = await authFetch(`${runPath(pid, runID)}/results/export?${resultParams(query)}`);
    return r.blob();
}
