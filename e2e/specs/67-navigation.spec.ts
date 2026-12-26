import type { Page } from "@playwright/test";

import { expect, test } from "../fixtures/test";
import { fillLogin, loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { ADMIN_PASSWORD, ADMIN_USERNAME, BACKEND_PORT, backendURL, baseURL } from "../fixtures/env";
import { fakeAlerts } from "../fixtures/alerts";
import { fakeInspections } from "../fixtures/inspections";
import { fakeFleet } from "../fixtures/fleet";

// Navigation (#529): seven tabs, their sub-tabs, old addresses, roles.
const P = "/projects/default";
const main = (page: Page) => page.getByRole("navigation", { name: "Main" });

test("tabs and sub-tabs show where you are", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts`);
    await expect(main(page).locator("[aria-current=page]")).toHaveText(/^Hosts/);

    // A host waits for approval: the tab, the sub-tab and the list inside say so.
    const sub = page.getByRole("navigation", { name: "Hosts pages" });
    await expect(sub.getByRole("link")).toHaveText(["Hosts", "Enrollment1", "Archived"]);
    await expect(main(page).getByRole("img", { name: "1 host waiting for approval" })).toBeVisible();
    await sub.getByRole("link", { name: /Enrollment/ }).click();
    await expect(page).toHaveURL(`${P}/hosts/enrollment/approvals`);
    await expect(page.getByRole("cell", { name: "edge-sin-03" })).toBeVisible();
    await expect(main(page).locator("[aria-current=page]")).toHaveText(/^Hosts/);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Hosts");

    await page.getByRole("button", { name: "Approve" }).click();
    await expect(page.getByText("No pending hosts")).toBeVisible();
    await expect(main(page).getByRole("img")).toHaveCount(0);

    await main(page).getByRole("link", { name: "Settings" }).click();
    await page.getByRole("link", { name: "Data collection" }).click();
    for (const kind of ["Environment", "Command history", "SSH configuration and keys", "Logins"]) {
        await expect(page.getByRole("checkbox", { name: kind, exact: true })).toBeChecked();
    }
});

for (const width of [1440, 390]) {
    test(`the hosts are a list or a topology, at ${width} px`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        await fakeFleet(page, { more: 20 });
        await loginAsAdmin(page);
        const graph: string[] = [];
        page.on("request", (r) => /xyflow|HostTopology|\/projects\/[^/]+\/topology/.test(r.url()) && graph.push(r.url()));
        const list = `${P}/hosts?sort=-last_seen&status=online`;
        await page.goto(list);
        const view = page.getByTestId("hosts-view-switch");
        const sub = page.getByRole("navigation", { name: "Hosts pages" });
        await expect(page.getByTestId("hosts-table").getByText("web-fra-01").first()).toBeVisible();
        // The fonts come after the data and change widths a little.
        await page.waitForFunction(() => [...document.fonts].some((f) => /^"?Geist"?$/.test(f.family) && f.status === "loaded"));
        const at = await view.boundingBox();
        await expect(view.getByRole("tab", { name: "List" })).toHaveAttribute("aria-selected", "true");
        // Neither the snapshot nor the graph library.
        expect(graph).toEqual([]);

        await view.getByRole("tab", { name: "Topology" }).click();
        await expect(page).toHaveURL(`${P}/hosts/topology?sort=-last_seen&status=online`);
        await expect(page.getByRole("group", { name: /^Topology of/ })).toBeVisible();
        expect(graph.length).toBeGreaterThan(0);
        await expect(sub.locator("[aria-current=page]")).toHaveText("Hosts");
        await expect(view.getByRole("tab", { name: "Topology" })).toHaveAttribute("aria-selected", "true");
        expect(await view.boundingBox()).toEqual(at);
        // What belongs to the list stays there.
        await expect(page.getByRole("searchbox")).toHaveCount(0);
        await expect(page.getByRole("link", { name: "Enroll agent" })).toBeVisible();
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);

        // The filters survive the way there and back, with either button.
        await page.goBack();
        await expect(page).toHaveURL(list);
        await page.goForward();
        await expect(page.getByRole("group", { name: /^Topology of/ })).toBeVisible();
        await view.getByRole("tab", { name: "List" }).click();
        await expect(page).toHaveURL(list);
        await expect(page.getByTestId("hosts-table").getByText("web-fra-01").first()).toBeVisible();

        // A bookmark and the command palette open it too.
        await page.goto(`${P}/hosts/topology`);
        await expect(page.getByRole("group", { name: /^Topology of/ })).toBeVisible();
        await page.goto(`${P}/hosts`);
        // The page listens for the key once it is there.
        await expect(page.getByTestId("hosts-table")).toBeVisible();
        await page.keyboard.press("Control+k");
        await page.getByRole("combobox").fill("graph");
        await page.getByRole("option", { name: /^Topology/ }).click();
        await expect(page).toHaveURL(`${P}/hosts/topology`);
    });
}

test("old addresses lead to the new ones, with their query", async ({ page }) => {
    await loginAsAdmin(page);
    for (const [from, to] of [
        ["/enrollment", "/hosts/enrollment/approvals"],
        ["/enrollment/tokens?x=1", "/hosts/enrollment/tokens?x=1"],
        ["/members", "/settings/members"],
        ["/settings", "/settings/general"],
    ]) {
        await page.goto(P + from);
        await expect(page).toHaveURL(P + to);
    }
});

test("a link survives logging in, also in a browser that knows no server", async ({ page }) => {
    const target = `${P}/inventory?kind=history`;
    await page.goto(target);
    await expect(page).toHaveURL("/onboarding");
    await page.getByRole("button", { name: "Use the classic login form" }).click();
    await fillLogin(page);
    await expect(page).toHaveURL(target);

    // Signed out, with the server saved.
    await page.evaluate(() => localStorage.removeItem("platypus.sessions"));
    await page.goto(target);
    await expect(page).toHaveURL("/login");
    await page.getByLabel("Username", { exact: true }).fill(ADMIN_USERNAME);
    await page.getByLabel("Password", { exact: true }).fill(ADMIN_PASSWORD);
    await page.getByRole("button", { name: "Log in", exact: true }).click();
    await expect(page).toHaveURL(target);
});

test("the wizard for a new browser keeps the link too", async ({ page }) => {
    await page.goto(`${P}/activity/events?q=1`);
    await page.getByTestId("onboarding-get-started").click();
    await page.getByTestId("onboarding-url").fill(backendURL);
    await page.getByTestId("onboarding-probe").click();
    await page.getByTestId("onboarding-username").fill(ADMIN_USERNAME);
    await page.getByTestId("onboarding-password").fill(ADMIN_PASSWORD);
    await page.getByTestId("onboarding-login").click();
    await expect(page).toHaveURL(`${P}/activity/events?q=1`);
});

test("another project opens on the same section, without the host or the filters", async ({ page }) => {
    await loginAsAdmin(page);
    const to = async (from: string, want: string) => {
        await page.goto(P + from);
        await page.getByTestId("project-switcher-trigger").click();
        await page.getByPlaceholder("Find a project…").fill("stag");
        await page.keyboard.press("Enter");
        await expect(page).toHaveURL(`/projects/staging${want}`);
    };
    await to("/settings/members", "/settings/members");
    await to("/inventory?kind=history", "/inventory");
    await to(`/hosts/${process.env.PLATYPUS_E2E_BASELINE_HOST_ID}/files`, "/hosts");
});

for (const role of ["viewer", "operator"] as const) {
    test(`a ${role} keeps the members and is not offered administration`, async ({ page }) => {
        await loginAsMember(page, role);
        await page.goto(`${P}/overview`);
        await expect(main(page).getByRole("link")).toHaveText(["Overview", "Hosts", "Alerts", "Activity", "Security", "Inventory", "Settings"]);
        await main(page).getByRole("link", { name: "Settings" }).click();
        await expect(page.getByRole("navigation", { name: "Settings pages" }).getByRole("link")).toHaveText(["General", "Members", "Port forwarding", "Remote desktop", "SSH tools"]);
        await page.getByRole("link", { name: "Members" }).click();
        await expect(page.getByRole("cell", { name: new RegExp(`^${role}-`) }).first()).toBeVisible();
        await expect(page.getByRole("button", { name: /Add member|Remove/ })).toHaveCount(0);

        // Everyone may read what tunnels reach; only an admin changes it.
        await page.getByRole("link", { name: "Port forwarding" }).click();
        await expect(page.getByRole("switch")).toBeDisabled();
        await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);

        // By address, the page says what it needs.
        await page.goto(`${P}/settings/collection`);
        await expect(page.getByText("You need permission to change host inventory collection and redaction policies")).toBeVisible();
        await page.goto(`${P}/hosts/enrollment/tokens`);
        await expect(page.getByText("You need permission to issue and revoke enrollment tokens")).toBeVisible();
        await page.goto(`${P}/hosts`);
        await expect(page.getByTestId("hosts-table").locator("tbody tr").first()).toBeVisible();
        await expect(page.getByTestId("hosts-enroll-trigger")).toHaveCount(0);
    });
}

test("the server's figures are on the Admin page, and the status bar is quiet", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/server");
    await expect(page.getByText("Goroutines", { exact: true })).toBeVisible();
    const version = page.getByTestId("shell-content-frame").getByRole("link", { name: /^v\d/ });
    await expect(version).toBeVisible();
    expect(await version.textContent()).not.toMatch(/^vv/);

    const bar = page.getByTestId("status-bar");
    await expect(bar).toHaveText(new RegExp(`^Connected to 127\\.0\\.0\\.1:${BACKEND_PORT}\\d+ msTransfersv\\S+$`));
    // The server goes away.
    await page.route(/\/api\/v1\/info$/, (route) => route.abort());
    await expect(bar.getByRole("status")).toHaveText(`Cannot reach 127.0.0.1:${BACKEND_PORT}`, { timeout: 10_000 });
});

test("the keyboard can skip the header, and headings and landmarks are in order", async ({ page }) => {
    await loginAsAdmin(page);
    for (const path of ["/overview", "/hosts", "/settings/general", `/hosts/${process.env.PLATYPUS_E2E_BASELINE_HOST_ID}/info`]) {
        await page.goto(P + path);
        await expect(page.getByRole("heading", { level: 1 })).toHaveCount(1);
        await expect(page.getByRole("banner")).toHaveCount(1);
        await expect(page.getByRole("main")).toHaveCount(1);
        await expect(page.getByRole("contentinfo")).toHaveCount(1);
    }
    await page.keyboard.press("Tab");
    await expect(page.getByRole("link", { name: "Skip to content" })).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("main")).toBeFocused();
});

/** Members with custom roles whose names are long: words, and one word. */
async function fakeLongRoles(page: Page) {
    const names = ["Operator", "Shell on the database hosts, nothing else", "read_only_access_to_the_production_database_hosts"];
    const roles = names.map((name, i) => ({ slug: `role-${i}`, name, description: "", assignable: true, displays: false }));
    const members = roles.map((r, i) => ({ user_id: `u${i}`, username: `user-${i}`, role: r.slug }));
    await page.route(/\/api\/v1\/projects\/[^/]+\/roles$/, (route) => route.fulfill({ json: { roles } }));
    await page.route(/\/api\/v1\/projects\/[^/]+\/members$/, (route) => route.fulfill({ json: { members } }));
}

test.describe("on a phone", () => {
    test.use({ viewport: { width: 390, height: 844 } });

    test("every page fits and every tab is reachable", async ({ page }) => {
        test.setTimeout(120_000);
        await fakeFleet(page);
        await fakeAlerts(page);
        await fakeInspections(page);
        await fakeLongRoles(page);
        await loginAsAdmin(page);
        for (const path of [
            "/overview",
            "/hosts",
            "/hosts/enrollment/approvals",
            "/hosts/enrollment/install",
            "/hosts/topology",
            "/alerts",
            "/alerts/rules",
            "/alerts/channels",
            "/activity/sessions",
            "/security",
            "/security/inspections",
            "/security/inspections/i1",
            "/security/inspections/runs/r3",
            "/inventory",
            "/inventory/compare",
            "/inventory/file-changes",
            "/inventory/compare?section=environment&host=host-web&host=host-cache&host=host-ad",
            "/settings/general",
            "/settings/members",
            "/settings/collection",
            "/hosts/host-web/info",
            "/hosts/host-web/ssh",
            "/hosts/host-web/logins",
            "/hosts/host-cache/info",
            "/hosts/host-pending/info",
        ]) {
            await page.goto(P + path);
            await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
            await page.waitForLoadState("networkidle");
            await expect(page.locator("[data-slot=skeleton]")).toHaveCount(0);
            const wide = await page.evaluate(() => {
                const scrolled = (el: Element | null) => (el ? el.scrollWidth - el.clientWidth : 0);
                return Math.max(
                    scrolled(document.documentElement),
                    scrolled(document.querySelector("main")),
                    ...[...document.querySelectorAll("main div")]
                        // What scrolls sideways on purpose: tables, code, tab strips.
                        .filter((el) => el.clientHeight > 300 && !el.closest("[data-slot=table-container],[data-slot=card]"))
                        .map(scrolled),
                );
            });
            expect(wide, `${path} is wider than the phone`).toBeLessThanOrEqual(1);
            if (path !== "/settings/members") continue;
            // A table cuts off what is too wide, so it does not count above.
            await expect(page.getByText("user-2", { exact: true })).toBeInViewport({ ratio: 1 });
            await expect(page.getByRole("combobox", { name: "Role of user-2" })).toBeInViewport({ ratio: 1 });
        }
        const settings = main(page).getByRole("link", { name: "Settings" });
        await settings.scrollIntoViewIfNeeded();
        await settings.click();
        await expect(page).toHaveURL(`${P}/settings/general`);
        await expect(main(page).getByRole("link", { name: "Settings" })).toBeInViewport();
    });
});

test("the shell stays one page between a project and the server's pages", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto(`${baseURL}${P}/overview`);
    await page.getByRole("link", { name: "Platypus, all projects" }).click();
    await expect(page).toHaveURL("/projects");
    await expect(main(page).getByRole("link")).toHaveText(["Projects", "Marketplace", "Admin"]);

    // The servers are the level above: nothing of the current one is there.
    await page.getByTestId("server-switcher-trigger").click();
    await page.getByTestId("server-switcher-manage").click();
    await expect(page.getByRole("heading", { name: "Servers", level: 1 })).toBeVisible();
    await expect(main(page)).toHaveCount(0);
    await expect(page.getByTestId("server-switcher-trigger")).toHaveCount(0);
    await page.getByRole("button", { name: /^Switch to / }).click();
    await expect(page).toHaveURL("/projects");
});
