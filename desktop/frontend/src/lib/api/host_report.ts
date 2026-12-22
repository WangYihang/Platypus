import { authFetch, authJSON } from "../auth";

import { type Page, pagePath } from "./paging";

// Reports on one host (#471). The server makes and keeps them.

export interface ReportSection {
    section: string;
    title: string;
    // What became of it; a section with data the caller may see is
    // "included".
    state: "included" | "not_collected" | "not_permitted" | "left_out" | "failed";
    // The permission the caller lacks.
    needs?: string;
    collected_at_unix?: number;
    // Collected more than 48 hours ago.
    old?: boolean;
    incomplete?: boolean;
    // What is missing and why.
    notes?: string[];
}

export interface ReportContents {
    sections: ReportSection[];
    // The caller may put values of environment variables in.
    can_see_values: boolean;
}

/** A stored report, without its data. */
export interface HostReport {
    id: string;
    host_id: string;
    created_at_ms: number;
    created_by: string;
    created_by_name: string;
    commands: boolean;
    values: boolean;
    // The titles of the sections with data.
    sections: string[];
    size_bytes: number;
    can_delete: boolean;
}

export interface HostReportsPage extends Page<HostReport> {
    total: number;
    // Days reports are kept; 0 is forever.
    retention_days: number;
}

export type ReportFormat = "html" | "json";

function base(pid: string, hid: string) {
    return `/api/v1/projects/${pid}/hosts/${hid}`;
}

/** What a report on the host would have now. */
export function getHostReportContents(pid: string, hid: string): Promise<ReportContents> {
    return authJSON<ReportContents>(`${base(pid, hid)}/report/contents`);
}

/** Makes and stores a report. Without sections it has all of them. */
export function createHostReport(
    pid: string,
    hid: string,
    opts: { sections?: readonly string[]; commands: boolean; values: boolean },
): Promise<HostReport> {
    return authJSON<HostReport>(`${base(pid, hid)}/reports`, { method: "POST", body: JSON.stringify(opts) });
}

export async function listHostReports(pid: string, hid: string, cursor?: string): Promise<HostReportsPage> {
    const { reports, ...page } = await authJSON<Omit<HostReportsPage, "items"> & { reports: HostReport[] }>(
        pagePath(`${base(pid, hid)}/reports`, { cursor }),
    );
    return { ...page, items: reports };
}

async function readReport(pid: string, hid: string, id: string, query: string): Promise<Response> {
    const r = await authFetch(`${base(pid, hid)}/reports/${id}?${query}`);
    if (!r.ok) throw new Error(`${r.status}: ${await r.text()}`);
    return r;
}

/** The report as a page of its own, to look at. */
export async function getHostReportPage(pid: string, hid: string, id: string): Promise<string> {
    return (await readReport(pid, hid, id, "format=html")).text();
}

/** The report as a file. */
export async function downloadHostReport(
    pid: string,
    hid: string,
    id: string,
    format: ReportFormat,
): Promise<{ blob: Blob; filename: string }> {
    const r = await readReport(pid, hid, id, `format=${format}&download=true`);
    const name = /filename="([^"]+)"/.exec(r.headers.get("Content-Disposition") ?? "")?.[1];
    return { blob: await r.blob(), filename: name ?? `report.${format}` };
}

export async function deleteHostReport(pid: string, hid: string, id: string): Promise<void> {
    const r = await authFetch(`${base(pid, hid)}/reports/${id}`, { method: "DELETE" });
    if (!r.ok) throw new Error(`${r.status}: ${await r.text()}`);
}
