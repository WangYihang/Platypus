import { type AgentHandle, spawnAgent } from "../fixtures/agent";
import { createProject, listProjectHosts, waitForCommands } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Saved scripts (#615, #647) on a real agent.

const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;

test.describe("scripts", () => {
    let slug: string;
    let projectID: string;
    let agent: AgentHandle | undefined;

    test.beforeEach(async ({ page }) => {
        slug = `scripts-${Date.now().toString(36)}`;
        projectID = (await createProject(backendURL, token, slug, slug)).id;
        await loginAsAdmin(page);
    });
    test.afterEach(async () => {
        await agent?.kill();
        agent = undefined;
    });

    test("a ready-made script is copied and run, and shows first what it would delete", async ({ page }) => {
        agent = await spawnAgent({ projectID });
        const [host] = await listProjectHosts(backendURL, token, projectID);
        await waitForCommands(backendURL, token, projectID, host!.id);

        await page.goto(`/projects/${slug}/activity/scripts`);
        await page.getByRole("link", { name: "Ready-made scripts" }).click();
        await page.getByRole("button", { name: "Add “Clean old logs”" }).click();
        await expect(page.getByRole("heading", { level: 1, name: "Clean old logs" })).toBeVisible();

        await page.getByRole("button", { name: "Run now…" }).click();
        const dialog = page.getByRole("dialog");
        await dialog.getByRole("button", { name: "Run on 1 host" }).click();
        await expect(page.getByTestId("task-counts")).toHaveText("1 succeeded");
        await page.getByTestId("task-hosts-table").getByRole("link", { name: host!.hostname! }).click();
        await expect(page.getByTestId("host-result")).toContainText("Nothing was deleted.");
    });

    test("a ready-made script that needs settings opens in the form", async ({ page }) => {
        await page.goto(`/projects/${slug}/activity/scripts/ready`);
        await page.getByRole("button", { name: "Add “Add a user with an SSH key”" }).click();
        await expect(page).toHaveURL(/\/edit$/);
        await expect(page.getByRole("textbox", { name: "Name", exact: true })).toHaveValue("Add a user with an SSH key");
    });
});
