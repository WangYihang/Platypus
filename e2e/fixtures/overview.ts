import type { Page, Route } from "@playwright/test";

import { backendURL } from "./env";
import { fakeProblems } from "./problems";
import { topologyOf } from "./topology";

// A made-up Overview, answered in the browser: the state of a project is
// whatever the test needs. `state` may be changed during the test.

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const HOUR = 60;
const DAY = 24 * HOUR;

const ref = (name: string, minutes: number) => ({ id: `host-${name}`, hostname: name, alias: "", last_seen_at: ago(minutes) });
const oldAgent = (name: string, plugins: string[]) => ({
    host_id: `host-${name}`,
    agent_id: `agent-${name}`,
    hostname: name,
    online: true,
    build_version: "v2.0.0-rc.3",
    legacy_agent: false,
    outdated: true,
    held_back: true,
    blocks: plugins.map((id) => ({ plugin_id: `com.platypus.${id}`, version: "2.0.0", reason: "agent too old" })),
});
const update = (id: string, version: string, behind: number) => ({
    plugin_id: `com.platypus.${id}`,
    publisher_key_id: "9f2c1ab4",
    publisher_status: "marketplace",
    installed: [{ version: "1.1.0", hosts: behind }],
    latest_version: version,
    hosts_behind: behind,
    online_hosts_behind: behind,
    behind_agent_ids: ["agent-web-fra-01", "agent-api-fra-01"],
});

const place = (country: string, city: string, lat: number, lon: number, hosts: number, online = hosts, alerts = 0) => ({
    id: `${country}|${city}|${city}`,
    country,
    country_code: country,
    province: city,
    city,
    precision: "city",
    lat,
    lon,
    hosts,
    online,
    alerts,
});

const HOURLY = [6, 7, 9, 8, 5, 4, 3, 2, 2, 1, 1, 0, 1, 2, 2, 4, 7, 9, 11, 12, 10, 8, 11, 6];

export function busyProject() {
    const event = (name: string, closed: boolean, minutes: number) => ({
        session_id: `s-${name}-${minutes}`,
        host_id: `host-${name}`,
        hostname: name,
        alias: "",
        closed,
        at: ago(minutes),
    });
    const thisHour = Math.floor(Date.now() / 3600_000) * 3600_000;
    return {
        hosts: {
            approved: 18,
            online: 15,
            waiting: 0,
            offline: 3,
            recently_offline: 3,
            recently_offline_days: 7,
            pending: 1,
            recently_offline_hosts: [ref("files-ams-01", 26 * HOUR), ref("cache-fra-01", 2 * HOUR), ref("ci-ams-03", 12)],
            pending_hosts: [ref("edge-sin-03", 12)],
        },
        findings: {
            critical: 2,
            high: 5,
            hosts: 4,
            categories: [
                { category: "ssh", count: 4 },
                { category: "sysctl", count: 2 },
                { category: "cron", count: 1 },
            ],
            scanned_hosts: 18,
        },
        agents: {
            latest_agent_version: "v2.0.0",
            affected_hosts: 2,
            online_affected_hosts: 2,
            held_back_hosts: 2,
            outdated_hosts: 2,
            held_back_plugin_count: 3,
            held_back_plugins: [],
            hosts: [oldAgent("db-fra-01", ["sys-a", "sys-b"]), oldAgent("db-fra-02", ["sys-b", "sys-c"])],
        },
        plugins: [update("sys-net-linux", "1.1.1", 6)],
        places: {
            places: [
                place("DE", "Frankfurt", 50.1, 8.7, 8, 7),
                place("NL", "Amsterdam", 52.4, 4.9, 3, 1),
                place("SG", "Singapore", 1.35, 103.8, 2),
                place("US", "San Jose", 37.3, -121.9, 3),
                place("BR", "São Paulo", -23.5, -46.6, 1),
            ],
            no_address: { hosts: 1, online: 1, alerts: 0 },
            unknown: { hosts: 0, online: 0, alerts: 0 },
            through_others: 0,
            database: true,
        },
        stats: {
            since: ago(DAY),
            total: HOURLY.reduce((a, b) => a + b, 0),
            live: 16,
            hourly: HOURLY.map((count, i) => ({
                start: new Date(thisHour - (HOURLY.length - 1 - i) * 3600_000).toISOString(),
                count,
            })),
            top_hosts: Object.entries({ "web-fra-01": 31, "api-fra-01": 24, "db-fra-01": 18, "web-fra-02": 14, "build-mac-01": 9 }).map(
                ([name, count]) => ({ host_id: `host-${name}`, hostname: name, alias: "", count }),
            ),
            recent: [
                event("web-fra-01", false, 2),
                event("api-fra-01", false, 11),
                event("db-fra-01", true, 24),
                event("web-fra-01", true, 41),
                event("build-mac-01", false, 62),
            ],
        },
    };
}

