import type { Page } from "@playwright/test";

// A made-up set of inspections and runs, answered in the browser. What a
// page changes is kept.

const MIN = 60_000;
const DAY = 24 * 60 * MIN;

const severity = { severity: "medium", max_age_hours: 48 };
const CHECKS = [
    { check: "ssh_logins", ...severity },
    { check: "sudo", ...severity, severity: "high" },
    { check: "containers", ...severity },
    { check: "certificates", ...severity },
    { check: "allowed_ports", ports: ["22", "443", "8000-8100"], max_age_hours: 48 },
    { check: "disk", percent: 90, max_age_hours: 48 },
];

type Counts = Record<string, number>;
const count = (failed: number, warning: number, unknown: number, not_applicable: number, newly_failed: number, fixed: number): Counts => ({
    failed, warning, unknown, not_applicable, newly_failed, fixed,
    passed: 184 - failed - warning - unknown - not_applicable,
});

function run(id: string, ago: number, over: object = {}) {
    const all = [count(9, 4, 3, 6, 2, 1), count(3, 11, 3, 0, 1, 0), count(0, 0, 0, 92, 0, 0), count(2, 5, 7, 0, 0, 3), count(4, 0, 7, 0, 0, 0), count(1, 0, 0, 0, 1, 2)];
    return {
        id,
        inspection_id: "i1",
        name: "Production baseline",
        scope: { tag: "env=prod" },
        state: "finished",
        started_at_ms: Date.now() - ago,
        finished_at_ms: Date.now() - ago + 1400,
        hosts: 184,
        hosts_failed: 14 as number | undefined,
        checks: CHECKS.map((c, i) => ({ ...c, counts: all[i] as Counts | undefined })),
        hidden_checks: 0,
        ...over,
    };
}

function runs() {
    return [
        run("r3", 9 * MIN, { previous_run_id: "r2", previous_started_at_ms: Date.now() - DAY, gone_hosts: ["db-old-01", "db-old-02"], gone_hosts_total: 2, gone_checks: ["hardware"] }),
        run("r2", DAY, { started_by: "u1", started_by_name: "ada", previous_run_id: "r1", previous_started_at_ms: Date.now() - 2 * DAY }),
        run("r1", 2 * DAY, { state: "failed", error: "Given up after an hour: the database is locked", hosts: 120 }),
    ];
}

function inspections() {
    return [
        {
            id: "i1",
            name: "Production baseline",
            checks: CHECKS,
            scope: { tag: "env=prod", not_tag: "inspect=off" } as object,
            schedule: { every: "day", at: "03:30", time_zone: "Europe/Berlin" } as object | undefined,
            next_run_at_ms: (Date.now() + 9 * 60 * MIN) as number | undefined,
            only_new_failures: true,
            last_run: runs()[0] as object | undefined,
        },
        { id: "i2", name: "Certificates", checks: [CHECKS[3]], scope: {}, schedule: undefined, next_run_at_ms: undefined, only_new_failures: false, last_run: undefined },
    ];
}

function results() {
    const result = (hostname: string, check: string, result: string, over: object = {}) => ({
        host_id: hostname === "web-fra-01" ? "host-web" : `host-${hostname}`,
        hostname,
        check,
        result,
        findings: [] as object[],
        findings_total: 0,
        collected_at_ms: Date.now() - 6 * 60 * MIN,
        ...over,
    });
    return [
        result("ad-ams-01", "sudo", "not_applicable", { reason: "Nothing collects this on windows.", reason_text: [{ code: "os_not_collected" }], collected_at_ms: undefined }),
        result("cache-fra-01", "ssh_logins", "unknown", { change: "no_longer_known", previous: "passed", reason: "The data is 9 days old.", reason_text: [{ code: "too_old", values: { hours: "216", limit: "48" } }], collected_at_ms: Date.now() - 9 * DAY }),
        result("db-fra-01", "ssh_logins", "failed", {
            change: "newly_failed",
            previous: "passed",
            findings: [
                { id: "ssh_audit.root_password_login", severity: "critical", title: "Root can log in with a password" },
                { id: "ssh_audit.password_authentication", severity: "medium", title: "Passwords are accepted" },
            ],
            findings_total: 7,
        }),
        result("db-fra-01", "disk", "failed", { change: "newly_failed", previous: "passed", findings: [{ id: "disk", title: "/var/lib/postgresql is 94% full", title_text: [{ code: "mount_full", values: { mount: "/var/lib/postgresql", percent: "94" } }] }], findings_total: 1 }),
        result("web-fra-01", "ssh_logins", "passed", { change: "fixed", previous: "failed" }),
        result("web-fra-01", "allowed_ports", "failed", { change: "still_failing", previous: "failed", findings: [{ id: "9200/tcp", title: "tcp 0.0.0.0:9200, elasticsearch" }], findings_total: 1 }),
        result("web-fra-01", "certificates", "warning", { previous: "warning", findings: [{ id: "network_security.certificate_expires_soon", severity: "low", title: "A certificate expires soon" }], findings_total: 1 }),
    ];
}

/** fakeInspections answers the inspection routes of every project. */
export async function fakeInspections(page: Page, { none = false }: { none?: boolean } = {}) {
    const all = none ? [] : inspections();
    const allRuns = none ? [] : runs();
    const calls: string[] = [];
    const asked: string[] = [];
    await page.route(/\/api\/v1\/projects\/[^/]+\/(inspections|inspection_runs)(\/|\?|$)/, (route) => {
        const request = route.request();
        const url = new URL(request.url());
        const path = url.pathname.replace(/.*\/projects\/[^/]+/, "");
        const method = request.method();
        if (method !== "GET") calls.push(`${method} ${path} ${request.postData()}`);
        const [, kind, id, more, last] = path.split("/");
        if (kind === "inspection_runs" && more === "results") {
            asked.push(url.search);
            if (last === "export") return route.fulfill({ contentType: "text/csv", body: "host,check\n" });
            const only = (name: string, of?: string) => !url.searchParams.has(name) || url.searchParams.get(name)!.split(",").includes(of ?? "");
            const found = results().filter(
                (r) => only("result", r.result) && only("check", r.check) && only("change", (r as { change?: string }).change) && r.hostname.includes(url.searchParams.get("q") ?? ""),
            );
            return route.fulfill({ json: { results: found, hidden_checks: 0 } });
        }
        if (kind === "inspection_runs") return route.fulfill({ json: allRuns.find((r) => r.id === id) });
        const inspection = all.find((i) => i.id === id);
        if (more === "runs") return route.fulfill({ json: { runs: id === "i1" ? allRuns : [] } });
        if (more === "run") {
            const started = run("r4", 0, { state: "running", finished_at_ms: undefined, hosts: 100, hosts_failed: undefined, started_by: "u1", started_by_name: "admin" });
            for (const c of started.checks) c.counts = undefined;
            allRuns.unshift(started);
            inspection!.last_run = started;
            return route.fulfill({ status: 202, json: started });
        }
        if (method === "DELETE") {
            all.splice(all.indexOf(inspection!), 1);
            return route.fulfill({ json: { deleted: true } });
        }
        if (method === "PATCH" || method === "POST") {
            const fields = request.postDataJSON() as { schedule: { every?: string } };
            const saved = { ...(inspection ?? { ...inspections()[1], id: "i3" }), ...fields, schedule: fields.schedule.every ? fields.schedule : undefined };
            if (inspection) Object.assign(inspection, saved);
            else all.push(saved);
            return route.fulfill({ status: inspection ? 200 : 201, json: saved });
        }
        return route.fulfill({ json: { inspections: all } });
    });
    return { calls, asked };
}
