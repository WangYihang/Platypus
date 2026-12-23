import type { Sentence } from "@/lib/sentence";
import { authFetch, authJSON } from "../auth";
import type { AlertRuleScope } from "./alerts";
import { postJSON } from "./bulk";
import type { Severity } from "./hosts";
import { MAX_PAGE_LIMIT, type Page, pagePath } from "./paging";

// Inspections (#470), the wire shapes of
// internal/operations/ops_inspections.go. Times are Unix milliseconds.

export type InspectionResultName = "passed" | "failed" | "warning" | "unknown" | "not_applicable";
export type InspectionChange = "newly_failed" | "still_failing" | "fixed" | "no_longer_known" | "first";

export type InspectionCheckID =
    | "ssh_logins"
    | "ssh_keys"
    | "ssh_server"
    | "sudo"
    | "persistence"
    | "containers"
    | "credential_files"
    | "exposed_services"
    | "certificates"
    | "allowed_ports"
    | "disk"
    | "hardware"
    | "updates"
    | "package_sources"
    | "changed_files";

/** A check with the parameters it has. */
export interface InspectionCheck {
    check: InspectionCheckID;
    /** Older data says nothing. */
    max_age_hours?: number;
    /** A finding from here on fails; those below are a warning. */
    severity?: Severity;
    /** Such as 22, 8000-8100 or 53/udp. */
    ports?: string[];
    percent?: number;
}

export const WEEKDAYS = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"] as const;

export interface InspectionSchedule {
    every: "day" | "week";
    weekday?: (typeof WEEKDAYS)[number];
    /** A time of the day, such as 03:00. */
    at: string;
    /** Such as Europe/Berlin. */
    time_zone: string;
}

export interface Inspection {
    id: string;
    name: string;
    checks: InspectionCheck[];
    scope: AlertRuleScope;
    /** Absent when it runs only by hand, as next_run_at_ms. */
    schedule?: InspectionSchedule;
    next_run_at_ms?: number;
    /** Channels hear only of runs in which something new fails. */
    only_new_failures: boolean;
    last_run?: InspectionRun;
}

export interface InspectionCounts {
    passed: number;
    failed: number;
    warning: number;
    unknown: number;
    not_applicable: number;
    newly_failed: number;
    fixed: number;
}

export interface InspectionRun {
    id: string;
    inspection_id: string;
    /** The inspection's name and hosts as they were, like the checks. */
    name: string;
    scope: AlertRuleScope;
    /** failed: it was given up, see error, and lacks some hosts. */
    state: "running" | "finished" | "failed";
    error?: string;
    started_at_ms: number;
    /** Absent when the schedule started it. */
    started_by?: string;
    started_by_name?: string;
    finished_at_ms?: number;
    /** Those it has looked at. */
    hosts: number;
    /** Absent while it runs, and when checks are hidden. */
    hosts_failed?: number;
    /** counts is absent while it runs. */
    checks: (InspectionCheck & { counts?: InspectionCounts })[];
    /** Checks the caller may not see. */
    hidden_checks: number;
    previous_run_id?: string;
}

export interface InspectionRunDetail extends InspectionRun {
    previous_started_at_ms?: number;
    /** What the run before had and this one has not. */
    gone_checks?: InspectionCheckID[];
    gone_hosts?: string[];
    gone_hosts_total?: number;
}

export interface InspectionResult {
    host_id: string;
    hostname: string;
    check: InspectionCheckID;
    result: InspectionResultName;
    /** Why it is not known, or why there may be more. */
    reason?: string;
    /** reason by code; absent for old runs. */
    reason_text?: Sentence[];
    /** The first of findings_total, the worst first. */
    findings: InspectionFinding[];
    findings_total: number;
    collected_at_ms?: number;
    previous?: InspectionResultName;
    change?: InspectionChange;
}

export interface InspectionFinding {
    id: string;
    severity?: Severity;
    title: string;
    /** The title by code, for other languages than English. */
    title_text?: Sentence[];
}

export interface InspectionFields {
    name: string;
    checks: InspectionCheck[];
    scope: AlertRuleScope;
    /** {} to run it only by hand. */
    schedule: InspectionSchedule | Record<string, never>;
    only_new_failures: boolean;
}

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
