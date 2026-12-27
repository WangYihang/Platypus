import { stopClock } from "./clock";

import type { Locator, Page } from "@playwright/test";
import { mkdirSync } from "node:fs";
import * as path from "node:path";
import sharp from "sharp";

import { fakeAlerts } from "../fixtures/alerts";
import { loginWithForm } from "../fixtures/auth";
import { dragOver } from "../fixtures/drag";
import { SCREENSHOT_DIR, ZH_SCREENSHOT_DIR } from "../fixtures/env";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/inventory";
import { busyDisplay, busyProject, fakeInfo, fakeOverview } from "../fixtures/overview";
import { SAVED, fakeRecordings, playAt } from "../fixtures/recordings";
import { fakeTasks } from "../fixtures/tasks";
import { slowTopology } from "../fixtures/topology";
import { fakeTransfers } from "../fixtures/transfers";

// The images the docs embed, one test each, in English and in Chinese. What they show is made up: never
// open a page here whose data the fixtures do not answer, as it would show the
// machine this runs on.

// The status bar shows it: the release that the images are for.
const VERSION = "v2.9.0";
const PROJECT = "/projects/default";
const HOST = `${PROJECT}/hosts/host-web`;

test.beforeEach(async ({ page }) => {
    await stopClock(page);
    // The name is of the images only: the server does not know it, and would ask whether its address has changed.
    await page.addInitScript(() => localStorage.setItem("platypus.pref.ui.otherServerAddresses", '["platypus.example.com:443"]'));
    await fakeFleet(page, { project: true });
    await loginWithForm(page, "https://platypus.example.com");
    await fakeInfo(page, { version: VERSION });
    // The server of the tests checks the machine it runs on.
    await page.route("**/api/v1/admin/checks", (route) => route.fulfill({ json: { checks: [], problems: 0, unknown: 0 } }));
});

// shoot waits for `content` and for everything still loading around it.
async function shoot(page: Page, name: string, ...content: Locator[]) {
    for (const c of content) await expect(c).toBeVisible();
    await expect(page.getByTestId("status-bar")).toContainText("Connected to");
    await inBothLanguages(page, name);
}

async function inBothLanguages(page: Page, name: string) {
    await page.waitForLoadState("networkidle");
    await picture(page, path.join(SCREENSHOT_DIR, `${name}.webp`));
    await speak(page, "zh-CN");
    await picture(page, path.join(ZH_SCREENSHOT_DIR, `${name}.webp`));
    await speak(page, "en-US");
}

// speak changes the language of the page as it stands, with everything the
// test opened on it, so a test finds its way in English only.
async function speak(page: Page, language: "en-US" | "zh-CN") {
    await page.evaluate(async (to) => {
        const i18n = "/src/i18n/index.ts"; // vite's dev server has it by this name
        await ((await import(i18n)) as { setLanguage(l: string): Promise<void> }).setLanguage(to);
    }, language);
    await expect(page.locator("html")).toHaveAttribute("lang", language === "en-US" ? "en" : language);
    await page.waitForLoadState("networkidle");
}

async function picture(page: Page, file: string) {
    await expect(page.locator("[data-slot=skeleton]")).toHaveCount(0);
    await page.evaluate(() => document.fonts.ready);
    const png = await page.screenshot({
        animations: "disabled",
        // The button of the TanStack devtools, in dev builds only, and the
        // server's answer time, which is another one every time.
        style: `.tsqd-parent-container, [data-testid=status-bar] > [title] { display: none }`,
    });
    // Without loss, and a third of the PNG.
    mkdirSync(path.dirname(file), { recursive: true });
    await sharp(png).webp({ lossless: true, effort: 6 }).toFile(file);
}

test("project overview", async ({ page }) => {
    await fakeOverview(page, busyProject(), { version: VERSION });
    await page.goto(`${PROJECT}/overview`);
    await expect(page.getByTestId("attention-checking")).toHaveCount(0);
    await shoot(
        page,
        "project-overview",
        page.getByText("2 critical and 5 high security findings"),
        page.getByRole("region", { name: "Recent activity" }).getByText("web-fra-01").first(),
    );
});

test("big screen", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 810 }); // as a display is
    await page.emulateMedia({ reducedMotion: "reduce" }); // the line of the turns stands still
    await page.route(/\/api\/v1\/projects\/[^/]+\/display$/, (route) => route.fulfill({ json: busyDisplay() }));
    await page.goto(`${PROJECT}/screen`);
    await expect(page.getByText("Amsterdam").first()).toBeVisible();
    await inBothLanguages(page, "big-screen-map");
    await page.keyboard.press("ArrowLeft");
    await expect(page.getByText("build-mac-01").first()).toBeVisible();
    await inBothLanguages(page, "big-screen-usage");
});

