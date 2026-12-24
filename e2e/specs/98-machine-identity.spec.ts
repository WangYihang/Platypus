import { canPretend, spawnAgent } from "../fixtures/agent";
import { createProject, listProjectHosts, waitForCommands } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { backendURL, baseURL } from "../fixtures/env";
import { deletedHosts, expect, test } from "../fixtures/test";

const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
const A = { uuid: "4c4c4544-0051-3510-8052-b4c04f4a4d32", serial: "2Q55JM2" };
const B = { uuid: "4c4c4544-0036-4410-8047-c2c04f334433", serial: "6DBG3D3" };
const [oldSystem, newSystem] = ["a".repeat(32), "b".repeat(32)];

test("a machine is recognised by its hardware", async ({ page }) => {
    test.skip(!canPretend(), "no mount namespaces here");
    test.slow();
    const slug = `machine-${Date.now().toString(36)}`;
    const project = await createProject(backendURL, token, "Machine", slug);
    const hosts = () => listProjectHosts(backendURL, token, project.id);
    const list = `${baseURL}/projects/${slug}/hosts`;
    const first = await spawnAgent({ projectID: project.id, machine: { machineID: oldSystem, ...A } });
    const [old] = await hosts();
    await expect.poll(async () => (await hosts())[0].machine_id, { timeout: 30_000 }).toBe(oldSystem);
    await first.kill();
    await expect.poll(async () => (await hosts())[0].online).toBe(false);

    const second = await spawnAgent({ projectID: project.id, machine: { machineID: newSystem, ...A } });
    const agents = [second];
    try {
        const again = (await hosts()).find((h) => h.id !== old.id)!;
        await waitForCommands(backendURL, token, project.id, again.id);
        await loginAsAdmin(page);
        await page.goto(`${list}?q=2q55jm2`);
        await page.getByRole("link", { name: "2 hosts, 1 machine" }).click({ timeout: 45_000 });
        await expect(page).toHaveURL(/machine=shared/);
        await expect(page.getByText("Installed again?")).toBeVisible();

        await page.goto(`${list}/${again.id}/info`);
        await expect(page.getByTestId("host-reinstalled")).toContainText("Same hardware ID, new system.");
        await expect(page.getByText(A.uuid)).toBeVisible();
        await page.getByTestId("host-reinstalled").getByRole("button", { name: "Choose…" }).click();
        deletedHosts.add(again.id);
        await page.getByTestId("host-conflict-replace").click();
        await expect(page).toHaveURL(new RegExp(`/hosts/${old.id}`));
        await waitForCommands(backendURL, token, project.id, old.id);

        // The same system on other hardware, while the first one is off.
        await second.kill();
        await expect.poll(async () => (await hosts())[0].online).toBe(false);
        const [{ machine_id }] = await hosts();
        agents.push(await spawnAgent({ projectID: project.id, machine: { machineID: machine_id!, ...B } }));
        const clone = (await hosts()).find((h) => h.id !== old.id)!;
        await waitForCommands(backendURL, token, project.id, clone.id);
        await page.goto(`${list}/${clone.id}/info`);
        await expect(page.getByText("but other hardware: a clone.")).toBeVisible({ timeout: 45_000 });
        await expect(page.getByTestId("host-reinstalled")).toHaveCount(0);
    } finally {
        for (const agent of agents) await agent.kill();
    }
});
