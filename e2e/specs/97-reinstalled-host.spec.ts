import { spawnAgent } from "../fixtures/agent";
import { createProject, listProjectHosts, waitForCommands } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { backendURL, baseURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;

test("a host whose agent was installed again replaces the old one", async ({ page }) => {
    test.slow();
    const slug = `again-${Date.now().toString(36)}`;
    const project = await createProject(backendURL, token, "Again", slug);
    const hosts = () => listProjectHosts(backendURL, token, project.id);
    const first = await spawnAgent({ projectID: project.id });
    const [old] = await hosts();
    await expect.poll(async () => (await hosts())[0].machine_id, { timeout: 30_000 }).toBeTruthy();
    await first.kill();
    await expect.poll(async () => (await hosts())[0].online).toBe(false);

    const second = await spawnAgent({ projectID: project.id });
    try {
        const again = (await hosts()).find((h) => h.id !== old.id)!;
        await waitForCommands(backendURL, token, project.id, again.id);
        await loginAsAdmin(page);
        await page.goto(`${baseURL}/projects/${slug}/hosts/${again.id}/info`);
        await page.getByTestId("host-reinstalled").getByRole("button", { name: "Choose…" }).click({ timeout: 45_000 });
        await page.getByTestId("host-conflict-replace").click();

        await expect(page).toHaveURL(new RegExp(`/hosts/${old.id}`));
        // The agent comes back by itself, as the old host.
        await waitForCommands(backendURL, token, project.id, old.id);
        expect((await hosts()).map((h) => h.id)).toEqual([old.id]);
        await expect(page.getByTestId("host-reinstalled")).toHaveCount(0);
    } finally {
        await second.kill();
    }
});
