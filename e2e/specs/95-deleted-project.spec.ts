import { spawnAgent } from "../fixtures/agent";
import { createProject, listProjectHosts, waitForCommands } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { backendURL, baseURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

test("a host page and its terminal say that somebody deleted the project", async ({ page, context }) => {
    const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
    const slug = `gone-${Date.now().toString(36)}`;
    const project = await createProject(backendURL, token, "Gone", slug);
    const agent = await spawnAgent({ projectID: project.id });
    try {
        const [host] = await listProjectHosts(backendURL, token, project.id);
        await waitForCommands(backendURL, token, project.id, host.id);
        await loginAsAdmin(page);
        const other = await context.newPage(); // its 404s are expected on the console
        await other.goto(`${baseURL}/projects/${slug}/hosts/${host.id}/info`);
        await other.getByRole("main").getByRole("button", { name: "Open terminal", exact: true }).click();
        await expect(other.getByTestId("terminal-started-shell")).toBeVisible();

        await page.goto(`${baseURL}/projects/${slug}/settings`);
        await page.getByRole("button", { name: "Delete project" }).click();
        await page.getByRole("alertdialog").getByRole("button", { name: "Delete", exact: true }).click();
        await expect(page).toHaveURL(`${baseURL}/projects`);

        await expect(other.getByText(/^Terminal closed: the project of .* was deleted$/)).toBeVisible();
        // The page asks for its host every 15 s.
        await expect(other.getByText("Project not found")).toBeVisible({ timeout: 25_000 });
        await expect(other.getByText("Online", { exact: true })).toHaveCount(0);
    } finally {
        await agent.kill();
    }
});

test("the project whose CA signs the server's certificate cannot be deleted, and says why", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto(`${baseURL}/projects/default/settings`);
    await expect(page.getByText(/signs the certificate of this server/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Delete project" })).toBeDisabled();
});