export type OverviewState = ReturnType<typeof busyProject>;

export function secondPlugin() {
    return update("sys-disk-linux", "2.1.0", 2);
}

// quietProject has nothing to do: two hosts are gone for good, one was
// never scanned.
export function quietProject(): OverviewState {
    const state = busyProject();
    Object.assign(state.hosts, {
        online: 16,
        offline: 2,
        recently_offline: 0,
        pending: 0,
        recently_offline_hosts: [],
        pending_hosts: [],
    });
    Object.assign(state.findings, { critical: 0, high: 0, hosts: 0, categories: [], scanned_hosts: 17 });
    Object.assign(state.agents, { hosts: [] });
    state.plugins = [];
    return state;
}

// emptyProject has no hosts yet.
export function emptyProject(): OverviewState {
    const state = quietProject();
    Object.assign(state.hosts, { approved: 0, online: 0, offline: 0 });
    state.findings.scanned_hosts = 0;
    Object.assign(state.stats, { total: 0, live: 0, top_hosts: [], recent: [] });
    state.stats.hourly.forEach((h) => (h.count = 0));
    return state;
}

type Part = keyof OverviewState;
const PARTS: [RegExp, Part][] = [
    [/\/hosts\/summary$/, "hosts"],
    [/\/hosts\/places$/, "places"],
    [/\/security-findings\/summary$/, "findings"],
    [/\/agent_upgrades\/summary$/, "agents"],
    [/\/plugins\/updates$/, "plugins"],
    [/\/sessions\/stats$/, "stats"],
];

// fakeOverview answers what the Overview asks. `broken` parts fail and
// `slow` ones wait until release(); `asked` is what was requested.
export async function fakeOverview(page: Page, state: OverviewState, options: { broken?: Part[]; slow?: Part[]; version?: string } = {}) {
    const broken = new Set(options.broken);
    const slow = new Set(options.slow);
    const asked: (Part | "topology")[] = [];
    let release = () => {};
    const released = new Promise<void>((resolve) => (release = resolve));
    const reply = (route: Route, body: unknown) =>
        route.fulfill({ contentType: "application/json", body: JSON.stringify(body) });

    await page.route(/\/api\/v1\/projects\/[^/]+\/(hosts|security-findings|agent_upgrades|plugins|sessions)\//, async (route) => {
        const path = new URL(route.request().url()).pathname;
        const part = PARTS.find(([re]) => re.test(path))?.[1];
        if (path.endsWith("/hosts/pending/count")) return reply(route, { pending: state.hosts.pending });
        if (!part) return route.fallback();
        asked.push(part);
        if (broken.has(part)) return route.abort();
        if (slow.has(part)) await released;
        return reply(route, part === "plugins" ? { plugins: state.plugins } : state[part]);
    });
    // The computer that runs the tests may have problems of its own.
    await page.route(/\/api\/v1\/projects\/[^/]+\/problems(\?|$)/, (route) => reply(route, fakeProblems({ empty: true }).list(new URLSearchParams())));
    // Alerts have a fixture and specs of their own.
    await page.route(/\/api\/v1\/projects\/[^/]+\/alerts\/summary$/, (route) => reply(route, { open: 0, by_severity: {}, failing_channels: 0 }));
    await fakeInfo(page, { public_addr: "platypus.example.com:9443", ...(options.version && { version: options.version }) });
    return { asked, broken, release };
}

