import type { Page } from "@playwright/test";

import { spawnAgent } from "../fixtures/agent";
import { listProjectHosts, waitForCommands } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Whether a host is online has one answer: when its agent's link closes,
// every page says offline, at the same moment and without a reload.

const adminToken = () => process.env.PLATYPUS_E2E_ADMIN_TOKEN!;

async function newAgent() {
    const projects = JSON.parse(process.env.PLATYPUS_E2E_PROJECTS || "[]") as { id: string; slug: string }[];
    const project = projects.find((p) => p.slug === "default")!.id;
    const hosts = async () => (await listProjectHosts(backendURL, adminToken(), project)) as { id: string }[];
    const before = new Set((await hosts()).map((h) => h.id));
    const agent = await spawnAgent({ projectID: project, labelForLogs: "presence" });
    const host = (await hosts()).find((h) => !before.has(h.id))!.id;
    await waitForCommands(backendURL, adminToken(), project, host);
    return { agent, host };
}

const header = (page: Page) => page.getByTestId("host-header");
const terminalButton = (page: Page) => header(page).getByRole("button", { name: "Open terminal", exact: true });

test("a host is offline everywhere as soon as its agent is gone", async ({ page, context }) => {
    const { agent, host } = await newAgent();
    try {
        await loginAsAdmin(page);
        await page.goto(`/projects/default/hosts/${host}/info`);
        await expect(header(page).getByText("Online", { exact: true })).toBeVisible({ timeout: 15_000 });
        await expect(terminalButton(page)).toBeEnabled();

        // A shell that ends takes nothing with it: the agent is still there.
        await terminalButton(page).click();
        await expect(page.getByTestId("terminal-started-shell")).toBeVisible({ timeout: 15_000 });
        await page.keyboard.type("exit\n");
        await expect(page.getByTestId("terminal-dock").getByText("No open sessions")).toBeVisible({ timeout: 15_000 });
        await expect(header(page).getByText("Online", { exact: true })).toBeVisible();
        await expect(page.getByText(/^Offline, last seen/)).toHaveCount(0);

        const overview = await context.newPage();
        await overview.goto("/projects/default/overview");
        const online = overview.getByRole("region", { name: "Fleet" }).getByText(/^\d+ of \d+ hosts?$/);
        const before = parseInt(await online.innerText(), 10);
        const list = await context.newPage();
        await list.goto("/projects/default/hosts");
        const row = list.getByTestId("hosts-table").locator("tr", { has: list.locator(`a[href*="${host}"]`) });
        await expect(row.getByText("Online", { exact: true })).toBeVisible();

        await agent.kill();
        // The window alone would take a minute, the polls 15 s and more.
        const soon = { timeout: 10_000 };
        await expect(header(page).getByText("Offline", { exact: true })).toBeVisible(soon);
        await expect(row.getByText("Offline", { exact: true })).toBeVisible(soon);
        await expect(online).toHaveText(new RegExp(`^${before - 1} of `), soon);

        await expect(terminalButton(page)).toBeDisabled();
        await expect(header(page).getByText("Online", { exact: true })).toHaveCount(0);
        const offline = page.getByText(/^Offline, last seen/);
        await expect(offline).toBeVisible();
        // The same moment, whenever each of them was drawn.
        const seen = await header(page).locator("time").getAttribute("datetime");
        expect(seen).toBeTruthy();
        await expect(offline.locator("time")).toHaveAttribute("datetime", seen!);
    } finally {
        await agent.kill();
    }
});
