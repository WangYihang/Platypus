import type { Language } from "@/i18n";

import { authFetch, authJSON } from "../auth";

import type { BulkTask } from "./bulk";
import { type PageOf, pagePath } from "./paging";
import type * as api from "./schema.gen";

// Reports on one host (#471). The server makes and keeps them.

export type ReportSection = api.ReportSection;

export type ReportContents = api.HostReportContents;

/** A stored report, without its data. */
export type HostReport = api.HostReportRow;

export type HostReportsPage = PageOf<api.HostReportsPage, "reports">;

/** The formats of a report's file, the usual one first. */
export const REPORT_FORMATS = ["pdf", "html", "json"] as const;

export type ReportFormat = (typeof REPORT_FORMATS)[number];

function base(pid: string, hid: string) {
    return `/api/v1/projects/${pid}/hosts/${hid}`;
}

/** What a report on the host would have now. */
export function getHostReportContents(pid: string, hid: string): Promise<ReportContents> {
    return authJSON<ReportContents>(`${base(pid, hid)}/report/contents`);
}

/** How long to wait for an answer; without a limit a lost one would never end. */
const PATIENCE_MS = 20_000;

/** Starts the task that makes a report, which gets the id of the task. Without
 *  sections it has all of them. The same id again makes no second report. */
export function createHostReport(
    pid: string,
    hid: string,
    opts: { id: string; sections?: readonly string[]; commands: boolean; values: boolean },
): Promise<BulkTask> {
    return authJSON<BulkTask>(`${base(pid, hid)}/reports`, {
        method: "POST",
        body: JSON.stringify(opts),
        signal: AbortSignal.timeout(PATIENCE_MS),
    });
}

export async function listHostReports(pid: string, hid: string, cursor?: string): Promise<HostReportsPage> {
    const { reports, ...page } = await authJSON<api.HostReportsPage>(
        pagePath(`${base(pid, hid)}/reports`, { cursor }),
        { signal: AbortSignal.timeout(PATIENCE_MS) },
    );
    return { ...page, items: reports };
}

function readReport(pid: string, hid: string, id: string, query: Record<string, string>): Promise<Response> {
    return authFetch(`${base(pid, hid)}/reports/${id}?${new URLSearchParams(query).toString()}`);
}

/** The report as a page of its own, to look at. */
export async function getHostReportPage(pid: string, hid: string, id: string, lang: Language): Promise<string> {
    return (await readReport(pid, hid, id, { format: "html", lang })).text();
}

/** The report as a file. */
export async function downloadHostReport(
    pid: string,
    hid: string,
    id: string,
    format: ReportFormat,
    lang: Language,
): Promise<{ blob: Blob; filename: string }> {
    const r = await readReport(pid, hid, id, { format, lang, download: "true" });
    const name = /filename="([^"]+)"/.exec(r.headers.get("Content-Disposition") ?? "")?.[1];
    return { blob: await r.blob(), filename: name ?? `report.${format}` };
}

export async function deleteHostReport(pid: string, hid: string, id: string): Promise<void> {
    await authFetch(`${base(pid, hid)}/reports/${id}`, { method: "DELETE" });
}