/** fakeInfo changes what the server says of itself. */
export async function fakeInfo(page: Page, over: { public_addr?: string; version?: string }) {
    await page.route(/\/api\/v1\/info$/, async (route) => {
        // Only the browser knows the name the server has in the images.
        const info = (await (await route.fetch({ url: `${backendURL}/api/v1/info` })).json()) as object;
        return route.fulfill({ json: { ...info, ...over } });
    });
}

/** busyDisplay is a project on the big screen. */
export function busyDisplay() {
    const now = Date.now();
    const use = (average: number, over_80: number, over_90: number, top: Record<string, number>) => ({
        average, over_80, over_90, hosts: 15, top: Object.entries(top).map(([host, percent]) => ({ host, percent })),
    });
    const alert = (severity: string, kind: string, host: string, place: string, minutes: number, more = {}) => ({ severity, kind, host, place, opened_at_ms: now - minutes * 60_000, ...more });
    // A backup that begins 20 minutes ago.
    const cpu = [22, 24, 21, 23, 27, 25, 22, 21, 24, 26, 23, 22, 28, 41, 44, 39, 43, 37, 30, 27];
    return {
        project: "Default", version: "v2.3.0", at_ms: now, names: true, hosts: 18, online: 15,
        places: [
            place("DE", "Frankfurt", 50.1, 8.7, 8, 7, 3),
            place("NL", "Amsterdam", 52.4, 4.9, 4, 2, 2),
            place("SG", "Singapore", 1.35, 103.8, 2),
            place("US", "San Jose", 37.3, -121.9, 3),
            place("BR", "São Paulo", -23.5, -46.6, 1),
        ].map((p) => (p.alerts > 0 ? { ...p, worst_alert: "high" } : p)),
        elsewhere: { hosts: 0, online: 0, alerts: 0 },
        alerts: {
            open: 5, by_severity: { high: 2, medium: 3 },
            worst: [
                alert("high", "service_failed", "db-fra-01", "DE|Frankfurt|Frankfurt", 34),
                alert("high", "backup_problem", "files-ams-01", "NL|Amsterdam|Amsterdam", 6 * HOUR),
                alert("medium", "usage_high", "db-fra-02", "DE|Frankfurt|Frankfurt", 71, { what: "disk", percent: 91 }),
                alert("medium", "host_offline", "ci-ams-03", "NL|Amsterdam|Amsterdam", 12),
                alert("medium", "host_offline", "cache-fra-01", "DE|Frankfurt|Frankfurt", 2 * HOUR),
            ],
        },
        usage: {
            cpu: use(27, 0, 0, { "build-mac-01": 74, "db-fra-01": 61, "web-fra-01": 38, "api-fra-01": 33 }),
            memory: use(48, 1, 0, { "db-fra-01": 83, "db-fra-02": 77, "api-fra-01": 64, "web-fra-01": 52 }),
            disk: use(44, 2, 1, { "db-fra-02": 91, "files-ams-01": 82, "build-mac-01": 63, "web-fra-02": 51 }),
            hour: cpu.map((value, i) => ({ at_ms: now - (cpu.length - i) * 180_000, cpu: value, memory: 47 + (i > 12 ? 1 : 0) })),
        },
    };
}

// fakeTopology answers with eight hosts, two of them behind another one, and
// adds to asked.
export async function fakeTopology(page: Page, asked: string[] = []) {
    const direct = ["web-fra-01", "web-fra-02", "api-fra-01", "db-fra-01", "files-ams-01", "ci-ams-03"];
    const json = topologyOf([
        ...direct.map((name, i) => ({ name, ms: 5 + 20 * i })),
        { name: "edge-sin-01", through: "web-fra-01", ms: 160 },
        { name: "web-sjc-01", through: "web-fra-01", ms: 140 },
    ]);
    await page.route(/\/api\/v1\/projects\/[^/]+\/topology$/, (route) => {
        asked.push("topology");
        return route.fulfill({ json });
    });
}