test("hosts list", async ({ page }) => {
    await page.goto(`${PROJECT}/hosts?status=online&tag=env%3Dprod`);
    await shoot(page, "hosts-list", page.getByTestId("hosts-table").getByRole("link", { name: "web-fra-01" }));
});

test("hosts map", async ({ page }) => {
    await fakeOverview(page, busyProject(), { version: VERSION });
    await page.goto(`${PROJECT}/hosts/map`);
    await shoot(page, "hosts-map", page.getByRole("group", { name: /^Map of the hosts/ }).getByRole("button", { name: /^Singapore/ }));
});

test("hosts globe", async ({ page }) => {
    await page.emulateMedia({ reducedMotion: "reduce" }); // or it turns
    await fakeOverview(page, busyProject(), { version: VERSION });
    await page.goto(`${PROJECT}/hosts/map`);
    await page.getByText("Globe", { exact: true }).click();
    await shoot(page, "hosts-globe", page.getByRole("group", { name: /^Map of the hosts/ }).getByRole("button", { name: /^Frankfurt/ }));
});

test("host terminal", async ({ page }) => {
    const prompt = "\x1b[32mroot@web-fra-01\x1b[0m:\x1b[34m~\x1b[0m# ";
    const output = [
        `${prompt}uptime -p`,
        "up 5 weeks, 6 days, 6 hours",
        `${prompt}df -h /var`,
        "Filesystem      Size  Used Avail Use% Mounted on",
        "/dev/vda2       200G  168G   32G  84% /var",
        `${prompt}systemctl is-active nginx`,
        "active",
        prompt,
    ].join("\r\n");
    // Frames of the server start with their kind: 4 the shell, 0 its output.
    await page.routeWebSocket(/\/terminal\/ws/, (ws) => {
        let started = false;
        ws.onMessage(() => {
            if (started) return;
            started = true;
            ws.send(Buffer.from("4bash"));
            ws.send(Buffer.from(`0${output}`));
        });
    });
    await page.goto(`${HOST}/network`);
    await page.getByRole("button", { name: "Open terminal", exact: true }).click();
    await shoot(page, "host-terminal", page.getByText("systemctl is-active nginx").first());
});

test("files over a terminal", async ({ page }) => {
    await page.routeWebSocket(/\/terminal\/ws/, (ws) => {
        let started = false;
        ws.onMessage(() => {
            if (started) return;
            started = true;
            ws.send(Buffer.from("4bash"));
            ws.send(Buffer.from('7{"id":"t1"}'));
            ws.send(Buffer.from("0\x1b[32mdeploy@web-fra-01\x1b[0m:\x1b[34m/srv/shop\x1b[0m$ "));
        });
    });
    await page.routeWebSocket(/\/owner\/ws/, () => {}); // nobody looks on
    const place = { agent_id: "host-web", os: "linux", sure: true, folder: "/srv/shop", user: "deploy", drop_ticket: "" };
    await page.route("**/shared/t1/drop", (r) => r.fulfill({ json: place }));
    await page.goto(`${HOST}/network`);
    await page.getByRole("button", { name: "Open terminal", exact: true }).click();
    await expect(page.locator(".xterm-rows")).toContainText("deploy@");
    await dragOver(page.locator(".xterm-screen"), [path.join(SCREENSHOT_DIR, "hosts-list.webp")]);
    await shoot(page, "drop-terminal", page.getByText("The files will belong to deploy"));
});

test("host info", async ({ page }) => {
    await page.goto(`${HOST}/info`);
    await shoot(page, "host-info", page.getByText("/var is the fullest mount"), page.getByText("Drain it there"));
});

test("host timeline", async ({ page }) => {
    // Room from the first row to the open one.
    await page.setViewportSize({ width: page.viewportSize()!.width, height: 1300 });
    await page.goto(`${HOST}/timeline?failed=1`);
    const view = page.getByTestId("host-view-body-timeline");
    await view.getByText("19 failed logins").click();
    await shoot(page, "host-timeline", view.getByText("root and 2 more"));
});

test("host usage", async ({ page }) => {
    await page.goto(`${HOST}/usage`);
    await shoot(page, "host-usage", page.getByRole("figure", { name: /^Disks/ }), page.getByText(/^Less full: \/home/));
});

test("host network", async ({ page }) => {
    await page.goto(`${HOST}/network`);
    await shoot(page, "host-network", page.getByRole("link", { name: "nginx.service" }).first());
});

test("host SSH", async ({ page }) => {
    await page.goto(`${HOST}/ssh`);
    await shoot(page, "host-ssh", page.getByText("Root can log in with a password"));
});

test("host logins", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 1300 }); // down to the timeline
    await page.goto(`${HOST}/logins`);
    await shoot(page, "host-logins", page.getByText("/usr/bin/systemctl restart nginx"));
});

