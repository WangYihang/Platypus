import type * as api from "@/lib/api/schema.gen";

import { clock } from "../world/clock";
import type { Host } from "../world/host";
import { ADA } from "../world/people";
import { DISK_FAILED, PASSWORDS_ALLOWED, RAID } from "../world/story";
import { DAY, now } from "../world/time";
import { PROJECT, fleet } from "../world/world";
import { USER } from "./about";
import { collectedAt, foundBy } from "./audits";
import { credentialFiles } from "./credentials";
import { type Found, textsOf } from "./findings";
import { networkSecurity } from "./network_security";
import { has, lets, page } from "./pages";
import { P, type Routes, notFound } from "./server";
import { sshFindings } from "./ssh";

type Check = api.InspectionCheck["check"];
type Result = api.InspectionResultView;

const CHECKS: api.InspectionCheck[] = [
    { check: "ssh_server", severity: "medium", max_age_hours: 48 }, { check: "exposed_services", severity: "high", max_age_hours: 48 }, { check: "certificates", severity: "low", max_age_hours: 48 },
    { check: "credential_files", severity: "medium", max_age_hours: 48 }, { check: "hardware", severity: "high", max_age_hours: 48 }, { check: "disk", percent: 90, max_age_hours: 48 },
];

type Hit = Pick<Found, "id" | "evidence"> & { severity?: Found["severity"]; since?: number; mount?: string };

/** What each check finds on a host. since is for the runs of before. */
const FIND: Partial<Record<Check, (h: Host, check: api.InspectionCheck) => Hit[]>> = {
    ssh_server: (h) => sshFindings(h).map((f) => ({ ...f, since: h.facts.role === "mail" ? PASSWORDS_ALLOWED : 0 })),
    exposed_services: (h) => foundBy(networkSecurity, h).filter((f) => f.id.endsWith("_exposed")),
    certificates: (h) => foundBy(networkSecurity, h).filter((f) => f.id.includes("certificate")).map((f) => ({ ...f, since: now() - 10 * DAY })),
    credential_files: (h) => foundBy(credentialFiles, h),
    hardware: (h) => (h.files.disks.some((d) => d.device === RAID) ? [{ id: "hardware.raid_degraded", severity: "high", evidence: `${RAID} (raid1): 1 missing`, since: DISK_FAILED }] : []),
    disk: (h, { percent = 90 }) => h.files.disks.flatMap((d) => {
        const used = (h.files.used(d) / d.total) * 100;
        return used >= percent ? [{ id: "disk", evidence: used.toFixed(0), mount: d.mountpoint, since: now() - 9 * DAY }] : [];
    }),
};

const RANK = ["critical", "high", "medium", "low", "info"];

async function resultOf(h: Host, check: api.InspectionCheck, at: number): Promise<Result> {
    const hits = (FIND[check.check]?.(h, check) ?? []).filter((f) => (f.since ?? 0) < at);
    const bad = hits.some((f) => !f.severity || RANK.indexOf(f.severity) <= RANK.indexOf(check.severity ?? "info"));
    const findings = await Promise.all(hits.map(async ({ id, severity, evidence, mount }): Promise<api.InspectionFinding> =>
        mount ? { id, title: `${mount} is ${evidence}% full`, title_text: [{ code: "mount_full", values: { mount, percent: evidence } }] } : { id, severity, title: (await textsOf(id)).title }));
    return { host_id: h.id, hostname: h.facts.name, check: check.check, result: hits.length === 0 ? "passed" : bad ? "failed" : "warning", findings, findings_total: findings.length, collected_at_ms: Math.min(collectedAt(h), at) * 1000 };
}

interface Run {
    view: api.InspectionRunView;
    results: Result[];
}

const inspection = { id: "inspection-baseline", name: "Weekly baseline", scope: {}, checks: CHECKS };

