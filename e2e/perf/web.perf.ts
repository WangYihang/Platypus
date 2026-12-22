import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { type Page, type WebSocketRoute, expect, test } from "@playwright/test";

import { fillLogin } from "../fixtures/auth";
import { BASELINE_HOST_ID, backendURL } from "../fixtures/env";
import { fakeFleet } from "../fixtures/fleet";
import { busyProject, fakeOverview } from "../fixtures/overview";
import { longest, openProbe, report, round, slowest } from "./probe";

const HOSTS = 1000;
const ROWS = 5000;
/** Rows the host list loads at a time. */
const PAGE = 100;
const PROJECT = "/projects/default";
/** The server says at most this often that a project's hosts changed. */
const NOTIFY_MS = 3000;

async function login(page: Page) {
    await page.goto("/login");
    await fillLogin(page, undefined, undefined, backendURL);
    await expect(page).toHaveURL(/\/projects/);
}

/** Waits until selector shows, and says when that was, in ms since the page began to load. */
const shownAt = async (page: Page, selector: string) => {
    const at = await page.waitForFunction(
        (s) => ([...document.querySelectorAll(s)].some((e) => e.getClientRects().length > 0) ? performance.now() : 0),
        selector,
        { polling: "raf", timeout: 120_000 },
    );
    return at.jsonValue();
};

/** Runs act and says how long selector took to show after it. */
async function after(page: Page, act: () => Promise<unknown>, selector: string) {
    const from = await page.evaluate(() => performance.now());
    await act();
    return Math.round((await shownAt(page, selector)) - from);
}

const MAP = "[aria-label^='Map of the hosts'] canvas";
const GRAPH = "[aria-label^='Topology of'] canvas";
/** How long a page may answer nothing before the measurement gives up. */
const FROZEN_MS = 60_000;

// A frozen page does not end Playwright's own waiting.
const within = <T,>(ms: number, work: Promise<T>) =>
    Promise.race([work, new Promise<never>((_, no) => setTimeout(() => no(new Error("frozen")), ms))]);

const row = (id: string, n = 1) => `[data-testid="${id}-table"] tbody tr:nth-child(${n}) a`;

test("first load on a slow line", async ({ page }) => {
    const probe = await openProbe(page);
    // The answers come from the server, over the same slow line.
    const pages: [string, string, string][] = [
        ["Log in", "/login", "input[type=password]"],
        ["Overview", PROJECT, "[data-testid=overview-hosts-switch]"],
        ["Host list", `${PROJECT}/hosts`, row("hosts")],
        ["One host", `${PROJECT}/hosts/${BASELINE_HOST_ID}/info`, "main dl, main table"],
        ["Files of a host", `${PROJECT}/hosts/${BASELINE_HOST_ID}/files`, "[data-testid=file-list] tr, main table tbody tr"],
        ["Alerts", `${PROJECT}/alerts`, "[data-testid=alerts-table]"],
    ];
    await probe.slowLine();
    await probe.slowMachine();
    const rows = [];
    for (const [name, url, usable] of pages) {
        const visit = async () => {
            await page.goto(url, { waitUntil: "commit" });
            const at = await shownAt(page, usable);
            const sent = await page.evaluate(() => {
                const all = performance.getEntriesByType("resource") as PerformanceResourceTiming[];
                const kB = (list: PerformanceResourceTiming[]) => Math.round(list.reduce((n, r) => n + r.transferSize, 0) / 1000);
                const code = all.filter((r) => /\.(js|css)$/.test(new URL(r.name).pathname));
                return { code: kB(code), all: kB(all), requests: all.length };
            });
            return { at, sent, blocked: longest(await probe.counters()) };
        };
        await probe.cdp.send("Network.clearBrowserCache");
        const first = await visit();
        const again = await visit();
        rows.push({
            Page: name,
            "First visit (s)": round(first.at / 1000),
            "Again (s)": round(again.at / 1000),
            "Code sent (kB)": first.sent.code,
            "All sent (kB)": first.sent.all,
            Requests: first.sent.requests,
            "Longest task (ms)": first.blocked,
        });
        if (name === "Log in") {
            await fillLogin(page, undefined, undefined, backendURL);
            await expect(page).toHaveURL(/\/projects/, { timeout: 60_000 });
        }
    }
    report("load", "First load: Fast 3G, processor 4x slower", rows);
});