test("tasks", async ({ page }) => {
    await fakeTasks(page, { single: true });
    await page.setViewportSize({ width: 1440, height: 760 });
    await page.goto(`${PROJECT}/activity/tasks`);
    await shoot(page, "tasks", page.getByTestId("tasks-table").getByText("db-fra-01: Running"));
});

test("topology with a slow line", async ({ page }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    const { now, history } = slowTopology();
    await page.route(/\/api\/v1\/projects\/[^/]+\/topology$/, (route) => route.fulfill({ json: now }));
    await page.route(/\/api\/v1\/projects\/[^/]+\/topology\/history/, (route) => route.fulfill({ json: history }));
    // The hosts of the topology, not those of the list.
    const hosts = { approved: 9, online: 8, waiting: 0, offline: 1, recently_offline: 1, recently_offline_days: 7, pending: 1, recently_offline_hosts: [], pending_hosts: [] };
    await page.route(/\/api\/v1\/projects\/[^/]+\/hosts\/summary$/, (route) => route.fulfill({ json: hosts }));
    await page.goto(`${PROJECT}/hosts/topology`);
    await shoot(page, "topology-slow", page.getByText(/^The connection of gw-sin-01 has become slow/));
});

test("bulk task", async ({ page }) => {
    await fakeTasks(page);
    await page.goto(`${PROJECT}/activity/tasks/task-command`);
    await shoot(page, "bulk-task", page.getByTestId("task-hosts-table").getByRole("link", { name: "web-fra-01" }));
});

test("desktop recording", async ({ page }) => {
    await fakeRecordings(page);
    await page.goto(`${PROJECT}/activity/recordings`);
    await page.getByRole("row", { name: /metrics-fra-01/ }).getByRole("button", { name: "Preview" }).click();
    await playAt(page, SAVED);
    await shoot(page, "desktop-recording", page.getByTestId("pointer-mark"), page.getByTestId("key-strip").getByText("Ctrl+S"));
});

test("host environment", async ({ page, inventory }) => {
    await inventory.fake();
    await page.setViewportSize({ width: 1440, height: 1300 }); // down to the variables
    await page.goto(`${HOST}/environment`);
    await page.getByRole("row", { name: /gunicorn/ }).getByRole("button", { name: "Details" }).click();
    await shoot(page, "host-environment", page.getByText("SENTRY_RELEASE"));
});

test("host history", async ({ page, inventory }) => {
    await inventory.fake();
    await page.goto(`${HOST}/history`);
    await shoot(page, "host-history", page.getByText("sudo systemctl restart shop"));
});

test("alert channels", async ({ page }) => {
    await fakeAlerts(page);
    await page.goto(`${PROJECT}/alerts/channels`);
    await shoot(page, "alert-channels", page.getByText("tickets.example.com:8443"));
    await page.setViewportSize({ width: 390, height: 844 });
    await shoot(page, "alert-channels-phone", page.getByText("tickets.example.com:8443"));
});

test("alert mutes", async ({ page }) => {
    await fakeAlerts(page, { mutes: ["New memory", "Power test in the data center", "Rebuilding the index"] });
    await page.setViewportSize({ width: 1440, height: 640 });
    await page.goto(`${PROJECT}/alerts/mutes`);
    await shoot(page, "alert-mutes", page.getByText("Rebuilding the index"));
});

test("transfers", async ({ page }) => {
    await fakeTransfers(page);
    await page.goto(`${PROJECT}/activity/transfers`);
    await shoot(page, "transfers", page.getByRole("button", { name: "Choose file" }), page.getByText("Waiting for its owner"));
});

test("port forwarding", async ({ page }) => {
    const opened = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
    const tunnel = (id: string, username: string, mode: string, minutes: number) =>
        ({ id, host_id: "host-web", hostname: "web-fra-01", user_id: id, username, mode, started_at: opened(minutes) });
    const targets = [
        { target: "10.0.3.0/24:443,8000-8100", metadata: false },
        { target: "db.internal:5432", metadata: false },
        { target: "0.0.0.0/0:443", metadata: true },
    ];
    await page.route("**/tunnel_policy", (r) => r.fulfill({ json: { server_enabled: true, enabled: true, targets } }));
    await page.route("**/tunnels", (r) =>
        r.request().method() === "POST"
            ? r.fulfill({ status: 201, json: { id: "9a3f6af4-8812-48e9-857a-24584357c095", code: "HGTCXHCEPM3FDTWO6B5M6F5ON6", expires_at: opened(-1) } })
            : r.fulfill({ json: { tunnels: [tunnel("t1", "vera", "ports", 66), tunnel("t2", "omar", "socks", 4)] } }),
    );
    await page.route("**/account/mcp", (r) => r.fulfill({ json: { url: "https://platypus.example.com" } }));

    await page.setViewportSize({ width: 1440, height: 1180 });
    await page.goto(`${PROJECT}/settings/port-forwarding`);
    await shoot(page, "port-forwarding-settings", page.getByText("0.0.0.0/0:443"), page.getByText("omar"));

    await page.goto(`${HOST}/port-forwarding`);
    await page.getByRole("textbox", { name: "Target" }).fill("db.internal:5432");
    await page.getByRole("button", { name: "Get a code" }).click();
    await shoot(page, "port-forwarding-host", page.getByTestId("one-time-code"), page.getByText("omar"));
});

