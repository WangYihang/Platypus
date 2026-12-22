import type { Page, Route } from "@playwright/test";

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
    build_version: "2.4.1",
    legacy_agent: false,
    outdated: true,
    held_back: true,
    blocks: plugins.map((id) => ({ plugin_id: `com.platypus.${id}`, version: "2.0.0", reason: "agent too old" })),
});
const update = (id: string, version: string, behind: number) => ({
    plugin_id: `com.platypus.${id}`,
    publisher_key_id: "9f2c1ab4",
    publisher_status: "marketplace",
    installed: [{ version: "1.3.0", hosts: behind }],
    latest_version: version,
    hosts_behind: behind,
    online_hosts_behind: behind,
    behind_agent_ids: ["agent-web-fra-01", "agent-api-fra-01"],
});

const place = (country: string, city: string, lat: number, lon: number, hosts: number, online = hosts) => ({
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
            latest_agent_version: "2.6.0",
            affected_hosts: 2,
            online_affected_hosts: 2,
            held_back_hosts: 2,
            outdated_hosts: 2,
            held_back_plugin_count: 3,
            held_back_plugins: [],
            hosts: [oldAgent("db-fra-01", ["sys-a", "sys-b"]), oldAgent("db-fra-02", ["sys-b", "sys-c"])],
        },
        plugins: [update("sys-net-linux", "1.4.0", 6)],
        places: {
            places: [
                place("DE", "Frankfurt", 50.1, 8.7, 8, 7),
                place("NL", "Amsterdam", 52.4, 4.9, 3, 1),
                place("SG", "Singapore", 1.35, 103.8, 2),
                place("US", "San Jose", 37.3, -121.9, 3),
                place("BR", "São Paulo", -23.5, -46.6, 1),
            ],
            no_address: { hosts: 1, online: 1 },
            unknown: { hosts: 0, online: 0 },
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
export async function fakeOverview(page: Page, state: OverviewState, options: { broken?: Part[]; slow?: Part[] } = {}) {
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
    // Alerts have a fixture and specs of their own.
    await page.route(/\/api\/v1\/projects\/[^/]+\/alerts\/summary$/, (route) => reply(route, { open: 0, by_severity: {}, failing_channels: 0 }));
    await page.route(/\/api\/v1\/info$/, async (route) => {
        const info = (await (await route.fetch()).json()) as object;
        return reply(route, { ...info, public_addr: "hub.example.com:7332" });
    });
    return { asked, broken, release };
}

// fakeTopology answers with eight hosts in a mesh, and adds to asked.
export async function fakeTopology(page: Page, asked: string[] = []) {
    const names = ["web-fra-01", "web-fra-02", "api-fra-01", "db-fra-01", "files-ams-01", "ci-ams-03", "edge-sin-01", "web-sjc-01"];
    const link = (a: string, b: string, ms: number) => ({
        a,
        b,
        up: true,
        rtt_ns: ms * 1e6,
        bytes_in: 0,
        bytes_out: 0,
        msgs_in: 0,
        msgs_out: 0,
    });
    const json = {
        generated_at: ago(0),
        project_id: "p",
        mesh_enabled: true,
        machines: names.map((hostname) => ({
            host_id: `host-${hostname}`,
            project_id: "p",
            hostname,
            os: "linux",
            fingerprint: hostname,
            first_seen_at: ago(DAY),
            last_seen_at: ago(0),
            sessions: [{ id: `s-${hostname}`, user: "root", connected_at: ago(HOUR), active: true }],
        })),
        mesh_nodes: [
            { node_id: "server", kind: "self" },
            ...names.map((n) => ({ node_id: `n-${n}`, kind: "agent", host_id: `host-${n}` })),
        ],
        links: [
            ...names.slice(0, 6).map((n, i) => link("server", `n-${n}`, 5 + 20 * i)),
            link("n-web-fra-01", "n-edge-sin-01", 160),
            link("n-web-fra-01", "n-web-sjc-01", 140),
        ],
    };
    await page.route(/\/api\/v1\/projects\/[^/]+\/topology$/, (route) => {
        asked.push("topology");
        return route.fulfill({ json });
    });
}