// With the real agent, whose machine is this one.
test("terminal and files on a slow line", async ({ page }) => {
    const dir = mkdtempSync(path.join(os.tmpdir(), "platypus-perf-"));
    writeFileSync(path.join(dir, "notes.txt"), "a line of text\n".repeat(20_000));
    const probe = await openProbe(page);
    await login(page);
    await page.goto(`${PROJECT}/hosts/${BASELINE_HOST_ID}/files`, { waitUntil: "commit" });
    await page.getByRole("button", { name: "Edit path" }).click();
    await page.getByLabel("Go to path").fill(dir);
    await page.getByLabel("Go to path").press("Enter");
    const file = page.getByText("notes.txt", { exact: true });
    await file.waitFor();
    await probe.slowLine();
    await probe.slowMachine();
    const rows: Record<string, string | number>[] = [];
    const add = (Step: string, ms: number) => rows.push({ Step, "Until shown (s)": round(ms / 1000) });
    const text = () => page.locator(".cm-line").filter({ hasText: "a line of text" }).first();
    const timed = async (act: () => Promise<unknown>, shown: () => Promise<unknown>) => {
        const from = Date.now();
        await act();
        await shown();
        return Date.now() - from;
    };
    try {
        add("Open a file of 300 kB, first time", await timed(() => file.dblclick(), () => text().waitFor()));
        await page.goto(`${PROJECT}/hosts/${BASELINE_HOST_ID}/info`, { waitUntil: "commit" });
        const open = page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true });
        await expect(open).toBeEnabled();
        await page.waitForTimeout(3000);
        const shell = page.locator(".xterm-rows").first();
        add("Open a terminal, first time", await timed(() => open.click(), () => expect(shell).toContainText(/[$#%>]/)));
        await page.waitForTimeout(1000);
        add("A command and its answer", await timed(() => page.keyboard.type("echo $((40+2))x\n", { delay: 0 }), () => expect(shell).toContainText("42x")));
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
    report("terminal", "Terminal and files: Fast 3G, processor 4x slower", rows);
});

test(`host list with ${HOSTS} hosts`, async ({ page }) => {
    const probe = await openProbe(page);
    await fakeFleet(page, { more: HOSTS - 3 });
    await login(page);
    await probe.slowMachine();
    const rows: Record<string, string | number>[] = [];
    const add = async (Step: string, ms: number) => {
        const c = await probe.counters();
        const nodes = await page.evaluate(() => document.querySelectorAll("*").length);
        rows.push({ Step, "Until shown (ms)": ms, "Slowest input (ms)": slowest(c), "Longest task (ms)": longest(c), Renders: c.commits, Elements: nodes });
        await probe.reset();
    };
    await page.goto(`${PROJECT}/hosts`, { waitUntil: "commit" });
    await add("Open", Math.round(await shownAt(page, row("hosts"))));

    const more = page.getByRole("button", { name: /^Load more/ });
    const loadTo = async (from: number, to: number) => {
        let last = 0;
        for (let n = from; n < to; n += PAGE) last = await after(page, () => more.click(), row("hosts", n + 1));
        return last;
    };
    await add("Load the 2nd page", await loadTo(PAGE, 2 * PAGE));
    await loadTo(2 * PAGE, HOSTS - PAGE);
    await probe.reset();
    await add(`Load the 10th page`, await loadTo(HOSTS - PAGE, HOSTS));

    const box = page.getByLabel("Select node-010");
    await add("Select a host, 1,000 shown", await after(page, () => box.click(), "[data-testid=selection-bar]"));
    await add("Take it back", await after(page, () => box.click(), "[data-testid=hosts-table] input"));

    const search = page.getByPlaceholder("Search name, OS or IP");
    const none = "[data-testid=hosts-table] tbody:not(:has(tr:nth-child(2)))";
    await add("Search, 1,000 shown", await after(page, () => search.pressSequentially("node-777"), none));
    report("hosts", `Host list with ${HOSTS} hosts, processor 4x slower`, rows);
});

// A mesh in which every host has a link to the server, and one in ten a
// link to another host.
function topology(hosts: number) {
    const at = new Date().toISOString();
    const link = (a: string, b: string) => ({ a, b, up: true, rtt_ns: 2e7, bytes_in: 0, bytes_out: 0, msgs_in: 0, msgs_out: 0 });
    const n = Array.from({ length: hosts }, (_, i) => i);
    return {
        generated_at: at,
        project_id: "p",
        mesh_enabled: true,
        machines: n.map((i) => ({
            host_id: `host-node-${i}`,
            project_id: "p",
            hostname: `node-${String(i).padStart(4, "0")}`,
            os: "linux",
            fingerprint: `f${i}`,
            first_seen_at: at,
            last_seen_at: at,
            sessions: [{ id: `s-${i}`, user: "root", connected_at: at, active: true }],
        })),
        mesh_nodes: [{ node_id: "server", kind: "self" }, ...n.map((i) => ({ node_id: `n-${i}`, kind: "agent", host_id: `host-node-${i}` }))],
        links: [...n.map((i) => link("server", `n-${i}`)), ...n.filter((i) => i % 10 === 1).map((i) => link(`n-${i - 1}`, `n-${i}`))],
    };
}

// The Overview of a project with HOSTS hosts in as many places as a large
// fleet may have.
async function largeOverview(page: Page) {
    const show = { hosts: 100 };
    const state = busyProject();
    Object.assign(state.hosts, { approved: HOSTS, online: HOSTS });
    const [one] = state.places.places;
    state.places.places = Array.from({ length: 150 }, (_, i) => ({
        ...one,
        id: `place-${i}`,
        city: `City ${i}`,
        lat: ((i * 37) % 120) - 50,
        lon: ((i * 71) % 340) - 170,
        hosts: 1 + (i % 13),
        online: 1 + (i % 13),
    }));
    await fakeOverview(page, state);
    await page.route(/\/api\/v1\/projects\/[^/]+\/topology$/, (r) => r.fulfill({ json: topology(show.hosts) }));
    return show;
}

test("Overview with map and topology", async ({ page }) => {
    const probe = await openProbe(page);
    const show = await largeOverview(page);
    await login(page);
    const rows: Record<string, string | number>[] = [];
    const add = async (Step: string, ms: number) => {
        await page.waitForTimeout(500);
        rows.push({ Step, "Until shown (ms)": ms, "Longest task (ms)": longest(await probe.counters()) });
    };
    await probe.slowMachine();
    await page.goto(PROJECT, { waitUntil: "commit" });
    await add("Map of 150 places", Math.round(await shownAt(page, MAP)));
    for (const hosts of [50, 100, 300, HOSTS]) {
        show.hosts = hosts;
        await page.goto(PROJECT, { waitUntil: "commit" });
        await shownAt(page, MAP);
        await probe.reset();
        const tab = page.getByTestId("overview-hosts-switch").getByText("Topology");
        const from = Date.now();
        const Step = `Topology of ${hosts} hosts`;
        try {
            await add(Step, await within(FROZEN_MS, after(page, () => tab.click(), GRAPH)));
        } catch {
            // The page answers nothing until its layout is done.
            rows.push({ Step, "Until shown (ms)": `over ${FROZEN_MS}` });
            break;
        }
        // The browser slows the page only, not the worker that arranges them.
        await expect(page.getByText(/^Arranging/)).toHaveCount(0, { timeout: FROZEN_MS });
        Object.assign(rows.at(-1)!, { "Arranged (ms, worker not slowed)": Date.now() - from });
        await page.getByTestId("overview-hosts-switch").getByText("Map").click();
    }
    report("overview", "Overview, processor 4x slower", rows);
});

test(`table of ${ROWS} rows`, async ({ page }) => {
    const probe = await openProbe(page);
    await fakeFleet(page);
    const sessions = Array.from({ length: ROWS }, (_, i) => ({
        id: `session-${String(i).padStart(5, "0")}`,
        project_id: "p",
        host_id: "host-web",
        ingress_addr: "hub.example.com:7332",
        user: i % 5 ? "root" : "deploy",
        remote_addr: `192.0.2.${i % 250}:${40000 + i}`,
        version: "2.6.0",
        connected_at: new Date(Date.now() - i * 60_000).toISOString(),
        disconnected_at: new Date(Date.now() - i * 60_000 + 30_000).toISOString(),
    }));
    await page.route(/\/api\/v1\/.*\/hosts\/host-web\/sessions/, (r) => r.fulfill({ json: { sessions } }));
    await login(page);
    await probe.slowMachine();
    await page.goto(`${PROJECT}/hosts/host-web/sessions`, { waitUntil: "commit" });
    const cells = "[data-testid=host-sessions-table] tbody tr";
    const rows: Record<string, string | number>[] = [];
    const add = async (Step: string, ms: number) => {
        await page.waitForTimeout(300);
        const c = await probe.counters();
        rows.push({ Step, "Until shown (ms)": ms, "Slowest input (ms)": slowest(c), "Longest task (ms)": longest(c), Renders: c.commits });
        await probe.reset();
    };
    await add("Open", Math.round(await shownAt(page, `${cells}:nth-child(50) td`)));
    const table = page.getByTestId("host-sessions-table");
    await add("Sort", await after(page, () => table.locator("thead button").first().click(), "th[aria-sort=ascending], th[aria-sort=descending]"));
    await add("Search, 5 keys", await after(page, () => table.getByRole("searchbox").or(table.locator("input[type=text], input:not([type])")).first().pressSequentially("04999"), `${cells}:only-child`));
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.press("Delete");
    await page.waitForTimeout(1500);
    await probe.reset();
    const more = table.getByRole("button", { name: /^Show more/ });
    await add("Show more, to 200", await after(page, () => more.click(), `${cells}:nth-child(200)`));
    for (let n = 300; n < 2000; n += 100) await after(page, () => more.click(), `${cells}:nth-child(${n})`);
    await probe.reset();
    await add("Show more, to 2,000", await after(page, () => more.click(), `${cells}:nth-child(2000)`));
    report("table", `Table of ${ROWS} rows, processor 4x slower`, rows);
});

/** The page's socket for events, and the requests it makes from here on. */
async function events(page: Page) {
    let socket: WebSocketRoute | undefined;
    await page.routeWebSocket(/\/notify/, (ws) => void (socket = ws));
    const asked: string[] = [];
    page.on("request", (r) => {
        const { pathname } = new URL(r.url());
        if (pathname.startsWith("/api/")) asked.push(pathname.replace(/\/projects\/[^/]+/, "").replace("/api/v1", ""));
    });
    return {
        asked,
        ready: () => expect.poll(() => !!socket, { timeout: 30_000 }).toBe(true),
        send: (type: string, data: object) => socket!.send(JSON.stringify({ type, data })),
    };
}

const projectID = () => (JSON.parse(process.env.PLATYPUS_E2E_PROJECTS!) as { slug: string; id: string }[]).find((p) => p.slug === "default")!.id;

const counted = (asked: readonly string[]) => {
    const by = new Map<string, number>();
    for (const a of asked) by.set(a, (by.get(a) ?? 0) + 1);
    return [...by].sort((a, b) => b[1] - a[1]);
};

const LIVE: [string, string, string, number][] = [
    ["Host list, 1 page", `${PROJECT}/hosts`, row("hosts"), 1],
    ["Host list, 10 pages", `${PROJECT}/hosts`, row("hosts"), 10],
    ["Overview, map", PROJECT, MAP, 1],
    ["Topology", `${PROJECT}/hosts/topology`, GRAPH, 1],
    ["One host", `${PROJECT}/hosts/host-web/info`, "main dl", 1],
    ["Alerts", `${PROJECT}/alerts`, "[data-testid=alerts-table]", 1],
];

// As after a restart of the server: for a minute it says every 3 s that the
// hosts changed, and once of each of them that it is online.
test(`${HOSTS} hosts come back within a minute`, async ({ page }) => {
    const probe = await openProbe(page);
    await fakeFleet(page, { more: HOSTS - 3 });
    await largeOverview(page);
    // What the overview answers with is for the overview; the list keeps its own.
    const live = await events(page);
    await login(page);
    const rows = [];
    const details: Record<string, [string, number][]> = {};
    for (const [name, url, usable, pages] of LIVE) {
        await probe.slowMachine(false);
        await page.goto(url, { waitUntil: "commit" });
        await shownAt(page, usable);
        for (let n = 1; n < pages; n++) await after(page, () => page.getByRole("button", { name: /^Load more/ }).click(), row("hosts", n * PAGE + 1));
        await live.ready();
        await page.waitForTimeout(2000);
        await probe.slowMachine();
        await probe.reset();
        live.asked.length = 0;
        const before = await probe.busy();
        const rounds = 60_000 / NOTIFY_MS;
        for (let i = 0; i < rounds; i++) {
            live.send("hosts.changed", { project_id: projectID() });
            for (let h = 0; h < HOSTS / rounds; h++) live.send("host.online", { project_id: projectID(), host_id: `host-node-${i * 50 + h}`, hostname: "node" });
            await page.waitForTimeout(NOTIFY_MS);
        }
        const c = await probe.counters();
        rows.push({
            Page: name,
            "Requests in 60 s": live.asked.length,
            "Per event": round(live.asked.length / rounds),
            Renders: c.commits,
            "Processor (s)": round((await probe.busy()) - before),
            "Longest task (ms)": longest(c),
        });
        details[name] = counted(live.asked);
    }
    report("events", `${HOSTS} hosts come back within a minute, processor 4x slower`, rows);
    report(
        "events-requests",
        "What was asked for",
        Object.entries(details).map(([Page, by]) => ({ Page, Requests: by.map(([p, n]) => `${n}x ${p}`).join(", ") })),
    );
});

// An hour of events in the time the page needs to work through them: a
// change of the hosts every 3 s is the most the server sends.
test("memory after an hour", async ({ page }) => {
    const probe = await openProbe(page);
    await fakeFleet(page, { more: HOSTS - 3 });
    await largeOverview(page);
    const live = await events(page);
    await login(page);
    const rows: Record<string, string | number>[] = [];
    const add = async (After: string) => {
        await page.waitForTimeout(1000);
        const m = await probe.memory();
        rows.push({ After, "Heap (MB)": m.heapMB, "DOM nodes": m.nodes, Listeners: m.listeners });
    };
    await page.goto(`${PROJECT}/hosts`, { waitUntil: "commit" });
    await shownAt(page, row("hosts"));
    await live.ready();
    await add("the host list opened");
    for (const part of [20, 40, 60]) {
        for (let i = 0; i < 400; i++) {
            live.send("hosts.changed", { project_id: projectID() });
            live.send("host.online", { project_id: projectID(), host_id: `host-node-${i}`, hostname: "node" });
            await page.waitForTimeout(100);
        }
        await add(`${part} min of events`);
    }
    // Then to and fro between pages, as over a day.
    const nav = page.locator("nav, header");
    const go = async (name: RegExp, usable: string) => {
        await nav.getByRole("link", { name }).first().click();
        await shownAt(page, usable);
    };
    for (const part of [25, 50]) {
        for (let i = 0; i < 25; i++) {
            await go(/^Overview/, MAP);
            await go(/^Hosts/, row("hosts"));
        }
        await add(`${part} times to the Overview and back`);
    }
    report("memory", "Memory", rows);
});