test("SSH tools", async ({ page }) => {
    const event = (id: number, minutes: number, action: string, more: object, duration_ms?: number) => ({
        id, action, category: "session", outcome: "success", count: 1, actor_type: "user", actor_user: "u-vera", actor_name: "vera", duration_ms,
        ...Object.fromEntries(["at", "first_at", "last_at"].map((k) => [k, new Date(Date.now() - minutes * 60_000).toISOString()])),
        target_type: "agent", target_id: "agent-web", meta: { host_user: "deploy", ...more },
    });
    const items = [
        event(5, 3, "ssh.command", { command: "rsync --server -logDtpre.iLsfxCIvu . /srv/shop/" }),
        event(4, 5, "ssh.connect", { target: "localhost:8080" }),
        event(3, 12, "ssh.close", { reason: "closed" }, 14 * 60_000),
        event(2, 26, "ssh.shell", { shell: "/bin/bash", terminal: true, recorded: true }),
        event(1, 26, "ssh.open", {}),
    ];
    await page.route("**/ssh_policy", (r) => r.fulfill({ json: { enabled: true, recorded: true } }));
    await page.route("**/activities?*", (r) => r.fulfill({ json: { items } }));
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`${HOST}/ssh-tools`);
    await shoot(page, "ssh-tools-host", page.getByText("ssh web-fra-01", { exact: true }), page.getByText("localhost:8080"));
});

test("AI clients", async ({ page }) => {
    const at = (days: number, hours = 0) => new Date(Date.now() + days * 86_400_000 + hours * 3_600_000).toISOString();
    const token = (name: string, scopes: string[], more: object) => ({
        token_id: name, name, scopes, revoked: false, all_projects: true, scopes_enforced: true, created_at: at(-9), expires_at: at(21, 1), ...more,
    });
    const read = ["hosts:read", "files:read", "inventory:read", "inventory:history", "plugins:read"];
    const permission = (slug: string, setting?: string) => ({ slug, held: true, on: setting !== "--mcp-allow-secret-values" && setting !== "--mcp-allow-actions", setting });
    await page.route("**/api/v1/account/mcp", (r) => r.fulfill({ json: {
        enabled: true, url: "https://platypus.example.com", settings: { exec: true, actions: false, secret_values: false },
        permissions: [...read.map((slug) => permission(slug)), permission("hosts:exec", "--mcp-allow-exec"), permission("inventory:secrets", "--mcp-allow-secret-values")],
        presets: [{ id: "look", scopes: ["hosts:read"] }, { id: "read", scopes: read }, { id: "run", scopes: [...read, "hosts:exec"] }],
    } }));
    let names = ["Daily inspection", "Incident helper", "Staging deploys"];
    await page.route(/\/account\/pat(\?.*)?$/, (r) => r.fulfill({ json: { tokens: [
        token(names[0]!, ["hosts:read"], { mcp_client: "cloud-agent/1.4.0", last_used_at: at(0, -0.1) }),
        token(names[1]!, read, { mcp_client: "cloud-agent/1.4.0", last_used_at: at(0, -5) }),
        token(names[2]!, [...read, "hosts:exec"], { mcp_client: "cloud-agent/1.3.2", last_used_at: at(-1), all_projects: false, projects: ["staging"] }),
    ] } }));
    await page.setViewportSize({ width: 1120, height: 700 });
    await page.goto("/account/ai-agents");
    await shoot(page, "ai-agents", page.getByRole("row", { name: /Staging deploys/ }), page.getByTestId("mcp-settings"));
    // The names are data, so the Chinese picture needs its own.
    names = ["巡检 agent", "故障排查 agent", "预发布环境 agent"];
    await page.reload();
    await expect(page.getByRole("row", { name: /预发布环境 agent/ })).toBeVisible();
    await speak(page, "zh-CN");
    await picture(page, path.join(ZH_SCREENSHOT_DIR, "ai-agents.webp"));
});

test("transfers on a phone", async ({ page }) => {
    await fakeTransfers(page);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${PROJECT}/overview`);
    await page.getByTestId("transfers-button").click();
    await shoot(page, "transfers-phone", page.getByRole("button", { name: "Choose file" }));
});
