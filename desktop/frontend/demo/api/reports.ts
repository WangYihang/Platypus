import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { world } from "../world/current";
import { iso, now } from "../world/time";
import { addTask, viewOf } from "./bulk_tasks";
import { page } from "./pages";
import { HOST, Refusal, type Routes, hostOf, notFound } from "./server";
import type { Options } from "./report_data";

interface Report {
    row: api.HostReportRow;
    data: api.HostReport;
}
const reports: Report[] = [];

async function make(h: Host, options: Options, who = world.visitor, at = now(), id = `report-${reports.length + 1}`): Promise<api.HostReportRow> {
    const { reportOn } = await import("./report_data");
    const data = await reportOn(h, options, who, at);
    const sections = data.sections.filter((s) => s.state === "included").map((s) => s.section);
    const row = { id, host_id: h.id, sections, section_ids: data.sections.filter((s) => s.state === "included").map((s) => s.section), commands: options.commands, values: options.values, created_at_ms: Math.round(at * 1000), created_by: who.id, created_by_name: who.name, can_delete: true, size_bytes: JSON.stringify(data).length };
    reports.unshift({ row, data });
    return row;
}

const made = new Map<Host, Promise<unknown>>();

/** Those that were there before, once somebody looks. */
function earlier(h: Host) {
    const all = h.project.reports.filter((r) => r.host === h.facts.name);
    if (!made.has(h)) made.set(h, Promise.all(all.map((r) => make(h, { commands: true, values: false }, r.who, r.at))));
    return made.get(h)!;
}

function reportOf(id = "") {
    const report = reports.find((r) => r.row.id === id);
    if (!report) throw notFound("report");
    return report;
}

/** The page may not ask for a file, so it comes as a script with the bytes in it. */
async function pdfOf(hostname: string): Promise<Response> {
    const { host, made: day, load } = world.reportPDF;
    if (hostname !== host) throw new Refusal(400, "unsupported", `This is not part of the demo: it has the PDF of ${host} only.`);
    const [, base64 = ""] = (await load()).default.split(",");
    const bytes = Uint8Array.from(atob(base64), (b) => b.charCodeAt(0));
    return new Response(bytes, { headers: { "Content-Type": "application/pdf", "Content-Disposition": `attachment; filename="report-${host}-${day}.pdf"` } });
}

export const reportRoutes: Routes = {
    [`GET ${HOST}/report/contents`]: async (c): Promise<api.HostReportContents> => ({ can_see_values: true, online: hostOf(c).online, sections: (await import("./report_data")).sectionsOf(hostOf(c)) }),
    [`GET ${HOST}/reports`]: async (c): Promise<api.HostReportsPage> => {
        await earlier(hostOf(c));
        const { items, total, next_cursor } = page(reports.filter((r) => r.row.host_id === hostOf(c).id).map((r) => r.row), c.query);
        return { reports: items, total, next_cursor, retention_days: 0 };
    },
    // A task makes it, which has its id.
    [`POST ${HOST}/reports`]: async (c): Promise<api.BulkTaskView> => {
        const { id, ...options } = await c.json<Options & { id: string }>();
        const task = addTask(world.visitor, [hostOf(c)], {
            id, kind: "host_report", title: "", request: options,
            work: async (h) => (await make(h, options, world.visitor, now(), id), { state: "succeeded" }),
        });
        return viewOf(task);
    },
    [`GET ${HOST}/reports/:report`]: async (c) => {
        await earlier(hostOf(c));
        const { data } = reportOf(c.at.report);
        if (c.query.get("format") === "pdf") return pdfOf(data.host.hostname);
        const json = c.query.get("format") === "json";
        const file = `${data.host.hostname}-${iso(now()).slice(0, 10)}.${json ? "json" : "html"}`;
        const headers = { "Content-Type": json ? "application/json" : "text/html", "Content-Disposition": `attachment; filename="${file}"` };
        return new Response(json ? JSON.stringify(data, null, 2) : (await import("./report_page")).pageOf(data), { headers });
    },
    [`DELETE ${HOST}/reports/:report`]: (c) => {
        reports.splice(reports.indexOf(reportOf(c.at.report)), 1);
        return undefined;
    },
};
