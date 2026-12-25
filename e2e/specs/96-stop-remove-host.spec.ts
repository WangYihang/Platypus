import fs from "node:fs";

import { spawnAgent } from "../fixtures/agent";
import { createProject, listProjectHosts, waitForCommands } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { backendURL, baseURL } from "../fixtures/env";
import { deletedHosts, expect, test } from "../fixtures/test";

const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;

test("an agent is stopped, and a host is removed with the files of its agent", async ({ page }) => {
    const slug = `end-${Date.now().toString(36)}`;
    const project = await createProject(backendURL, token, "End", slug);
    let agent = await spawnAgent({ projectID: project.id, ownHome: true, asOnHost: true });
    try {
        const [host] = await listProjectHosts(backendURL, token, project.id);
        await waitForCommands(backendURL, token, project.id, host.id);
        await loginAsAdmin(page);
        await page.goto(`${baseURL}/projects/${slug}/hosts/${host.id}/info`);

        await page.getByRole("button", { name: "More actions" }).click();
        await page.getByRole("menuitem", { name: "Stop agent…" }).click();
        await page.getByRole("alertdialog").getByRole("button", { name: "Stop agent" }).click();
        const dialog = page.getByRole("dialog");
        await expect(dialog.getByText(`rm -f '${agent.dataDir}/stopped'`)).toBeVisible();
        await expect.poll(() => agent.proc.exitCode).toBe(0);
        await dialog.getByRole("button", { name: "Close" }).first().click();
        // The page looks every 15 seconds.
        await expect(page.getByText("The agent was stopped from here")).toBeVisible({ timeout: 30_000 });

        fs.rmSync(`${agent.dataDir}/stopped`);
        agent = await agent.restart();
        await waitForCommands(backendURL, token, project.id, host.id);
        await page.reload();
        await page.getByRole("button", { name: "More actions" }).click();
        await page.getByRole("menuitem", { name: "Remove host…" }).click();
        await page.getByRole("alertdialog").getByRole("textbox").fill(host.hostname!);
        deletedHosts.add(host.agent_id!);
        await page.getByRole("alertdialog").getByRole("button", { name: "Remove host" }).click();
        // The program is that of the test run, so it stays.
        await expect(page.getByTestId("agent-left").getByRole("listitem")).toHaveCount(1);
        await expect.poll(() => fs.existsSync(agent.dataDir)).toBe(false);
        await dialog.getByRole("button", { name: "Close" }).first().click();
        await expect(page).toHaveURL(new RegExp(`/projects/${slug}/hosts$`));
        expect(await listProjectHosts(backendURL, token, project.id)).toHaveLength(0);
    } finally {
        await agent.kill();
    }
});
