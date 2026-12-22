import { expect, test } from "../fixtures/test";

import { spawnAgent } from "../fixtures/agent";
import { createProject } from "../fixtures/api";
import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { ADMIN_USERNAME, backendURL, baseURL } from "../fixtures/env";

// Screens that showed partial or wrong data as if it were right (#526).

async function requireApproval(on: boolean): Promise<void> {
    const r = await fetch(`${backendURL}/api/v1/admin/settings/enrollment.require_approval`, {
        method: "PUT",
        headers: {
            "Content-Type": "application/json",
            Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}`,
        },
        body: JSON.stringify({ value: on }),
    });
    expect(r.ok, await r.text()).toBe(true);
}

test("a wrong password is reported inline, not as an expired session", async ({ page }) => {
    await page.goto(`${baseURL}/login`);
    await page.getByLabel("Server URL", { exact: true }).fill(backendURL);
    await page.getByLabel("Username").fill(ADMIN_USERNAME);
    await page.getByLabel("Password").fill("not-the-password");
    await page.getByRole("button", { name: "Log in", exact: true }).click();
    await expect(page.locator("form").getByText("Wrong username or password")).toBeVisible();
    await expect(page.getByText(/session expired/i)).toHaveCount(0);
});

test("a host waiting for approval is marked, not online, and on Overview", async ({ page }) => {
    const slug = `pending-${Date.now().toString(36)}`;
    const project = await createProject(backendURL, process.env.PLATYPUS_E2E_ADMIN_TOKEN!, slug, slug);
    await requireApproval(true);
    let agent;
    try {
        agent = await spawnAgent({ projectID: project.id, labelForLogs: "pending" });
        await loginAsAdmin(page);
        await page.goto(`/projects/${slug}/hosts`);
        const table = page.getByTestId("hosts-table");
        await expect(table.getByTestId("pending-host")).toContainText("Pending approval");
        await expect(table.getByText("Online", { exact: true })).toHaveCount(0);
        await expect(page.getByText("0 online")).toBeVisible();

        await page.goto(`/projects/${slug}/overview`);
        const row = page.getByTestId("attention-pending");
        await expect(row).toContainText("1 host awaiting approval");
        await row.getByRole("link", { name: "Review host" }).click();
        await expect(page).toHaveURL(new RegExp(`/projects/${slug}/hosts/enrollment/approvals$`));
    } finally {
        await requireApproval(false);
        await agent?.kill();
    }
});

test("Overview counts sessions on the server and session search asks it", async ({ page }) => {
    await loginAsAdmin(page);
    const stats = page.waitForResponse((r) => r.url().endsWith("/sessions/stats"));
    await page.goto("/projects/default/overview");
    const body = (await (await stats).json()) as { live: number; hourly: unknown[] };
    expect(body.hourly).toHaveLength(24);
    const live = page.getByRole("region", { name: "Fleet" }).locator("dl > div").filter({ hasText: "Live sessions" });
    await expect(live.locator("dd")).toHaveText(String(body.live));

    await page.goto("/projects/default/activity/sessions");
    await expect(page.locator("tbody tr").first()).toBeVisible();
    const box = page.getByPlaceholder("Search session, host, user");
    await box.fill("no-such-session-anywhere");
    await expect(page.getByText("No sessions match")).toBeVisible();
    await box.fill("");
    await expect(page.locator("tbody tr").first()).toBeVisible();
});

test("process search covers every process, not the shown rows", async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    const asked = page.waitForRequest((r) => /\/processes\?top=500/.test(r.url()));
    await page.getByTestId("host-view-processes").click();
    await asked;
    await page.getByRole("searchbox", { name: "Search PID, name, user or command" }).fill("platypus-agent");
    await expect(page.locator("tbody tr").filter({ hasText: "platypus-agent" }).first()).toBeVisible({
        timeout: 15_000,
    });
});

test("Events filters by actor on the server", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await loginAsAdmin(page);
    await page.goto("/projects/default/activity/events");
    await expect(page.locator("tbody tr").first()).toBeVisible();
    await page.getByRole("button", { name: "Actor" }).first().click();
    const actor = page.getByPlaceholder("User name");
    expect((await actor.boundingBox())!.width).toBeGreaterThan(150);
    const asked = page.waitForRequest((r) => /\/activities\?.*nobody-here/.test(r.url()));
    await actor.fill("nobody-here");
    await actor.press("Enter");
    await asked;
    await expect(page.getByText("No events match")).toBeVisible();
    await expect(page.locator("tbody tr")).toHaveCount(0);
});