async function runAt(at: number, previous: Run | undefined, by?: api.UserBody): Promise<Run> {
    const results = await Promise.all(fleet.flatMap((h) => CHECKS.map((c) => resultOf(h, c, at))));
    const failed = (r: Result | undefined) => r?.result === "failed";
    for (const r of results) {
        const before = previous?.results.find((p) => p.host_id === r.host_id && p.check === r.check);
        r.previous = before?.result;
        r.change = !before ? undefined : failed(r) ? (failed(before) ? "still_failing" : "newly_failed") : failed(before) ? "fixed" : undefined;
    }
    const counts = (check: Check): api.InspectionRunCounts => {
        const of = results.filter((r) => r.check === check);
        const count = (what: string) => of.filter((r) => r.result === what || r.change === what).length;
        return { passed: count("passed"), failed: count("failed"), warning: count("warning"), unknown: 0, not_applicable: 0, newly_failed: count("newly_failed"), fixed: count("fixed") };
    };
    return {
        results,
        view: {
            id: `run-${at}`, inspection_id: inspection.id, name: inspection.name, scope: inspection.scope, state: "finished", started_at_ms: at * 1000, finished_at_ms: at * 1000 + 1312, hosts: fleet.length, hidden_checks: 0, previous_run_id: previous?.view.id,
            hosts_failed: new Set(results.filter(failed).map((r) => r.host_id)).size, checks: CHECKS.map((c) => ({ ...c, counts: counts(c.check) })), ...(by && { started_by: by.id, started_by_name: by.username }),
        },
    };
}

let known: Promise<Run[]> | undefined;
/** The newest first: one each week, and those that the visitor starts. */
const runs = () => (known ??= (async () => {
    const all: Run[] = [];
    // The last Mondays at 03:30.
    const today = new Date(clock(0, "12:00:00") * 1000).getUTCDay();
    const monday = (today + 6) % 7 || 7;
    for (const week of [4, 3, 2, 1, 0]) all.unshift(await runAt(clock(monday + week * 7, "03:30:02"), all[0]));
    return all;
})());

const next = () => {
    const today = new Date(clock(0, "12:00:00") * 1000).getUTCDay();
    return clock(-((8 - today) % 7 || 7), "03:30:00") * 1000;
};

const view = async (): Promise<api.InspectionView> => ({
    ...inspection, project_id: PROJECT, only_new_failures: true, schedule: { every: "week", weekday: "monday", at: "03:30", time_zone: "Europe/Amsterdam" }, next_run_at_ms: next(), last_run: (await runs())[0]!.view, created_at_ms: (now() - 118 * DAY) * 1000,
    updated_at_ms: (now() - 118 * DAY) * 1000, updated_by: ADA.id, updated_by_name: ADA.name,
});

async function runOf(id = ""): Promise<Run> {
    const run = (await runs()).find((r) => r.view.id === id);
    if (!run) throw notFound("run");
    return run;
}

export const inspectionRoutes: Routes = {
    [`GET ${P}/inspections`]: async (): Promise<api.InspectionsPage> => ({ inspections: [await view()] }),
    [`GET ${P}/inspections/:inspection/runs`]: async ({ query }) => {
        const { items, next_cursor } = page((await runs()).map((r) => r.view), query);
        return { runs: items, next_cursor } satisfies api.InspectionRunsPage;
    },
    [`POST ${P}/inspections/:inspection/run`]: async () => {
        const all = await runs();
        all.unshift(await runAt(now(), all[0], USER));
        return all[0]!.view;
    },
    [`GET ${P}/inspection_runs/:run`]: async ({ at }): Promise<api.InspectionRunDetail> => {
        const { view: run } = await runOf(at.run);
        return { ...run, previous_started_at_ms: (await runs()).find((r) => r.view.id === run.previous_run_id)?.view.started_at_ms };
    },
    [`GET ${P}/inspection_runs/:run/results`]: async ({ at, query }) => {
        const all = (await runOf(at.run)).results.filter((r) => lets(query, "result", r.result) && lets(query, "check", r.check) && lets(query, "change", r.change) && has(query, r.hostname));
        const { items, next_cursor } = page(all, query);
        return { results: items, next_cursor, hidden_checks: 0 } satisfies api.InspectionResultsPage;
    },
};
