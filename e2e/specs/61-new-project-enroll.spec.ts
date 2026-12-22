import { expect, test } from "../fixtures/test";

import { spawnAgent } from "../fixtures/agent";
import { listProjects } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";

// A project made in the UI takes agents straight away: its CA is
// created with it (#523). Before, enrolling answered 500 "project CA
// not initialised" and nothing in the UI could fix it.
test("an agent enrolls into a project just created in the UI", async ({ page }) => {
    await loginAsAdmin(page);
    await page.getByRole("button", { name: /Default created/i }).click();
    await page.getByTestId("project-switcher-trigger").click();
    await page.getByRole("button", { name: /new project/i }).first().click();
    const slug = `enroll-${Date.now().toString(36)}`;
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel(/name/i).fill(slug);
    await dialog.getByLabel(/slug/i).fill(slug);
    await dialog.getByRole("button", { name: /^create$/i }).click();
    await expect(page).toHaveURL(new RegExp(`/projects/${slug}/hosts`));

    const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
    const project = (await listProjects(backendURL, token)).find((p) => p.slug === slug);
    const agent = await spawnAgent({ projectID: project!.id, labelForLogs: "new-project" });
    try {
        await page.goto(`/projects/${slug}/activity/sessions`);
        await expect(page.locator("tbody tr")).toHaveCount(1, { timeout: 15_000 });
        await page.goto(`/projects/${slug}/hosts`);
        await expect(page.getByTestId("fleet-panel-table").locator("tbody tr")).toHaveCount(1);
    } finally {
        await agent.kill();
    }
});
