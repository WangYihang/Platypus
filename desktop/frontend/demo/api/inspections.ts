import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import type { Host } from "../world/host";
import { outside } from "../world/paths";
import { DAY, now } from "../world/time";
import { hostsIn, perProject, projectOf } from "../world/world";
import { USER } from "./about";
import { collectedAt, foundBy } from "./audits";
import { credentialFiles } from "./credentials";
import { type Found, textsOf } from "./findings";
import { hardwareProblems } from "./hardware";
import { networkSecurity } from "./network_security";
import { has, lets, page } from "./pages";
import { nextRun } from "./schedule";
import { type Call, P, type Routes, notFound } from "./server";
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
    ssh_server: (h) => sshFindings(h).map((f) => ({ ...f, since: h.facts.passwordsSince ?? 0 })),
    exposed_services: (h) => foundBy(networkSecurity, h).filter((f) => f.id.endsWith("_exposed")),
    certificates: (h) => foundBy(networkSecurity, h).filter((f) => f.id.includes("certificate")).map((f) => ({ ...f, since: now() - 10 * DAY })),
    credential_files: (h) => foundBy(credentialFiles, h),
    hardware: hardwareProblems,
    disk: (h, { percent = 90 }) => h.files.disks.flatMap((d) => {
        const used = (h.files.used(d) / d.total) * 100;
        return used >= percent ? [{ id: "disk", evidence: used.toFixed(0), mount: outside(d.mountpoint), since: now() - 9 * DAY }] : [];
    }),
};

const RANK = ["critical", "high", "medium", "low", "info"];

/** Only the room on the disks is known on every system. */
const notCollected = (h: Host, { check }: api.InspectionCheck): Result => ({ host_id: h.id, hostname: h.facts.name, check, result: "not_applicable", findings: [], findings_total: 0, reason: "Not collected on this operating system.", reason_text: [{ code: "os_not_collected" }] });

async function resultOf(h: Host, check: api.InspectionCheck, at: number): Promise<Result> {
    if (!h.linux && check.check !== "disk") return notCollected(h, check);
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

const inspectionOf = (project?: string) => ({ id: "inspection-baseline", name: projectOf(project).inspection, scope: {}, checks: CHECKS });

async function runAt(project: string, at: number, previous: Run | undefined, by?: api.UserBody): Promise<Run> {
    const [inspection, hosts] = [inspectionOf(project), hostsIn(project)];
    const results = await Promise.all(hosts.flatMap((h) => CHECKS.map((c) => resultOf(h, c, at))));
    const failed = (r: Result | undefined) => r?.result === "failed";
    for (const r of results) {
        const before = previous?.results.find((p) => p.host_id === r.host_id && p.check === r.check);
        r.previous = before?.result;
        r.change = !before ? undefined : failed(r) ? (failed(before) ? "still_failing" : "newly_failed") : failed(before) ? "fixed" : undefined;
    }
    const counts = (check: Check): api.InspectionRunCounts => {
        const of = results.filter((r) => r.check === check);
        const count = (what: string) => of.filter((r) => r.result === what || r.change === what).length;
        return { passed: count("passed"), failed: count("failed"), warning: count("warning"), unknown: 0, not_applicable: count("not_applicable"), newly_failed: count("newly_failed"), fixed: count("fixed") };
    };
    return {
        results,
        view: {
            id: `run-${at}`, inspection_id: inspection.id, name: inspection.name, scope: inspection.scope, state: "finished", started_at_ms: at * 1000, finished_at_ms: at * 1000 + 1312, hosts: hosts.length, hidden_checks: 0, previous_run_id: previous?.view.id,
            hosts_failed: new Set(results.filter(failed).map((r) => r.host_id)).size, checks: CHECKS.map((c) => ({ ...c, counts: counts(c.check) })), ...(by && { started_by: by.id, started_by_name: by.username }),
        },
    };
}

const { at: clock, timezone } = world.clock;
const WEEKLY: api.Schedule = { every: "week", weekday: "monday", at: "03:30", time_zone: timezone };
const todayIs = () => new Date(clock(0, "12:00:00") * 1000).getUTCDay();

/** The newest first: one each week, and those that the visitor starts. */
const runsIn = perProject(async ({ id }) => {
    const all: Run[] = [];
    // The last Mondays at 03:30.
    const monday = (todayIs() + 6) % 7 || 7;
    for (const week of [4, 3, 2, 1, 0]) all.unshift(await runAt(id, clock(monday + week * 7, "03:30:02"), all[0]));
    return all;
});

const view = async (project = ""): Promise<api.InspectionView> => ({
    ...inspectionOf(project), project_id: project, only_new_failures: true, schedule: WEEKLY, next_run_at_ms: nextRun(WEEKLY) * 1000, last_run: (await runsIn(project))[0]!.view, created_at_ms: (now() - 118 * DAY) * 1000,
    updated_at_ms: (now() - 118 * DAY) * 1000, updated_by: USER.id, updated_by_name: USER.username,
});

async function runOf({ at }: Call): Promise<Run> {
    const run = (await runsIn(at.project)).find((r) => r.view.id === at.run);
    if (!run) throw notFound("run");
    return run;
}

export const inspectionRoutes: Routes = {
    [`GET ${P}/inspections`]: async ({ at }): Promise<api.InspectionsPage> => ({ inspections: [await view(at.project)] }),
    [`GET ${P}/inspections/:inspection/runs`]: async ({ at, query }) => {
        const { items, next_cursor } = page((await runsIn(at.project)).map((r) => r.view), query);
        return { runs: items, next_cursor } satisfies api.InspectionRunsPage;
    },
    [`POST ${P}/inspections/:inspection/run`]: async ({ at }) => {
        const all = await runsIn(at.project);
        all.unshift(await runAt(at.project!, now(), all[0], USER));
        return all[0]!.view;
    },
    [`GET ${P}/inspection_runs/:run`]: async (c): Promise<api.InspectionRunDetail> => {
        const { view: run } = await runOf(c);
        return { ...run, previous_started_at_ms: (await runsIn(c.at.project)).find((r) => r.view.id === run.previous_run_id)?.view.started_at_ms };
    },
    [`GET ${P}/inspection_runs/:run/results`]: async (c) => {
        const { query } = c;
        const all = (await runOf(c)).results.filter((r) => lets(query, "result", r.result) && lets(query, "check", r.check) && lets(query, "change", r.change) && has(query, r.hostname));
        const { items, next_cursor } = page(all, query);
        return { results: items, next_cursor, hidden_checks: 0 } satisfies api.InspectionResultsPage;
    },
};
