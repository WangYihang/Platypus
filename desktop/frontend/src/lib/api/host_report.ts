import { authFetch, authJSON } from "../auth";

// The report on one host (#471). The server makes it on request.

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

export type ReportFormat = "html" | "json";

function base(pid: string, hid: string) {
    return `/api/v1/projects/${pid}/hosts/${hid}/report`;
}

/** What a report on the host would have now. */
export async function getHostReportContents(pid: string, hid: string): Promise<ReportSection[]> {
    return (await authJSON<{ sections: ReportSection[] }>(`${base(pid, hid)}/contents`)).sections;
}

/** Makes the report. Without sections it has all of them. */
export async function getHostReport(
    pid: string,
    hid: string,
    opts: { format: ReportFormat; sections?: readonly string[]; commands: boolean },
): Promise<{ blob: Blob; filename: string }> {
    const p = new URLSearchParams({ format: opts.format });
    for (const s of opts.sections ?? []) p.append("section", s);
    if (opts.commands) p.set("commands", "true");
    const r = await authFetch(`${base(pid, hid)}?${p}`);
    if (!r.ok) throw new Error(`${r.status}: ${await r.text()}`);
    const name = /filename="([^"]+)"/.exec(r.headers.get("Content-Disposition") ?? "")?.[1];
    return { blob: await r.blob(), filename: name ?? `report.${opts.format}` };
}
